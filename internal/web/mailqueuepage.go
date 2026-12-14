package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/figures"
	"serverpanel/internal/files"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// This file holds Mail queue of Admin level (055): the queue's figures and today's mail, the
// messages Exim still has to deliver with why each waits, "Send now" and "Delete selected" for the
// ticked ones, and the accounts that sent the most today against their daily limit.

var mailQueuePage = Link{Name: "Mail queue", Path: "/admin/monitoring/mail-queue"}

const (
	sendQueuedMailPath   = "/admin/monitoring/mail-queue/send"
	deleteQueuedMailPath = "/admin/monitoring/mail-queue/delete"
	// topSendersShown are the rows of "Most mail sent today".
	topSendersShown = 20
	// nearMailLimit is the mail of a day from which "Of its daily limit" is yellow.
	nearMailLimit = 750
	// mailSystemSender is the From of a message with the empty sender: a bounce of Exim's own.
	mailSystemSender = "Mail system"
)

// MailQueuePage is the data of the page "mail-queue": the four figure cards, the queue's toolbar
// and table with the question asked before a delete, or the sentence that the mail server is not
// installed, and the accounts that sent the most today.
type MailQueuePage struct {
	Cards       []FigureCard
	IsInstalled bool
	Toolbar     Toolbar
	Table       Table
	Confirm     ConfirmDialog
	Senders     Table
}

// FigureCard is a card of one figure with a line under it.
type FigureCard struct {
	Title  string
	Figure string
	Line   string
}

// addMailQueueRoutes registers Mail queue.
//
//	GET  /admin/monitoring/mail-queue          055, ?q=, page=
//	POST /admin/monitoring/mail-queue/send     try the ticked messages again now
//	POST /admin/monitoring/mail-queue/delete   remove the ticked messages for good
func (site *site) addMailQueueRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+mailQueuePage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showMailQueue(w, r, actor, http.StatusOK, nil, Alert{})
	}))
	mux.Handle("POST "+sendQueuedMailPath, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.changeQueuedMail(w, r, actor, site.mailQueue.SendOn, mailqueue.SendOnPhrase, noticeMailSentOn)
	}))
	mux.Handle("POST "+deleteQueuedMailPath, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.changeQueuedMail(w, r, actor, site.mailQueue.Delete, mailqueue.DeletePhrase, noticeMailDeleted)
	}))
}

// showMailQueue shows the page. After a request that was refused or failed, ticked holds the rows
// that were ticked and message says what happened.
func (site *site) showMailQueue(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	queue, err := site.mailQueue.Queue(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	today := site.now()
	sent, err := site.figures.MailOfDay(r.Context(), today)
	if err != nil {
		fail(w, err)
		return
	}
	busiest, hasBusiest, err := site.figures.BusiestMailHour(r.Context(), today)
	if err != nil {
		fail(w, err)
		return
	}
	senders, err := site.topSendersTable(r, actor, sent)
	if err != nil {
		fail(w, err)
		return
	}
	list := queuedMailList()
	shown := list.show(listQueryOf(r, nil), queue.Messages)
	table := Table{Label: mailQueuePage.Name, Form: tickedRowsForm}
	for _, column := range list.Columns {
		table.Columns = append(table.Columns, Column{Title: column.Title})
	}
	for _, queued := range shown.Items {
		table.Rows = append(table.Rows, Row{Key: queued.ID, Ticked: slices.Contains(ticked, queued.ID), Cells: list.cells(queued)})
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "mail-queue", Page{
		Title:       mailQueuePage.Name,
		Description: "Mail the server still has to deliver. A queue that grows fast usually means a hacked site or mailbox is sending spam.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Message:     message,
		Content: MailQueuePage{
			Cards:       mailQueueCards(queue, sent, busiest, hasBusiest),
			IsInstalled: queue.IsInstalled,
			Toolbar: Toolbar{
				Form:   tickedRowsForm,
				Search: shown.Search,
				Buttons: []ToolbarButton{
					{Label: "Send now", PostsTo: sendQueuedMailPath},
					{Label: "Delete selected", Opens: confirmDelete},
				},
				Paging: shown.Paging,
			},
			Table: table,
			Confirm: ConfirmDialog{
				ID: confirmDelete, Form: tickedRowsForm, PostsTo: deleteQueuedMailPath, Confirm: "Delete",
				Title: "Delete the ticked messages?", Text: "They are removed for good and nobody is told.",
			},
			Senders: senders,
		},
	})
}

// queuedMailList describes the queue to the list view, searched in sender and recipients. The
// columns have no order of their own: the queue comes in Exim's order.
func queuedMailList() list[rootapi.QueuedMessage] {
	return list[rootapi.QueuedMessage]{
		Path: mailQueuePage.Path, SearchLabel: "Find by sender or recipient",
		SearchIn: func(queued rootapi.QueuedMessage) string {
			return strings.Join(append([]string{queued.Sender}, queued.Recipients...), " ")
		},
		Columns: []listColumn[rootapi.QueuedMessage]{
			{Key: "message", Title: "Message", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: queued.ID, IsCode: true} }},
			{Key: "from", Title: "From", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: senderText(queued.Sender)} }},
			{Key: "to", Title: "To", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: recipientsText(queued)} }},
			{Key: "size", Title: "Size", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: files.SizeText(queued.SizeBytes)} }},
			{Key: "waiting", Title: "Waiting", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: minutesText(queued.AgeMinutes)} }},
			{Key: "why", Title: "Why", Cell: func(queued rootapi.QueuedMessage) Cell { return Cell{Text: mailqueue.WhyText(queued.Why)} }},
		},
	}
}

func senderText(sender string) string {
	if sender == "" {
		return mailSystemSender
	}
	return sender
}

// recipientsText is the first recipient that waits, with "and N more" for the others.
func recipientsText(queued rootapi.QueuedMessage) string {
	if len(queued.Recipients) == 0 {
		return noFigure
	}
	if queued.RecipientCount <= 1 {
		return queued.Recipients[0]
	}
	return queued.Recipients[0] + " and " + strconv.Itoa(queued.RecipientCount-1) + " more"
}

func minutesText(minutes int64) string {
	return carerules.DurationText(time.Duration(minutes) * time.Minute)
}

// mailQueueCards are Waiting (Exim's count, with the oldest listed), Frozen, and today's mail
// sent with its busiest hour and bounced with its share of what was sent.
func mailQueueCards(queue mailqueue.Queue, sent []figures.AccountMail, busiest figures.MailHour, hasBusiest bool) []FigureCard {
	waiting := FigureCard{Title: "Waiting", Figure: strconv.Itoa(queue.Waiting), Line: "Nothing waits"}
	if minutes, isThere := queue.OldestMinutes(); isThere {
		waiting.Line = "The oldest for " + minutesText(minutes)
	}
	var sentToday, bouncedToday int64
	for _, account := range sent {
		sentToday += account.Sent
		bouncedToday += account.Bounced
	}
	sentCard := FigureCard{Title: "Sent today", Figure: strconv.FormatInt(sentToday, 10), Line: "Nothing sent yet today"}
	if hasBusiest {
		sentCard.Line = "Peak " + strconv.FormatInt(busiest.Sent, 10) + " an hour at " + busiest.Start.Format("15:04")
	}
	bounced := FigureCard{Title: "Bounced today", Figure: strconv.FormatInt(bouncedToday, 10)}
	if sentToday > 0 {
		bounced.Line = oneDecimal(float64(bouncedToday)/float64(sentToday)*100) + "% of what was sent"
	}
	return []FigureCard{
		waiting,
		{Title: "Frozen", Figure: strconv.Itoa(queue.Frozen()), Line: "Given up on, kept for 7 days"},
		sentCard,
		bounced,
	}
}

// topSendersTable lists the accounts that sent the most today, each leading to its account, with
// its bounces and its mail of the daily limit: yellow from nearMailLimit, red when it is held.
func (site *site) topSendersTable(r *http.Request, actor accounts.Account, sent []figures.AccountMail) (Table, error) {
	table := Table{Label: "Most mail sent today", Columns: []Column{{Title: "Account"}, {Title: "Sent today"}, {Title: "Bounced"}, {Title: "Of its daily limit"}}}
	for _, mail := range sent[:min(len(sent), topSendersShown)] {
		account, err := site.accounts.Account(r.Context(), actor, accounts.LevelAdmin, mail.Username)
		if err != nil {
			return Table{}, err
		}
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: account.Username, Path: accountPageAtAdmin(account)},
			{Text: strconv.FormatInt(mail.Sent, 10)},
			{Text: strconv.FormatInt(mail.Bounced, 10)},
			ofDailyLimitCell(mail.Sent),
		}})
	}
	return table, nil
}

// ofDailyLimitCell is "912 of 1000", yellow from nearMailLimit, and red "1000 of 1000, held until
// midnight" from the limit on.
func ofDailyLimitCell(sent int64) Cell {
	text := strconv.FormatInt(sent, 10) + " of " + strconv.Itoa(monitorrules.MaxMailsPerDay)
	switch {
	case sent >= monitorrules.MaxMailsPerDay:
		return Cell{Status: Status(text + ", held until midnight")}
	case sent >= nearMailLimit:
		return Cell{Text: text, IsWarning: true}
	}
	return Cell{Text: text}
}

// changeQueuedMail hands the ticked messages to the mail queue as one Activity entry about the
// server. Rows that are no messages' numbers, none, more than may be ticked, or one twice are refused
// before the root service is asked; a message that left the queue since leaves all untouched and
// says so.
func (site *site) changeQueuedMail(w http.ResponseWriter, r *http.Request, actor accounts.Account, change func(ctx context.Context, ids []string, watcher steps.Watcher) error, phrase func(count int) string, notice string) {
	ticked := r.PostForm[TickedField]
	what := phrase(len(ticked))
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return what })
	err := change(r.Context(), ticked, watcher)
	switch {
	case errors.Is(err, mailqueue.ErrNotTickable):
		refuse(w)
	case errors.Is(err, mailqueue.ErrNotQueued):
		site.showMailQueue(w, r, actor, statusRefusedForm, ticked, Alert{Kind: Failure, Title: mailqueue.ErrNotQueued.Error()})
	case err != nil:
		log.Printf("%s failed: %v", what, err)
		message := Alert{Kind: Failure, Title: "The server did not do this."}
		if watcher.Entry() != 0 {
			message.Link = Link{Name: "Show details", Path: activityEntryPath(addressNumber(watcher.Entry()))}
		}
		site.showMailQueue(w, r, actor, http.StatusInternalServerError, ticked, message)
	default:
		sendOnWithNotice(w, r, mailQueuePage.Path, notice)
	}
}

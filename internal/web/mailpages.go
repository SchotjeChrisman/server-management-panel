package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/files"
	"serverpanel/internal/mail"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
)

// This file holds E-mail accounts of User level (113) for a finished domain of the account, with
// Create mail account (114), the page that answers it (115) and Modify mail account (116). The
// account's own mailbox belongs to no domain, so its 116 has an address of its own; the domain
// it was opened from is its way back.

var mailAccountsPage = domainPage{name: "E-mail accounts", segment: "mail/accounts"}

const (
	createMailAccountTitle  = "Create mail account"
	mailAccountCreatedTitle = "Mail account created"
	modifyMailAccountTitle  = "Modify mail account"
	// mainMailboxPath is Modify mail account for the account's own mailbox.
	mainMailboxPath = "/user/mail/main"

	// fieldMailAccount shows the address of the mailbox that 116 changes.
	fieldMailAccount = "account"
	sizeHelp         = "0 means no limit."
)

func createMailAccountPath(domain string) string {
	return mailAccountsPage.path(domain) + "/create"
}

func mailAccountPath(domain, name string) string {
	return mailAccountsPage.path(domain) + "/" + name
}

func deleteMailAccountsPath(domain string) string {
	return mailAccountsPage.path(domain) + "/delete"
}

// mainMailboxPathFrom is Modify mail account for the account's own mailbox, opened from a
// domain's E-mail accounts, which is its way back.
func mainMailboxPathFrom(domain string) string {
	return mainMailboxPath + "?" + url.Values{paramDomain: {domain}}.Encode()
}

// addMailRoutes registers the pages. No mail name is "create" or "delete".
//
//	GET       /user/domains/{domain}/mail/accounts             the mailboxes of the domain
//	GET POST  /user/domains/{domain}/mail/accounts/create      create one
//	GET POST  /user/domains/{domain}/mail/accounts/{mailbox}   change one
//	POST      /user/domains/{domain}/mail/accounts/delete      delete the ticked ones, after the typed word
//	GET POST  /user/mail/main                                  the password of the account's own mailbox
//
// The pages of the catch-all, the forwarders, the autoresponders, the vacation messages and the
// spam filters register theirs in their own files.
func (site *site) addMailRoutes(mux *http.ServeMux) {
	site.addCatchAllRoutes(mux)
	site.addForwarderRoutes(mux)
	site.addAutoresponderRoutes(mux)
	site.addVacationRoutes(mux)
	site.addSpamFilterRoutes(mux)
	pages := domainPagesPath + mailAccountsPage.segment
	mux.Handle("GET "+pages, site.atFinishedDomain(site.showMailAccounts))
	mux.Handle("GET "+pages+"/create", site.atFinishedDomain(site.createMailAccountForm))
	mux.Handle("POST "+pages+"/create", site.atFinishedDomain(site.createMailAccount))
	mux.Handle("GET "+pages+"/{mailbox}", site.atFinishedDomain(site.modifyMailAccountForm))
	mux.Handle("POST "+pages+"/{mailbox}", site.atFinishedDomain(site.modifyMailAccount))
	mux.Handle("POST "+pages+"/delete", site.atFinishedDomain(site.deleteMailAccounts))
	mux.Handle("GET "+mainMailboxPath, site.at(accounts.LevelUser, site.showMainMailbox))
	mux.Handle("POST "+mainMailboxPath, site.at(accounts.LevelUser, site.setMainMailboxPassword))
}

// What the Activity entries of the jobs are called, from the address or the domain.
func whatCreatesMailAccount(address string) string  { return "Create mail account " + address }
func whatModifiesMailAccount(address string) string { return "Modify mail account " + address }
func whatDeletesMailAccounts(domain string) string  { return "Delete mail accounts of " + domain }
func whatSetsMainMailboxPassword(string) string     { return "Set password of the account's mailbox" }

// mailNotes are the lines above every page of a domain's mail: why nothing can be changed now,
// and that the domain's mail goes to another server. isNotInstalled says that the root service
// answered so.
func (site *site) mailNotes(ctx context.Context, domain sites.Domain, isNotInstalled bool) ([]Alert, error) {
	var notes []Alert
	switch {
	case isNotInstalled:
		notes = append(notes, Alert{Kind: Warning, Title: mail.NotInstalledText})
	case !site.mail.HasHostname():
		notes = append(notes, Alert{Kind: Warning, Title: mail.NoHostnameText})
	}
	goesElsewhere, err := site.mail.GoesElsewhere(ctx, domain)
	if err != nil {
		return nil, err
	}
	if goesElsewhere {
		notes = append(notes, Alert{Kind: Warning, Title: "Mail for " + domain.Name + " goes to another server: its MX records do not name this one.",
			Text: "What is set here works for mail that still arrives here."})
	}
	return notes, nil
}

func (site *site) showMailAccounts(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showMailAccountsWith(w, r, actor, domain, http.StatusOK, nil, Alert{}, TypedConfirm{})
}

// showMailAccountsWith shows the list. After a request that was refused or failed, ticked holds
// the rows that were ticked and message says what happened. In answer to "Delete selected",
// ticked holds the rows to delete and asking is the question about them.
func (site *site) showMailAccountsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, ticked []string, message Alert, asking TypedConfirm) {
	listing, err := site.mail.Mailboxes(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	notes, err := site.mailNotes(r.Context(), domain, listing.IsNotInstalled)
	if err != nil {
		fail(w, err)
		return
	}
	list := mailAccountsList(domain.Name, site.now())
	shown := list.show(list.query(r), listing.Mailboxes)
	table := Table{Label: mailAccountsPage.name, Form: tickedRowsForm, Columns: shown.Columns}
	for _, mailbox := range shown.Items {
		table.Rows = append(table.Rows, Row{
			Key: mailbox.Name, Label: mailbox.Address, CannotBeTicked: mailbox.IsAccountsOwn,
			Ticked: slices.Contains(ticked, mailbox.Name), Cells: list.cells(mailbox),
		})
	}
	toolbar := Toolbar{
		Form: tickedRowsForm,
		Buttons: []ToolbarButton{
			{Label: createMailAccountTitle, Path: createMailAccountPath(domain.Name)},
			{Label: "Delete selected", PostsTo: deleteMailAccountsPath(domain.Name)},
		},
		Paging: shown.Paging,
	}
	ownAddress := listing.Mailboxes[0].Address
	showInFrame(w, r, status, actor, accounts.LevelUser, "ticked-list", Page{
		Title:      mailAccountsPage.name,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Notes:      notes,
		Message:    message,
		Content: TickedList{
			Toolbar: toolbar, Table: table, Asking: asking,
			Below: ownAddress + " belongs to the account and cannot be deleted.",
		},
	})
}

func mailAccountsList(domain string, now time.Time) list[mail.Mailbox] {
	return list[mail.Mailbox]{
		Path:     mailAccountsPage.path(domain),
		SearchIn: func(mailbox mail.Mailbox) string { return mailbox.Address },
		Columns: []listColumn[mail.Mailbox]{
			{Key: "account", Title: "Account", Cell: func(mailbox mail.Mailbox) Cell { return Cell{Text: mailbox.Address} }},
			{
				Key: "used", Title: "Used",
				Cell:    func(mailbox mail.Mailbox) Cell { return Cell{Text: usedText(mailbox)} },
				Compare: func(a, b mail.Mailbox) int { return cmp.Compare(a.UsedBytes, b.UsedBytes) },
			},
			{
				Key: "last-sign-in", Title: "Last sign-in",
				Cell:    func(mailbox mail.Mailbox) Cell { return Cell{Text: lastSignInText(mailbox.LastSignIn, now)} },
				Compare: func(a, b mail.Mailbox) int { return a.LastSignIn.Compare(b.LastSignIn) },
			},
			{Key: "password", Title: "Password", Cell: func(mailbox mail.Mailbox) Cell {
				switch {
				case mailbox.IsNotFinished:
					return Cell{Status: NotFinished}
				case mailbox.IsAccountsOwn:
					return Cell{Text: "change", Path: mainMailboxPathFrom(domain)}
				}
				return Cell{Text: "change", Path: mailAccountPath(domain, mailbox.Name)}
			}},
		},
	}
}

// usedText is what a mailbox holds as a file's size is written, with its limit: "0.2 GB of 5 GB",
// the size alone without a limit, and "-" when it could not be read.
func usedText(mailbox mail.Mailbox) string {
	if !mailbox.IsUsageKnown {
		return notCounted
	}
	used := files.SizeText(mailbox.UsedBytes)
	if mailbox.SizeMB == 0 {
		return used
	}
	return used + " of " + files.SizeText(int64(mailbox.SizeMB)*bytesInMegabyte)
}

const bytesInMegabyte = 1024 * 1024

// lastSignInText is when a mailbox last signed in: "Today 12:31", "3 December", "3 December 2025"
// in another year, or "Never".
func lastSignInText(moment, now time.Time) string {
	if moment.IsZero() {
		return "Never"
	}
	moment, now = moment.In(time.Local), now.In(time.Local)
	switch {
	case moment.Format(time.DateOnly) == now.Format(time.DateOnly):
		return "Today " + moment.Format("15:04")
	case moment.Year() == now.Year():
		return moment.Format("2 January")
	}
	return dateText(moment)
}

// mailFormBreadcrumb is the breadcrumb of 114, 115 and 116: under the domain's E-mail accounts.
func mailFormBreadcrumb(domain string) []Link {
	return domainBreadcrumb(domain, mailAccountsPage.link(domain))
}

// showMailForm shows a form of the mail with the lines every page of the domain's mail has.
func (site *site) showMailForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, page Page) {
	notes, err := site.mailNotes(r.Context(), domain, false)
	if err != nil {
		fail(w, err)
		return
	}
	page.Notes = notes
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", page)
}

// answerMailRefusal answers a change of the mail that was not made: a refusal and a failure show
// the page again with its form as it was sent, and the reason.
func (site *site) answerMailRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, page Page, form Form, err error) {
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	page.Content, page.Message = form, why.message
	site.showMailForm(w, r, actor, domain, why.status, page)
}

func mailPasswordField(name, label, help string, isRequired bool) Field {
	return Field{Kind: Password, Name: name, Label: label, Required: isRequired, Autocomplete: "new-password", Help: help}
}

func mailboxSizeField(value string) Field {
	return Field{Kind: Text, Name: mail.FieldSize, Label: "Mailbox size (MB)", Value: value, Numeric: true, Help: sizeHelp}
}

func mailAccountField(address string) Field {
	return Field{Kind: Text, Name: fieldMailAccount, Label: "Account", Value: address, Disabled: true}
}

func (site *site) createMailAccountForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showMailForm(w, r, actor, domain, http.StatusOK, Page{
		Title: createMailAccountTitle, Breadcrumb: mailFormBreadcrumb(domain.Name), Content: newMailAccountForm(domain.Name, mail.TypedMailbox{Size: "0"}),
	})
}

// newMailAccountForm is the form of 114: empty with no size limit, or after a refused request
// what was typed, without the password.
func newMailAccountForm(domain string, typed mail.TypedMailbox) Form {
	return Form{
		Action: createMailAccountPath(domain), Submit: "Create", CancelPath: mailAccountsPage.path(domain),
		Fields: []Field{
			{
				Kind: Text, Name: mail.FieldName, Label: "Username", Value: typed.Name, After: "@" + domain, Required: true, Autocomplete: "off",
				Help: "A name that a mail account or forwarder already has cannot be used.",
			},
			mailPasswordField(mail.FieldPassword, "Password", "", true),
			mailboxSizeField(typed.Size),
		},
	}
}

func (site *site) createMailAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := mail.TypedMailbox{
		Name: r.PostFormValue(mail.FieldName), Password: r.PostFormValue(mail.FieldPassword), Size: r.PostFormValue(mail.FieldSize),
	}
	address, err := site.mail.CreateMailbox(r.Context(), actor, domain, typed, site.watchJobs(r, actor.Username, whatCreatesMailAccount))
	if err != nil {
		site.answerMailRefusal(w, r, actor, domain, Page{Title: createMailAccountTitle, Breadcrumb: mailFormBreadcrumb(domain.Name)}, newMailAccountForm(domain.Name, typed), err)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "mail-account-created", Page{
		Title:      mailAccountCreatedTitle,
		Breadcrumb: mailFormBreadcrumb(domain.Name),
		Content:    mailAccountCreated(address, domain.Name, site.settings.Current().Text(settings.Hostname)),
	})
}

// MailAccountCreated is the data of the page "mail-account-created": the settings of the new
// mailbox for a mail program.
type MailAccountCreated struct {
	Created  Alert
	Settings []MailSetting
	BackPath string
}

// MailSetting is one line of the settings for the mail program.
type MailSetting struct {
	Term  string
	Value string
	// IsName says the value is a name the mail program is given as it is, drawn in letters of
	// one width.
	IsName bool
}

// mailAccountCreated is the page for a new mailbox. The mail servers serve the certificate for the
// hostname under every name, so the mail program is given the hostname; while none is set, the
// domain's mail name.
func mailAccountCreated(address, domain, hostname string) MailAccountCreated {
	mailServer := hostname
	if mailServer == "" {
		mailServer = "mail." + domain
	}
	return MailAccountCreated{
		Created: Alert{Kind: Success, Title: address + " can receive mail now"},
		Settings: []MailSetting{
			{Term: "Username", Value: address, IsName: true},
			{Term: "Password", Value: "The one just entered"},
			{Term: "Incoming mail server", Value: mailServer, IsName: true},
			{Term: "Outgoing mail server", Value: mailServer, IsName: true},
			{Term: "Outgoing mail", Value: "Needs authentication, with the same username and password"},
			{Term: "Ports", Value: "IMAP 993 or POP3 995 for incoming mail, 587 for outgoing mail, each with TLS."},
		},
		BackPath: mailAccountsPage.path(domain),
	}
}

func (site *site) modifyMailAccountForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	mailbox, err := site.mail.Mailbox(r.Context(), domain, r.PathValue("mailbox"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	form := modifyMailAccountForm(domain.Name, mailbox, strconv.Itoa(mailbox.SizeMB))
	site.showMailForm(w, r, actor, domain, http.StatusOK, Page{Title: modifyMailAccountTitle, Breadcrumb: mailFormBreadcrumb(domain.Name), Content: form})
}

// modifyMailAccountForm is the form of 116 for a mailbox of a domain with this size in its box.
func modifyMailAccountForm(domain string, mailbox mail.Mailbox, size string) Form {
	return Form{
		Action: mailAccountPath(domain, mailbox.Name), Submit: "Update", CancelPath: mailAccountsPage.path(domain),
		Fields: []Field{
			mailAccountField(mailbox.Address),
			mailPasswordField(mail.FieldPassword, "New password", "Empty keeps the password.", false),
			mailboxSizeField(size),
		},
	}
}

func (site *site) modifyMailAccount(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	mailbox, err := site.mail.Mailbox(r.Context(), domain, r.PathValue("mailbox"))
	if err != nil {
		answerServiceError(w, err)
		return
	}
	typed := mail.TypedMailbox{Password: r.PostFormValue(mail.FieldPassword), Size: r.PostFormValue(mail.FieldSize)}
	err = site.mail.ChangeMailbox(r.Context(), actor, domain, mailbox.Name, typed, site.watchJobs(r, actor.Username, whatModifiesMailAccount))
	if err == nil {
		sendOnWithNotice(w, r, mailAccountsPage.path(domain.Name), noticeMailboxSaved)
		return
	}
	site.answerMailRefusal(w, r, actor, domain, Page{Title: modifyMailAccountTitle, Breadcrumb: mailFormBreadcrumb(domain.Name)}, modifyMailAccountForm(domain.Name, mailbox, typed.Size), err)
}

// deleteMailAccounts answers "Delete selected" with the question about the ticked rows, and
// deletes them when the request carries the word the question asks for.
func (site *site) deleteMailAccounts(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, mailAccountsPage.path(domain.Name), http.StatusSeeOther)
		return
	}
	going, err := site.mail.MailboxesNamed(r.Context(), domain, ticked)
	if err != nil {
		site.answerMailAccountsRefusal(w, r, actor, domain, ticked, err)
		return
	}
	isConfirmed, question, status := deleteMailAccountsQuestion(domain.Name, going).answeredBy(r)
	if !isConfirmed {
		site.showMailAccountsWith(w, r, actor, domain, status, ticked, Alert{}, question)
		return
	}
	err = site.mail.DeleteMailboxes(r.Context(), actor, domain, ticked, site.watchJobs(r, actor.Username, whatDeletesMailAccounts))
	if err != nil {
		site.answerMailAccountsRefusal(w, r, actor, domain, ticked, err)
		return
	}
	sendOnWithNotice(w, r, mailAccountsPage.path(domain.Name), noticeMailboxesDeleted)
}

// answerMailAccountsRefusal answers a delete that was not done: the list again with the ticked
// rows and the reason, or a refusal of its own.
func (site *site) answerMailAccountsRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, ticked []string, err error) {
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	message := why.message
	if why.fieldError != nil {
		message = refusalMessage(why.fieldError)
	}
	site.showMailAccountsWith(w, r, actor, domain, why.status, ticked, message, TypedConfirm{})
}

// deleteMailAccountsQuestion is the question asked before these mailboxes are deleted.
func deleteMailAccountsQuestion(domain string, going []mail.Mailbox) TypedConfirm {
	names, addresses := make([]string, len(going)), make([]string, len(going))
	for position, mailbox := range going {
		names[position], addresses[position] = mailbox.Name, mailbox.Address
	}
	question := TypedConfirm{
		Title:    "Delete mail account " + addresses[0] + "?",
		Text:     "Deletes the mail account and all mail in it. This cannot be undone.",
		Word:     accounts.ConfirmationWord(addresses),
		Confirm:  "Delete mail account",
		PostsTo:  deleteMailAccountsPath(domain),
		Ticked:   names,
		ListPath: mailAccountsPage.path(domain),
	}
	if len(going) > 1 {
		question.Title = "Delete " + counted(len(going), "mail account") + "?"
		question.Text = "Deletes the " + counted(len(going), "mail account") + " and all mail in them. This cannot be undone."
		question.Confirm += "s"
	}
	return question
}

// mailWayBack returns the domain whose E-mail accounts the page of the account's own mailbox
// leads back to: the chosen one, as the home page chooses it from the address or here from the
// form too. It must be a finished domain of the account, since the mailbox exists only once the
// account has one; isOwn is false, and the request answered, otherwise.
func (site *site) mailWayBack(w http.ResponseWriter, r *http.Request, actor accounts.Account) (domain sites.Domain, isOwn bool) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return sites.Domain{}, false
	}
	asked := r.URL.Query()
	if r.Method == http.MethodPost {
		asked = r.PostForm
	}
	name, isOwn := chosenDomainIn(asked, own)
	chosen := domainNamed(own, name)
	if !isOwn || chosen.Name == "" || chosen.NotFinished {
		refuse(w)
		return sites.Domain{}, false
	}
	return chosen, true
}

// mainMailboxPage is the page of 116 for the account's own mailbox opened from a domain, under
// the line that says how it signs in; mainMailboxForm is its form, with the password alone.
func mainMailboxPage(domain, username string) Page {
	return Page{
		Title:       modifyMailAccountTitle,
		Breadcrumb:  mailFormBreadcrumb(domain),
		Description: "This mailbox signs in as " + username + ", without a domain. It cannot sign in until a password is set here.",
	}
}

func mainMailboxForm(domain, username string) Form {
	return Form{
		Action: mainMailboxPath, Submit: "Update", CancelPath: mailAccountsPage.path(domain),
		Hidden: []HiddenField{{Name: paramDomain, Value: domain}},
		Fields: []Field{mailAccountField(username), mailPasswordField(mail.FieldPassword, "New password", "", true)},
	}
}

func (site *site) showMainMailbox(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	wayBack, isOwn := site.mailWayBack(w, r, actor)
	if isOwn {
		page := mainMailboxPage(wayBack.Name, actor.Username)
		page.Content = mainMailboxForm(wayBack.Name, actor.Username)
		site.showMailForm(w, r, actor, wayBack, http.StatusOK, page)
	}
}

func (site *site) setMainMailboxPassword(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	wayBack, isOwn := site.mailWayBack(w, r, actor)
	if !isOwn {
		return
	}
	err := site.mail.SetMainPassword(r.Context(), actor, r.PostFormValue(mail.FieldPassword), site.watchJobs(r, actor.Username, whatSetsMainMailboxPassword))
	if err == nil {
		sendOnWithNotice(w, r, mailAccountsPage.path(wayBack.Name), noticeMailboxSaved)
		return
	}
	site.answerMailRefusal(w, r, actor, wayBack, mainMailboxPage(wayBack.Name, actor.Username), mainMailboxForm(wayBack.Name, actor.Username), err)
}

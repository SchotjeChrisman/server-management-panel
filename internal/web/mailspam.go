package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
)

// This file holds Spam filters of User level (128) for a finished domain of the account: the
// short form that adds a block, the adult filter's switch, and the blocks with "Delete selected",
// which asks the list's ordinary question since no mail is lost by it.

var spamFiltersPage = domainPage{name: "Spam filters", segment: "mail/spam"}

// What the choice of the form calls each kind of block, and the list calls it.
var (
	blockChoices = map[mailrules.BlockKind]string{
		mailrules.BlockAddress: "Block an address",
		mailrules.BlockDomain:  "Block a domain",
		mailrules.BlockWord:    "Block mail with a word",
		mailrules.BlockSize:    "Block mail larger than (KB)",
	}
	blockKindNames = map[mailrules.BlockKind]string{
		mailrules.BlockAddress: "Address",
		mailrules.BlockDomain:  "Domain",
		mailrules.BlockWord:    "Word",
		mailrules.BlockSize:    "Size",
	}
)

func addBlockPath(domain string) string     { return spamFiltersPage.path(domain) + "/blocks/create" }
func deleteBlocksPath(domain string) string { return spamFiltersPage.path(domain) + "/blocks/delete" }
func adultFilterPath(domain string) string  { return spamFiltersPage.path(domain) + "/adult" }

// addSpamFilterRoutes registers the page:
//
//	GET   /user/domains/{domain}/mail/spam                  the blocks and the adult filter
//	POST  /user/domains/{domain}/mail/spam/blocks/create    add a block
//	POST  /user/domains/{domain}/mail/spam/blocks/delete    delete the ticked blocks
//	POST  /user/domains/{domain}/mail/spam/adult            turn the adult filter on or off
func (site *site) addSpamFilterRoutes(mux *http.ServeMux) {
	page := domainPagesPath + spamFiltersPage.segment
	mux.Handle("GET "+page, site.atFinishedDomain(site.showSpamFilters))
	mux.Handle("POST "+page+"/blocks/create", site.atFinishedDomain(site.addBlock))
	mux.Handle("POST "+page+"/blocks/delete", site.atFinishedDomain(site.deleteBlocks))
	mux.Handle("POST "+page+"/adult", site.atFinishedDomain(site.setAdultFilter))
}

func whatAddsBlock(domain string) string       { return "Add block to " + domain }
func whatDeletesBlocks(domain string) string   { return "Delete blocks of " + domain }
func whatSetsAdultFilter(domain string) string { return "Set adult filter of " + domain }

func (site *site) showSpamFilters(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showSpamFiltersWith(w, r, actor, domain, rowsState{status: http.StatusOK})
}

// showSpamFiltersWith shows the page. After a request that was refused or failed, state holds
// what was typed and ticked and why nothing was done.
func (site *site) showSpamFiltersWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, state rowsState) {
	filters, err := site.mail.SpamFilters(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	notes, err := site.mailNotes(r.Context(), domain, false)
	if err != nil {
		fail(w, err)
		return
	}
	add := blockForm(domain.Name, state.typed)
	if state.addError != nil {
		add = add.withError(state.addError)
	}
	table := Table{Label: spamFiltersPage.name, Form: tickedRowsForm, Columns: []Column{{Title: "Blocks"}, {Title: "Kind"}}}
	for _, block := range filters.Blocks {
		key, shown := strconv.FormatInt(block.Number, 10), blockText(block.Block)
		table.Rows = append(table.Rows, Row{
			Key: key, Label: shown, Ticked: slices.Contains(state.ticked, key),
			Cells: []Cell{{Text: shown}, {Text: blockKindNames[block.Kind]}},
		})
	}
	deletePath := deleteBlocksPath(domain.Name)
	showInFrame(w, r, state.status, actor, accounts.LevelUser, "site-rows", Page{
		Title:      spamFiltersPage.name,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Notes:      notes,
		Message:    state.message,
		Content: SiteRows{
			Add:        add,
			Setting:    adultFilterForm(domain.Name, filters.IsAdultFiltered),
			Table:      table,
			DeletePath: deletePath,
			Confirm: ConfirmDialog{
				ID: confirmDelete, Form: tickedRowsForm, PostsTo: deletePath, Confirm: "Delete",
				Title: "Delete the ticked blocks?", Text: "Mail they held back is taken again.",
			},
		},
	})
}

// blockText is a block as the list shows it: what it blocks, and a size in words.
func blockText(block mailrules.Block) string {
	if block.Kind == mailrules.BlockSize {
		return "Larger than " + block.Value + " KB"
	}
	return block.Value
}

// blockForm is the short form that adds a block, with what a refused request typed; nil on a
// first view.
func blockForm(domain string, typed url.Values) Form {
	var kinds []Option
	for _, kind := range mailrules.BlockKinds {
		kinds = append(kinds, Option{Value: string(kind), Label: blockChoices[kind]})
	}
	return Form{
		Action: addBlockPath(domain), Submit: "Block",
		Fields: []Field{
			{Kind: Select, Name: mail.FieldBlockKind, Label: "What to block", HidesLabel: true, Value: typed.Get(mail.FieldBlockKind), Options: kinds},
			{
				Kind: Text, Name: mail.FieldBlockValue, Label: "Blocked", HidesLabel: true, Placeholder: "spammer@example.org",
				Value: typed.Get(mail.FieldBlockValue), Required: true, Autocomplete: "off", Wide: true,
			},
		},
	}
}

func adultFilterForm(domain string, isOn bool) Form {
	return Form{
		Action: adultFilterPath(domain), Submit: "Save",
		Fields: []Field{{Kind: Switch, Name: mail.FieldAdult, Label: "Adult filter", Checked: isOn, Help: "Blocks mail that contains adult words."}},
	}
}

func (site *site) addBlock(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	kind, value := r.PostFormValue(mail.FieldBlockKind), r.PostFormValue(mail.FieldBlockValue)
	err := site.mail.AddBlock(r.Context(), domain, kind, value, site.watchJobs(r, actor.Username, whatAddsBlock))
	site.answerSpamFilterChange(w, r, actor, domain, err, rowsState{typed: r.PostForm}, noticeBlockAdded)
}

func (site *site) deleteBlocks(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, spamFiltersPage.path(domain.Name), http.StatusSeeOther)
		return
	}
	err := site.mail.DeleteBlocks(r.Context(), domain, ticked, site.watchJobs(r, actor.Username, whatDeletesBlocks))
	site.answerSpamFilterChange(w, r, actor, domain, err, rowsState{ticked: ticked}, noticeBlocksDeleted)
}

func (site *site) setAdultFilter(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	err := site.mail.SetAdultFilter(r.Context(), domain, r.PostForm.Has(mail.FieldAdult), site.watchJobs(r, actor.Username, whatSetsAdultFilter))
	site.answerSpamFilterChange(w, r, actor, domain, err, rowsState{}, noticeAdultFilterSaved)
}

// answerSpamFilterChange answers a request that changed the spam filters. A change that worked
// sends the browser on to the notice of the key. A refusal and a failure show the page again as
// state has it, with the reason: under the field of the form that adds when it names one there,
// else as the page's message.
func (site *site) answerSpamFilterChange(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, err error, state rowsState, noticeKey string) {
	if err == nil {
		sendOnWithNotice(w, r, spamFiltersPage.path(domain.Name), noticeKey)
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	state.status, state.message = why.status, why.message
	if refused := why.fieldError; refused != nil {
		if refused.Field == "" || state.typed == nil {
			state.message = refusalMessage(refused)
		} else {
			state.addError = refused
		}
	}
	site.showSpamFiltersWith(w, r, actor, domain, state)
}

package web

import (
	"cmp"
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
	"serverpanel/internal/usage"
)

// This file holds Domain setup of User level: the list of the account's domains with suspend
// and delete, and Add another domain. The domains are those of the session's account; a
// reseller or an admin works on a user's domains by signing in as it.

var (
	domainSetupPage = Link{Name: "Domain setup", Path: "/user/domains"}
	addDomainPage   = Link{Name: "Add another domain", Path: "/user/domains/add"}
)

const (
	suspendDomainsPath = "/user/domains/suspend"
	deleteDomainsPath  = "/user/domains/delete"
	// fieldCertificate is the tick of Add another domain that asks Let's Encrypt for the new
	// domain, there for an account with the SSL limit.
	fieldCertificate = "certificate"
	// paramDomain names the chosen domain in the address of the User level home page.
	paramDomain = "domain"
)

func (site *site) addDomainRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+domainSetupPage.Path, site.at(accounts.LevelUser, site.showDomains))
	mux.Handle("GET "+addDomainPage.Path, site.at(accounts.LevelUser, site.addDomainForm))
	mux.Handle("POST "+addDomainPage.Path, site.at(accounts.LevelUser, site.addDomain))
	mux.Handle("POST "+suspendDomainsPath, site.at(accounts.LevelUser, site.suspendDomains))
	mux.Handle("POST "+deleteDomainsPath, site.at(accounts.LevelUser, site.deleteDomains))
}

// chosenDomainPath is the User level home page with one domain chosen: where a domain's name
// leads.
func chosenDomainPath(domain string) string {
	return UserLevel.Path + "?" + paramDomain + "=" + domain
}

func (site *site) showDomains(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showDomainsWith(w, r, actor, http.StatusOK, nil, Alert{}, TypedConfirm{})
}

// showDomainsWith shows the list. After a request that was refused or failed, ticked holds the
// rows that were ticked and message says what happened. In answer to Delete, ticked holds the
// rows to delete and asking is the question about them.
func (site *site) showDomainsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert, asking TypedConfirm) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	subdomainCounts, err := site.sites.SubdomainCounts(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	figures, err := site.usage.DomainFigures(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	bandwidthOf := func(domain sites.Domain) usage.Figure { return figures[domain.Name].Bandwidth }
	diskOf := func(domain sites.Domain) usage.Figure { return figures[domain.Name].Disk }
	list := list[sites.Domain]{
		Path:     domainSetupPage.Path,
		SearchIn: func(domain sites.Domain) string { return domain.Name },
		Columns: []listColumn[sites.Domain]{
			{Key: "domain", Title: "Domain", Cell: func(domain sites.Domain) Cell {
				return Cell{Text: domain.Name, Path: chosenDomainPath(domain.Name)}
			}},
			domainFigureColumn("bandwidth", "Bandwidth", bandwidthOf),
			domainFigureColumn("disk", "Disk", diskOf),
			{
				Key: "subdomains", Title: "Subdomains",
				Cell:    func(domain sites.Domain) Cell { return Cell{Text: strconv.Itoa(subdomainCounts[domain.Name])} },
				Compare: func(a, b sites.Domain) int { return cmp.Compare(subdomainCounts[a.Name], subdomainCounts[b.Name]) },
			},
			{Key: "status", Title: columnStatus, Cell: func(domain sites.Domain) Cell { return Cell{Status: statusOfDomain(domain)} }},
		},
	}
	shown := list.show(list.query(r), own)
	var rows []Row
	for _, domain := range shown.Items {
		rows = append(rows, Row{Key: domain.Name, Ticked: slices.Contains(ticked, domain.Name), Cells: list.cells(domain)})
	}
	toolbar := Toolbar{
		Buttons: []ToolbarButton{
			{Label: addDomainPage.Name, Path: addDomainPage.Path},
			{Label: "Suspend / unsuspend", PostsTo: suspendDomainsPath},
		},
		Paging: shown.Paging,
	}
	table := Table{Label: domainSetupPage.Name, Columns: shown.Columns, Rows: rows}
	showInFrame(w, r, status, actor, accounts.LevelUser, "ticked-list", Page{
		Title:       domainSetupPage.Name,
		Description: "The domains hosted on this account. Open one to work on it.",
		Breadcrumb:  []Link{UserLevel},
		Message:     message,
		Content:     newAskingList(table, toolbar, deleteDomainsPath, asking),
	})
}

func statusOfDomain(domain sites.Domain) Status {
	switch {
	case domain.NotFinished:
		return NotFinished
	case domain.Suspended:
		return Suspended
	}
	return Active
}

func (site *site) addDomainForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showAddDomainForm(w, r, actor, http.StatusOK, "", true, nil)
}

// showAddDomainForm shows Add another domain. After a refused request, typed is the name that
// was typed, wantsCertificate the tick as it was sent and fieldError what was wrong with it.
func (site *site) showAddDomainForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed string, wantsCertificate bool, fieldError *accounts.FieldError) {
	form := Form{
		Action:     addDomainPage.Path,
		Submit:     "Create",
		CancelPath: domainSetupPage.Path,
		Fields: []Field{
			domainField(typed),
			phpVersionField(),
		},
	}
	address, hasAddress, err := site.ips.AddressOf(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	if actor.Limits.SSL && hasAddress {
		form.Fields = append(form.Fields, Field{
			Kind: Checkbox, Name: fieldCertificate, Label: "Request a Let's Encrypt certificate", Checked: wantsCertificate,
			Help: "The domain must already point at " + address + ".",
		})
	}
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "one-form", Page{
		Title:      addDomainPage.Name,
		Breadcrumb: []Link{UserLevel, domainSetupPage},
		Content:    form,
	})
}

func (site *site) addDomain(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	name := r.PostFormValue(sites.FieldDomain)
	wantsCertificate := actor.Limits.SSL && r.PostFormValue(fieldCertificate) == "on"
	if r.PostFormValue(sites.FieldPHPVersion) != sites.PHPVersion {
		refused := &accounts.FieldError{Field: sites.FieldPHPVersion, Message: "Choose a PHP version of the list."}
		site.showAddDomainForm(w, r, actor, statusRefusedForm, name, wantsCertificate, refused)
		return
	}
	err := site.sites.Add(r.Context(), actor, name, site.watchJobs(r, actor.Username, whatAddsDomain))
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		// The row is written by now, so the list shows the domain as not finished.
		log.Printf("the domain %s of %s was not created: %v", name, actor.Username, err)
		message := Alert{Kind: Failure, Title: "Domain " + name + " could not be created", Text: failed.Reason + " It is listed as not finished: delete it and add it again."}
		site.showDomainsWith(w, r, actor, http.StatusInternalServerError, nil, message, TypedConfirm{})
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showAddDomainForm(w, r, actor, statusRefusedForm, name, wantsCertificate, fieldError)
		}
		return
	}
	if !wantsCertificate {
		sendOnWithNotice(w, r, domainSetupPage.Path, noticeDomainAdded)
		return
	}
	site.showDomainsWith(w, r, actor, http.StatusOK, nil, site.requestCertificateOfNewDomain(r, actor, name), TypedConfirm{})
}

// requestCertificateOfNewDomain runs the job of Let's Encrypt for a domain that was just added,
// as an Activity entry of its own, and returns what the list says about it. A domain whose
// certificate was not issued stays as added, serving the server's certificate.
func (site *site) requestCertificateOfNewDomain(r *http.Request, actor accounts.Account, name string) Alert {
	err := site.certificates.RequestLetsEncrypt(r.Context(), actor, name, site.watchJobs(r, actor.Username, whatRequestsCertificate))
	if err != nil {
		log.Printf("the certificate of the new domain %s of %s was not issued: %v", name, actor.Username, err)
		return Alert{Kind: Warning, Title: name + " was added. The certificate was not issued; SSL certificates says why."}
	}
	return Alert{
		Kind: Success, Title: name + " is online", Text: "The certificate was issued and the site answers on HTTPS.",
		Link: Link{Name: "Open the site", Path: "https://" + name + "/"},
	}
}

// whatAddsDomain names the Activity entry of the job that adds a domain.
func whatAddsDomain(domain string) string {
	return "Add domain " + domain
}

func (site *site) suspendDomains(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	suspendLabel := func(domain sites.Domain) string {
		if domain.Suspended {
			return "Unsuspend"
		}
		return "Suspend"
	}
	site.changeTickedDomains(w, r, actor, site.sites.Suspend, suspendLabel, noticeDomainsSuspended)
}

// deleteDomains answers the Delete button with the question about the ticked rows, and deletes
// them when the request carries the word the question asks for.
func (site *site) deleteDomains(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, domainSetupPage.Path, http.StatusSeeOther)
		return
	}
	own, err := site.sites.Named(r.Context(), actor, ticked)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	paired, err := site.pairedDomains(r.Context(), own)
	if err != nil {
		fail(w, err)
		return
	}
	isConfirmed, question, status := deleteDomainsQuestion(own, paired).answeredBy(r)
	if !isConfirmed {
		site.showDomainsWith(w, r, actor, status, ticked, Alert{}, question)
		return
	}
	deleteLabel := func(sites.Domain) string { return "Delete" }
	site.changeTickedDomains(w, r, actor, site.sites.Delete, deleteLabel, noticeDomainsDeleted)
}

// pairedDomains returns the names of those of these domains that have a pair of name servers,
// which goes with them.
func (site *site) pairedDomains(ctx context.Context, domains []sites.Domain) ([]string, error) {
	var paired []string
	for _, domain := range domains {
		hasPair, err := site.dns.HasPair(ctx, domain.Name)
		if err != nil {
			return nil, err
		}
		if hasPair {
			paired = append(paired, domain.Name)
		}
	}
	return paired, nil
}

// pairsText names the name servers that go with domains: " and its name servers ns1.example.com
// and ns2.example.com"; empty when there are none.
func pairsText(paired []string, isOne bool) string {
	if len(paired) == 0 {
		return ""
	}
	var pairs []string
	for _, domain := range paired {
		pairs = append(pairs, "ns1."+domain+" and ns2."+domain)
	}
	whose := "their"
	if isOne {
		whose = "its"
	}
	return ", and " + whose + " name servers " + strings.Join(pairs, ", ")
}

// deleteDomainsQuestion is the question asked before these domains are deleted. paired are
// those of them that have name servers, which go with them.
func deleteDomainsQuestion(domains []sites.Domain, paired []string) TypedConfirm {
	names := make([]string, len(domains))
	for position, domain := range domains {
		names[position] = domain.Name
	}
	question := TypedConfirm{
		Title:    "Delete domain " + names[0] + "?",
		Text:     "Deletes the domain with its site, its mail and every file in its folder" + pairsText(paired, true) + ". This cannot be undone.",
		Word:     accounts.ConfirmationWord(names),
		Confirm:  "Delete domain",
		PostsTo:  deleteDomainsPath,
		Ticked:   names,
		ListPath: domainSetupPage.Path,
	}
	if len(names) > 1 {
		question.Title = "Delete " + counted(len(names), "domain") + "?"
		question.Text = "Deletes the " + counted(len(names), "domain") + " with their sites, their mail and every file in their folders" + pairsText(paired, false) + ". This cannot be undone."
		question.Confirm += "s"
	}
	return question
}

// changeTickedDomains hands the ticked rows to Suspend or Delete of the sites and shows the
// list again with the notice that says what was done. label names the change for one domain
// as it was before, for the Activity log, which gets one entry with its steps for each domain.
func (site *site) changeTickedDomains(w http.ResponseWriter, r *http.Request, actor accounts.Account, change func(ctx context.Context, owner accounts.Account, names []string, watcher steps.Watcher) error, label func(sites.Domain) string, notice string) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, domainSetupPage.Path, http.StatusSeeOther)
		return
	}
	before, err := site.sites.Named(r.Context(), actor, ticked)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	labels := map[string]string{}
	for _, domain := range before {
		labels[domain.Name] = label(domain)
	}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return labels[domain] + " domain " + domain })
	err = change(r.Context(), actor, ticked, watcher)
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of the domains of %s failed: %v", actor.Username, err)
		message := Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		site.showDomainsWith(w, r, actor, http.StatusInternalServerError, ticked, message, TypedConfirm{})
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showDomainsWith(w, r, actor, statusRefusedForm, ticked, refusalMessage(fieldError), TypedConfirm{})
		}
		return
	}
	sendOnWithNotice(w, r, domainSetupPage.Path, notice)
}

// busyText is what a page says when another change held the server for the whole wait.
const busyText = "The server is busy with another change. Try again in a moment."

// answerBusy answers a request that waited in vain for the job that runs: nothing was written,
// and the browser may send the same request again after the wait.
func answerBusy(w http.ResponseWriter) {
	w.Header().Set("Retry-After", strconv.Itoa(int(sites.LockWait/time.Second)))
	showProblem(w, http.StatusServiceUnavailable, Problem{Title: "The server is busy", Text: busyText})
}

// chosenDomain returns the domain the User level home page works on, among the account's own:
// the one its address names, or without one the account's first domain by name. The name is
// empty for an account without domains. isOwn is false when the address names a domain that is
// not the account's, or names more than one.
func chosenDomain(r *http.Request, own []sites.Domain) (name string, isOwn bool) {
	return chosenDomainIn(r.URL.Query(), own)
}

// chosenDomainIn is chosenDomain for the domain as an address or a form names it.
func chosenDomainIn(values url.Values, own []sites.Domain) (name string, isOwn bool) {
	if len(values[paramDomain]) > 1 {
		return "", false
	}
	asked := values.Get(paramDomain)
	if asked == "" {
		if len(own) == 0 {
			return "", true
		}
		return own[0].Name, true
	}
	return asked, slices.ContainsFunc(own, func(domain sites.Domain) bool { return domain.Name == asked })
}

// domainNamed returns the domain of that name among an account's own; none when it has none.
func domainNamed(own []sites.Domain, name string) sites.Domain {
	position := slices.IndexFunc(own, func(domain sites.Domain) bool { return domain.Name == name })
	if position < 0 {
		return sites.Domain{}
	}
	return own[position]
}

// firstDomainText names the domains of an account on its page: "example.com and 1 more".
func firstDomainText(domains []sites.Domain) string {
	if len(domains) == 0 {
		return "None"
	}
	names := []string{domains[0].Name}
	if more := len(domains) - 1; more > 0 {
		names = append(names, strconv.Itoa(more)+" more")
	}
	return strings.Join(names, " and ")
}

// domainFigureColumn shows a domain's figure, sorted by it.
func domainFigureColumn(key, title string, figureOf func(sites.Domain) usage.Figure) listColumn[sites.Domain] {
	return listColumn[sites.Domain]{
		Key: key, Title: title,
		Cell:    func(domain sites.Domain) Cell { return Cell{Text: figureOf(domain).Text()} },
		Compare: func(a, b sites.Domain) int { return cmp.Compare(figureOf(a).Bytes, figureOf(b).Bytes) },
	}
}

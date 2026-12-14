package web

import (
	"errors"
	"log"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/sites"
)

// This file holds Name servers of Reseller level (071): the addresses of IP assignment with the
// name each carries, and the buttons that make ns1 and ns2 of a domain on the two ticked ones or
// delete the pairs of the ticked ones.

const (
	nameServersPath       = "/reseller/name-servers"
	createNameServersPath = nameServersPath + "/create"
	deleteNameServersPath = nameServersPath + "/delete"
	// fieldNameServersDomain is the choice of the domain the pair is made for.
	fieldNameServersDomain = "domain"
)

var nameServersPage = Link{Name: "Name servers", Path: nameServersPath}

func (site *site) addNameServerRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return site.at(accounts.LevelReseller, handler)
	}
	mux.Handle("GET "+nameServersPath, at(site.showNameServers))
	mux.Handle("POST "+createNameServersPath, at(site.createNameServers))
	mux.Handle("POST "+deleteNameServersPath, at(site.deleteNameServers))
}

// NameServers is the data of the page "name-servers": the list, and under it the two buttons
// with the choice of the domain between them, as drawn.
type NameServers struct {
	Table  Table
	Create ToolbarButton
	Domain Field
	Delete ToolbarButton
	Paging Paging
}

// nameServersState is what the page shows beside the list as it is stored. After a request that
// was refused or failed it holds what was ticked and chosen, and why nothing was done.
type nameServersState struct {
	status  int
	ticked  []string
	domain  string
	message Alert
}

func (site *site) showNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showNameServersWith(w, r, actor, nameServersState{status: http.StatusOK})
}

func (site *site) showNameServersWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, state nameServersState) {
	addresses, err := site.ips.Of(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	domains, err := site.dns.PairDomains(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := ipAssignmentList()
	list.Path = nameServersPath
	shown := list.show(list.query(r), addresses)
	choice := Field{Kind: Select, Name: fieldNameServersDomain, Label: "Domain", Value: state.domain}
	for _, domain := range domains {
		choice.Options = append(choice.Options, Option{Value: domain.Name, Label: domain.Name})
	}
	showInFrame(w, r, state.status, actor, accounts.LevelReseller, "name-servers", Page{
		Title:       nameServersPage.Name,
		Description: "Gives a customer's domain its own ns1 and ns2 on two of your addresses. An address with a name server stays free for sites.",
		Breadcrumb:  []Link{ResellerLevel},
		Message:     state.message,
		Content: NameServers{
			Table:  Table{Label: nameServersPage.Name, Form: tickedRowsForm, Columns: shown.Columns, Rows: addressRows(list, shown.Items, state.ticked)},
			Create: ToolbarButton{Label: "Create nameservers for", PostsTo: createNameServersPath},
			Domain: choice,
			Delete: ToolbarButton{Label: "Delete nameservers", PostsTo: deleteNameServersPath, IsDanger: true},
			Paging: shown.Paging,
		},
	})
}

// createNameServers makes the pair as a job of its own, which writes its Activity entry with
// its steps.
func (site *site) createNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	state := nameServersState{ticked: r.PostForm[TickedField], domain: r.PostFormValue(fieldNameServersDomain)}
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Create name servers of " + domain })
	err := site.dns.CreatePair(r.Context(), actor, state.ticked, state.domain, watcher)
	var failed *sites.FailedError
	if errors.As(err, &failed) {
		log.Printf("the name servers of %s were not made for %s: %v", state.domain, actor.Username, err)
		state.status, state.message = http.StatusInternalServerError, Alert{Kind: Failure, Title: "The server did not do this", Text: failed.Reason}
		site.showNameServersWith(w, r, actor, state)
		return
	}
	if err != nil {
		site.showRefusedNameServers(w, r, actor, err, state)
		return
	}
	sendOnWithNotice(w, r, nameServersPath, noticeNameServersCreated)
}

// deleteNameServers deletes the pairs, which touches no file, and notes each in Activity.
func (site *site) deleteNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	state := nameServersState{ticked: r.PostForm[TickedField], domain: r.PostFormValue(fieldNameServersDomain)}
	domains, err := site.dns.DeletePairs(r.Context(), actor, state.ticked)
	if err != nil {
		site.showRefusedNameServers(w, r, actor, err, state)
		return
	}
	if len(domains) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, nameServersPath, http.StatusSeeOther)
		return
	}
	for _, domain := range domains {
		noteActivity(r, "Delete the name servers of "+domain, actor.Username)
	}
	sendOnWithNotice(w, r, nameServersPath, noticeNameServersDeleted)
}

// showRefusedNameServers shows the list again after a refusal, with the rows still ticked and
// the reason; anything else is answered as a failure.
func (site *site) showRefusedNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account, err error, state nameServersState) {
	fieldError := errorForForm(w, err)
	if fieldError == nil {
		return
	}
	state.status, state.message = statusRefusedForm, refusalMessage(fieldError)
	site.showNameServersWith(w, r, actor, state)
}

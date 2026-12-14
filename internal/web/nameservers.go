package web

import (
	"errors"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/ips"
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
	// The pages call the API, which writes the Activity log.
	at := func(handler levelHandler) http.Handler {
		return site.through(accounts.LevelReseller, handler)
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
	addresses, err := site.addressesAt(r, ipAssignmentAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	var nameServers api.NameServers
	if err := site.callAPI(r, http.MethodGet, nameServersAPIPath, nil, &nameServers); err != nil {
		answerServiceError(w, err)
		return
	}
	list := ipAssignmentList()
	list.Path = nameServersPath
	shown := list.show(list.query(r), addresses)
	choice := Field{Kind: Select, Name: fieldNameServersDomain, Label: "Domain", Value: state.domain}
	for _, domain := range nameServers.Domains {
		choice.Options = append(choice.Options, Option{Value: domain, Label: domain})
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

// nameServersAPIPath is where the API has the name server pairs of Reseller level.
const nameServersAPIPath = "/api/v1/reseller/name-servers"

func (site *site) createNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	state := nameServersState{ticked: r.PostForm[TickedField], domain: r.PostFormValue(fieldNameServersDomain)}
	body := api.NewNameServerPair{Domain: state.domain, Addresses: state.ticked}
	err := site.callAPI(r, http.MethodPost, nameServersAPIPath, body, nil)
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

// deleteNameServers deletes the pair of each domain a ticked address carries a name server of,
// one request each. A tick that names no address of the list, or one that carries no name server,
// refuses the request before anything is sent.
func (site *site) deleteNameServers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	state := nameServersState{ticked: r.PostForm[TickedField], domain: r.PostFormValue(fieldNameServersDomain)}
	listed, err := site.addressesAt(r, ipAssignmentAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	var domains []string
	for _, ticked := range state.ticked {
		position := slices.IndexFunc(listed, func(address ips.Address) bool { return address.Address == ticked })
		if position < 0 {
			refuse(w)
			return
		}
		// The name is ns1. or ns2. before the domain.
		_, domain, hasPair := strings.Cut(listed[position].NameServer, ".")
		if !hasPair {
			site.showRefusedNameServers(w, r, actor, &accounts.FieldError{Message: ticked + " carries no name server."}, state)
			return
		}
		domains = append(domains, domain)
	}
	if len(domains) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, nameServersPath, http.StatusSeeOther)
		return
	}
	for _, domain := range slices.Compact(slices.Sorted(slices.Values(domains))) {
		if err := site.callAPI(r, http.MethodDelete, nameServersAPIPath+"/"+url.PathEscape(domain), nil, nil); err != nil {
			site.showRefusedNameServers(w, r, actor, err, state)
			return
		}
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

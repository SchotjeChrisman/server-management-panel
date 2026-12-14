package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/ips"
)

// This file holds IP assignment of Reseller level: the addresses an account with that level
// was given, with the buttons that share the ticked ones among its users or free them again.

const (
	ipAssignmentPath = "/reseller/ips"
	shareIPsPath     = ipAssignmentPath + "/share"
	freeIPsPath      = ipAssignmentPath + "/free"
)

var ipAssignmentPage = Link{Name: "IP assignment", Path: ipAssignmentPath}

func (site *site) addIPAssignmentRoutes(mux *http.ServeMux) {
	// The pages call the API, which writes the Activity log.
	at := func(handler levelHandler) http.Handler {
		return site.through(accounts.LevelReseller, handler)
	}
	mux.Handle("GET "+ipAssignmentPath, at(site.showIPAssignment))
	mux.Handle("POST "+shareIPsPath, at(site.shareIPs))
	mux.Handle("POST "+freeIPsPath, at(site.freeIPs))
}

func (site *site) showIPAssignment(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showIPAssignmentWith(w, r, actor, http.StatusOK, nil, Alert{})
}

// showIPAssignmentWith shows the list. After a refused request, ticked holds the rows that were
// ticked and message says why nothing was done.
func (site *site) showIPAssignmentWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	addresses, err := site.addressesAt(r, ipAssignmentAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := ipAssignmentList()
	shown := list.show(list.query(r), addresses)
	toolbar := Toolbar{
		Form: tickedRowsForm,
		Buttons: []ToolbarButton{
			{Label: "Share selected", PostsTo: shareIPsPath},
			{Label: "Free selected", PostsTo: freeIPsPath},
		},
		Paging: shown.Paging,
	}
	table := Table{Label: ipAssignmentPage.Name, Form: tickedRowsForm, Columns: shown.Columns, Rows: addressRows(list, shown.Items, ticked)}
	showInFrame(w, r, status, actor, accounts.LevelReseller, "ticked-list", Page{
		Title:       ipAssignmentPage.Name,
		Description: "The server's address is not yours to change. An address a user owns cannot be shared, and only addresses without sites can be freed.",
		Breadcrumb:  []Link{ResellerLevel},
		Message:     message,
		Content:     TickedList{Toolbar: toolbar, Table: table},
	})
}

// ipAssignmentList describes the list to the list view. As drawn, an address a user owns shows
// that user where the others show how many accounts use them, and one nobody uses shows none.
func ipAssignmentList() list[ips.Address] {
	users := func(address ips.Address) Cell {
		switch {
		case len(address.Accounts) == 0:
			return Cell{Text: noneText}
		case address.Status == ips.Owned:
			return Cell{Text: address.Accounts[0]}
		}
		return countOfUsers(address)
	}
	return list[ips.Address]{
		Path:     ipAssignmentPath,
		SearchIn: func(address ips.Address) string { return address.Address },
		Columns: []listColumn[ips.Address]{
			ipAddressColumn,
			ipStatusColumn,
			{Key: "users", Title: "Users", Cell: users, Compare: compareUsers},
			ipNameServerColumn,
		},
	}
}

func (site *site) shareIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.turnTickedIPs(w, r, actor, noticeIPsShared, ips.Shared)
}

func (site *site) freeIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.turnTickedIPs(w, r, actor, noticeIPsFreed, ips.Free)
}

// turnTickedIPs gives each ticked row of IP assignment the status.
func (site *site) turnTickedIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account, notice string, status ips.Status) {
	listed, err := site.addressesAt(r, ipAssignmentAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	changeEachTicked(w, r, listed, ipAssignmentPath, notice, func(address string) error {
		return site.callAPI(r, http.MethodPatch, addressPath(ipAssignmentAPIPath, address), api.IPStatus{Status: string(status)}, nil)
	}, func(status int, message Alert) {
		site.showIPAssignmentWith(w, r, actor, status, r.PostForm[TickedField], message)
	})
}

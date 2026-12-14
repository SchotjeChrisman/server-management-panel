package web

import (
	"context"
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/ips"
)

// This file holds the IP manager of Admin level: the server's addresses, with the form that
// adds one and the buttons that give the ticked ones to a reseller, take them back or delete them.

const (
	ipManagerPath   = "/admin/ips"
	addIPPath       = ipManagerPath + "/add"
	assignIPsPath   = ipManagerPath + "/assign"
	unassignIPsPath = ipManagerPath + "/unassign"
	deleteIPsPath   = ipManagerPath + "/delete"
)

var ipManagerPage = Link{Name: "IP manager", Path: ipManagerPath}

func (site *site) addIPManagerRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return site.at(accounts.LevelAdmin, handler)
	}
	mux.Handle("GET "+ipManagerPath, at(site.showIPManager))
	mux.Handle("POST "+addIPPath, at(site.addIP))
	mux.Handle("POST "+assignIPsPath, at(site.assignIPs))
	mux.Handle("POST "+unassignIPsPath, at(site.unassignIPs))
	mux.Handle("POST "+deleteIPsPath, at(site.deleteIPs))
}

// IPManager is the data of the page "ip-manager": the form that adds an address, and the list.
type IPManager struct {
	Add  Form
	List TickedList
}

// ipManagerState is what the IP manager shows beside the list as it is stored. After a refused
// request it holds what was typed, chosen and ticked, and why nothing was done.
type ipManagerState struct {
	status       int
	typedAddress string
	typedNetmask string
	addError     *accounts.FieldError
	ticked       []string
	reseller     string
	message      Alert
}

func (site *site) showIPManager(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showIPManagerWith(w, r, actor, ipManagerState{status: http.StatusOK})
}

func (site *site) showIPManagerWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, state ipManagerState) {
	addresses, err := site.ips.All(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	receivers, err := site.addressReceivers(r.Context(), actor)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := ipManagerList()
	shown := list.show(list.query(r), addresses)
	table := Table{Label: ipManagerPage.Name, Columns: shown.Columns, Rows: addressRows(list, shown.Items, state.ticked)}
	toolbar := Toolbar{
		Select: Field{Kind: Select, Name: ips.FieldReseller, Label: "Reseller", Value: state.reseller, Options: receivers},
		Buttons: []ToolbarButton{
			{Label: "Assign to", PostsTo: assignIPsPath},
			{Label: "Remove from reseller", PostsTo: unassignIPsPath},
		},
		Paging: shown.Paging,
	}
	question := ConfirmDialog{
		Title:   "Delete the ticked addresses?",
		Text:    "They leave the list, and no site can be given them. Nothing on the server's network changes.",
		Confirm: "Delete",
		PostsTo: deleteIPsPath,
	}
	add := Form{
		Action: addIPPath,
		Submit: "Add IP",
		Fields: []Field{
			{Kind: Text, Name: ips.FieldAddress, Label: "IP address", Value: state.typedAddress},
			{Kind: Text, Name: ips.FieldNetmask, Label: "Netmask", Value: state.typedNetmask},
		},
	}
	if state.addError != nil {
		add = add.withError(state.addError)
	}
	showInFrame(w, r, state.status, actor, accounts.LevelAdmin, "ip-manager", Page{
		Title:       ipManagerPage.Name,
		Description: "Only free addresses can be removed, and an address owned by one reseller cannot be given to another.",
		Breadcrumb:  []Link{AdminLevel},
		Message:     state.message,
		Content:     IPManager{Add: add, List: newTickedList(table, toolbar, question)},
	})
}

// ipManagerList describes the list to the list view. It has no search box; the search looks at
// the address all the same.
func ipManagerList() list[ips.Address] {
	reseller := func(address ips.Address) Cell {
		if address.Reseller == "" {
			return Cell{Text: noneText}
		}
		return Cell{Text: address.Reseller}
	}
	return list[ips.Address]{
		Path:     ipManagerPath,
		SearchIn: func(address ips.Address) string { return address.Address },
		Columns: []listColumn[ips.Address]{
			ipAddressColumn,
			ipStatusColumn,
			{Key: "reseller", Title: "Reseller", Cell: reseller},
			{Key: "users", Title: "Users", Cell: countOfUsers, Compare: compareUsers},
			ipNameServerColumn,
		},
	}
}

// addressReceivers lists the accounts "Assign to" can give an address: the resellers, then the
// admins, each as a choice.
func (site *site) addressReceivers(ctx context.Context, actor accounts.Account) ([]Option, error) {
	var receivers []Option
	for _, role := range []accounts.Role{accounts.RoleReseller, accounts.RoleAdmin} {
		withRole, err := site.accounts.Accounts(ctx, actor, accounts.LevelAdmin, role)
		if err != nil {
			return nil, err
		}
		for _, account := range withRole {
			if !account.NotFinished {
				receivers = append(receivers, Option{Value: account.Username, Label: account.Username})
			}
		}
	}
	return receivers, nil
}

func (site *site) addIP(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	address, netmask := r.PostFormValue(ips.FieldAddress), r.PostFormValue(ips.FieldNetmask)
	watcher := site.watchJobs(r, activity.ForServer, func(added string) string { return "Add the IP address " + added })
	if err := site.ips.Add(r.Context(), actor, address, netmask, watcher); err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showIPManagerWith(w, r, actor, ipManagerState{
				status: statusRefusedForm, typedAddress: address, typedNetmask: netmask, addError: fieldError,
			})
		}
		return
	}
	sendOnWithNotice(w, r, ipManagerPath, noticeIPAdded)
}

func (site *site) assignIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	reseller := r.PostFormValue(ips.FieldReseller)
	done := tickedAddressesDone{
		listPath: ipManagerPath, notice: noticeIPsAssigned, doneFor: reseller,
		what: func(address string) string { return "Assign the IP address " + address + " to " + reseller },
	}
	site.changeTickedIPs(w, r, actor, reseller, done, func(ticked []string) error {
		return site.ips.Assign(r.Context(), actor, reseller, ticked)
	})
}

func (site *site) unassignIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	done := tickedAddressesDone{
		listPath: ipManagerPath, notice: noticeIPsUnassigned, doneFor: activity.ForServer,
		what: func(address string) string { return "Take the IP address " + address + " back from its reseller" },
	}
	site.changeTickedIPs(w, r, actor, r.PostFormValue(ips.FieldReseller), done, func(ticked []string) error {
		return site.ips.Unassign(r.Context(), actor, ticked)
	})
}

// deleteIPs has the ticked addresses deleted as one job, which changes the server and so writes
// its own entry with its steps.
func (site *site) deleteIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	done := tickedAddressesDone{listPath: ipManagerPath, notice: noticeIPsDeleted}
	watcher := site.watchJobs(r, activity.ForServer, whatDeletesAddresses)
	site.changeTickedIPs(w, r, actor, r.PostFormValue(ips.FieldReseller), done, func(ticked []string) error {
		return site.ips.Delete(r.Context(), actor, ticked, watcher)
	})
}

// whatDeletesAddresses names the Activity entry of the job that deletes addresses, which come
// as the address service lists them: "203.0.113.11, 203.0.113.12".
func whatDeletesAddresses(addresses string) string {
	if strings.Contains(addresses, ",") {
		return "Delete the IP addresses " + addresses
	}
	return "Delete the IP address " + addresses
}

// changeTickedIPs carries out one button of the IP manager on the ticked rows. A refusal shows
// the list again with the rows ticked and the reseller chosen as they were.
func (site *site) changeTickedIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account, reseller string, done tickedAddressesDone, change func(ticked []string) error) {
	ticked := r.PostForm[TickedField]
	answerTickedAddresses(w, r, change(ticked), ticked, done, func(status int, message Alert) {
		site.showIPManagerWith(w, r, actor, ipManagerState{status: status, ticked: ticked, reseller: reseller, message: message})
	})
}

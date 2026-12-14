package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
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
	// The pages call the API, which writes the Activity log.
	at := func(handler levelHandler) http.Handler {
		return site.through(accounts.LevelAdmin, handler)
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
	addresses, err := site.addressesAt(r, ipManagerAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	receivers, err := site.addressReceivers(r)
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
// addressReceivers are the choices of "Assign to": the finished resellers, then the finished admins.
func (site *site) addressReceivers(r *http.Request) ([]Option, error) {
	var receivers []Option
	for _, role := range []accounts.Role{accounts.RoleReseller, accounts.RoleAdmin} {
		var withRole api.ManagedAccountList
		if err := site.callAPI(r, http.MethodGet, "/api/v1/admin/"+string(role)+"s", nil, &withRole); err != nil {
			return nil, err
		}
		for _, account := range withRole.Accounts {
			if !account.NotFinished {
				receivers = append(receivers, Option{Value: account.Username, Label: account.Username})
			}
		}
	}
	return receivers, nil
}

func (site *site) addIP(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	address, netmask := r.PostFormValue(ips.FieldAddress), r.PostFormValue(ips.FieldNetmask)
	err := site.callAPI(r, http.MethodPost, ipManagerAPIPath, api.NewIPAddress{Address: address, Netmask: netmask}, nil)
	if err != nil {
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
	site.changeTickedIPs(w, r, actor, noticeIPsAssigned, func(address string) error {
		return site.callAPI(r, http.MethodPut, addressPath(ipManagerAPIPath, address)+"/reseller", api.IPAssignment{Reseller: reseller}, nil)
	})
}

func (site *site) unassignIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.changeTickedIPs(w, r, actor, noticeIPsUnassigned, func(address string) error {
		return site.callAPI(r, http.MethodDelete, addressPath(ipManagerAPIPath, address)+"/reseller", nil, nil)
	})
}

func (site *site) deleteIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.changeTickedIPs(w, r, actor, noticeIPsDeleted, func(address string) error {
		return site.callAPI(r, http.MethodDelete, addressPath(ipManagerAPIPath, address), nil, nil)
	})
}

// changeTickedIPs sends change for each ticked row of the IP manager.
func (site *site) changeTickedIPs(w http.ResponseWriter, r *http.Request, actor accounts.Account, notice string, change func(address string) error) {
	listed, err := site.addressesAt(r, ipManagerAPIPath)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	changeEachTicked(w, r, listed, ipManagerPath, notice, change, func(status int, message Alert) {
		site.showIPManagerWith(w, r, actor, ipManagerState{
			status: status, ticked: r.PostForm[TickedField], reseller: r.PostFormValue(ips.FieldReseller), message: message,
		})
	})
}

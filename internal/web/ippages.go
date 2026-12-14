package web

import (
	"cmp"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"serverpanel/internal/api"
	"serverpanel/internal/ips"
)

// This file holds what the IP manager of Admin level and IP assignment of Reseller level share:
// how an address is shown, and how a button that acts on the ticked rows is answered.

// statusOfAddress is the label of an address.
func statusOfAddress(status ips.Status) Status {
	switch status {
	case ips.Server:
		return Server
	case ips.Shared:
		return Shared
	case ips.Owned:
		return Owned
	}
	return Free
}

// noneText stands in a cell that has nothing to show, as drawn.
const noneText = "-"

var (
	ipAddressColumn = listColumn[ips.Address]{
		Key: "address", Title: "IP address",
		Cell:    func(address ips.Address) Cell { return Cell{Text: address.Address} },
		Compare: ips.Address.Compare,
	}
	ipStatusColumn = listColumn[ips.Address]{
		Key: "status", Title: "Status",
		Cell: func(address ips.Address) Cell { return Cell{Status: statusOfAddress(address.Status)} },
	}
	ipNameServerColumn = listColumn[ips.Address]{
		Key: "name-server", Title: "Name server",
		Cell: func(address ips.Address) Cell {
			if address.NameServer == "" {
				return Cell{Text: noneText}
			}
			return Cell{Text: address.NameServer}
		},
	}
)

// compareUsers orders addresses by how many accounts use them.
func compareUsers(a, b ips.Address) int {
	return cmp.Compare(len(a.Accounts), len(b.Accounts))
}

func countOfUsers(address ips.Address) Cell {
	return Cell{Text: strconv.Itoa(len(address.Accounts))}
}

// addressRows makes the rows of an address list, with the tick of each row that was ticked in
// a request that was refused.
func addressRows(list list[ips.Address], shown []ips.Address, ticked []string) []Row {
	var rows []Row
	for _, address := range shown {
		rows = append(rows, Row{Key: address.Address, Ticked: slices.Contains(ticked, address.Address), Cells: list.cells(address)})
	}
	return rows
}

// The API's own address lists.
const (
	ipManagerAPIPath    = "/api/v1/admin/ips"
	ipAssignmentAPIPath = "/api/v1/reseller/ips"
)

// addressesAt returns the addresses of a list of the API.
func (site *site) addressesAt(r *http.Request, path string) ([]ips.Address, error) {
	var list api.IPAddressList
	if err := site.callAPI(r, http.MethodGet, path, nil, &list); err != nil {
		return nil, err
	}
	var addresses []ips.Address
	for _, address := range list.Addresses {
		addresses = append(addresses, address.Stored())
	}
	return addresses, nil
}

// addressPath is where the API has one address of a list.
func addressPath(listPath, address string) string {
	return listPath + "/" + url.PathEscape(address)
}

// changeEachTicked answers a button that acts on the ticked rows of an address list, with one
// request of the API per address, in address order. A tick that names no address of the list refuses the whole
// request before anything is sent. A refusal stops the rest and shows the list again through
// showAgain, with the rows still ticked and the reason.
func changeEachTicked(w http.ResponseWriter, r *http.Request, listed []ips.Address, listPath, notice string, change func(address string) error, showAgain func(status int, message Alert)) {
	var ticked []ips.Address
	for _, address := range slices.Compact(slices.Sorted(slices.Values(r.PostForm[TickedField]))) {
		position := slices.IndexFunc(listed, func(one ips.Address) bool { return one.Address == address })
		if position < 0 {
			refuse(w)
			return
		}
		ticked = append(ticked, listed[position])
	}
	// By number, so that 203.0.113.9 goes before 203.0.113.10.
	slices.SortFunc(ticked, ips.Address.Compare)
	for _, address := range ticked {
		if err := change(address.Address); err != nil {
			if fieldError := errorForForm(w, err); fieldError != nil {
				showAgain(statusRefusedForm, refusalMessage(fieldError))
			}
			return
		}
	}
	if len(ticked) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, listPath, http.StatusSeeOther)
		return
	}
	sendOnWithNotice(w, r, listPath, notice)
}

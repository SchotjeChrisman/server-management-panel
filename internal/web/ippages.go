package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"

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

// tickedAddressesDone is what one button of an address list did to the ticked rows, for the
// Activity log and for the page the browser goes on to.
type tickedAddressesDone struct {
	listPath string
	notice   string
	// what says what was done to one address; the address passed the list's own check. Without
	// it nothing is noted: the button's job wrote its own entry.
	what    func(address string) string
	doneFor string
}

// answerTickedAddresses answers a request that acted on the ticked rows of an address list. err
// is what the address service answered. A refusal shows the list again through showAgain, with
// the rows still ticked and the reason.
func answerTickedAddresses(w http.ResponseWriter, r *http.Request, err error, ticked []string, done tickedAddressesDone, showAgain func(status int, message Alert)) {
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			showAgain(statusRefusedForm, refusalMessage(fieldError))
		}
		return
	}
	if len(ticked) == 0 {
		// Nothing was ticked, so nothing happened that a notice could tell of.
		http.Redirect(w, r, done.listPath, http.StatusSeeOther)
		return
	}
	if done.what != nil {
		for _, address := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
			noteActivity(r, done.what(address), done.doneFor)
		}
	}
	sendOnWithNotice(w, r, done.listPath, done.notice)
}

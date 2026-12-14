package web

import (
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/firewall"
	"serverpanel/internal/settings"
)

// This file holds Sign-in attempts of Admin level (056): today's failed sign-ins against a usual
// day, the blocks made after them and the panel's sign-ins of today; each service's figures; the
// addresses with the most failures today with "Block" and "Unblock" for the ticked ones, which
// are the Firewall's own two actions.

var signInAttemptsPage = Link{Name: "Sign-in attempts", Path: "/admin/monitoring/sign-ins"}

const (
	blockSignInAddressesPath   = "/admin/monitoring/sign-ins/block"
	unblockSignInAddressesPath = "/admin/monitoring/sign-ins/unblock"
)

// serviceNames are what 056 calls each service, in its table of services and in its rows.
var serviceNames = map[firewall.Kind]struct{ long, short string }{
	firewall.KindPanel:     {"Panel", "Panel"},
	firewall.KindSSH:       {"SSH", "SSH"},
	firewall.KindFTP:       {"FTP", "FTP"},
	firewall.KindMailboxes: {"Mailboxes (IMAP and POP3)", "Mailboxes"},
	firewall.KindSMTP:      {"Sending mail (SMTP)", "Sending mail"},
}

// SignInAttemptsPage is the data of the page "sign-in-attempts".
type SignInAttemptsPage struct {
	Cards     []FigureCard
	Services  Table
	Toolbar   Toolbar
	Addresses Table
	Under     string
}

// addSignInAttemptsRoutes registers Sign-in attempts.
//
//	GET  /admin/monitoring/sign-ins           056
//	POST /admin/monitoring/sign-ins/block     block the ticked addresses for an hour
//	POST /admin/monitoring/sign-ins/unblock   unblock the ticked addresses
func (site *site) addSignInAttemptsRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+signInAttemptsPage.Path, site.at(accounts.LevelAdmin, func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showSignInAttempts(w, r, actor, http.StatusOK, nil, Alert{})
	}))
	mux.Handle("POST "+blockSignInAddressesPath, site.at(accounts.LevelAdmin, site.blockSignInAddresses))
	mux.Handle("POST "+unblockSignInAddressesPath, site.at(accounts.LevelAdmin, site.unblockSignInAddresses))
}

// showSignInAttempts shows the page. After a request that was refused or failed, ticked holds the
// rows that were ticked and message says what happened.
func (site *site) showSignInAttempts(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, ticked []string, message Alert) {
	attempts, err := site.firewall.SignInAttempts(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	limit := site.settings.Current().Number(settings.FailedSignInsBeforeBlock)
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "sign-in-attempts", Page{
		Title:       signInAttemptsPage.Name,
		Description: "Wrong passwords on the panel, SSH, FTP and mail, and the addresses they come from.",
		Breadcrumb:  []Link{AdminLevel, monitoringPage},
		Message:     message,
		Content: SignInAttemptsPage{
			Cards:    signInCards(attempts),
			Services: servicesTable(attempts.Services),
			Toolbar: Toolbar{Form: tickedRowsForm, Buttons: []ToolbarButton{
				{Label: "Block", PostsTo: blockSignInAddressesPath},
				{Label: "Unblock", PostsTo: unblockSignInAddressesPath},
			}},
			Addresses: addressesTable(attempts.Addresses, ticked, site.now()),
			Under: "An address is blocked for an hour after " + strconv.Itoa(limit) + " failed sign-ins on one service within 10 minutes. " +
				"Administrator settings holds that number; Firewall lists the blocks.",
		},
	})
}

// signInCards are Failed today with a usual day, Blocked now and Signed in today with the people
// and how many of them were asked the second step.
func signInCards(attempts firewall.SignInAttempts) []FigureCard {
	failed := FigureCard{Title: "Failed today", Figure: strconv.Itoa(attempts.FailedToday)}
	if attempts.HasUsualDay {
		failed.Line = "A usual day has about " + strconv.Itoa(attempts.UsualDay)
	}
	signedIn := FigureCard{Title: "Signed in today", Figure: strconv.Itoa(attempts.SignedInToday)}
	if attempts.People > 0 {
		signedIn.Line = countOf(attempts.People, "person", "people") + ", " + strconv.Itoa(attempts.PeopleWithSecondStep) + " of them with two-step sign-in"
	}
	return []FigureCard{
		failed,
		{Title: "Blocked now", Figure: countOf(attempts.BlockedNow, "address", "addresses"), Line: "For an hour each"},
		signedIn,
	}
}

func servicesTable(services []firewall.ServiceAttempts) Table {
	table := Table{Label: "By service", Columns: []Column{{Title: "Service"}, {Title: "Failed today"}, {Title: "Addresses"}, {Title: "Blocked"}}}
	for _, service := range services {
		table.Rows = append(table.Rows, Row{Cells: []Cell{
			{Text: serviceNames[service.Kind].long},
			{Text: strconv.Itoa(service.FailedToday)},
			{Text: strconv.Itoa(service.Addresses)},
			{Text: strconv.Itoa(service.Blocked)},
		}})
	}
	return table
}

// addressesTable lists the addresses with the most failures today, each ticked by the address it
// is counted under, which is the block that holds it.
func addressesTable(addresses []firewall.AddressAttempts, ticked []string, now time.Time) Table {
	table := Table{
		Label: "Addresses with the most failures", Form: tickedRowsForm,
		Columns: []Column{{Title: "Address"}, {Title: "Service"}, {Title: "Tried as"}, {Title: "Failures"}, {Title: "Last tried"}, {Title: "State"}},
	}
	for _, address := range addresses {
		shown := carerules.ShownBlockedAddress(address.Address)
		table.Rows = append(table.Rows, Row{
			Key: address.Address, Label: shown, Ticked: slices.Contains(ticked, address.Address),
			Cells: []Cell{
				{Text: shown, IsCode: true},
				{Text: serviceNames[address.Kind].short},
				{Text: triedAsText(address)},
				{Text: strconv.Itoa(address.Failures)},
				{Text: lastTriedText(address.LastTried, now)},
				{Status: addressState(address.BlockedUntil, now)},
			},
		})
	}
	return table
}

// triedAsText names the kept names, with "and names that do not exist" for the others.
func triedAsText(address firewall.AddressAttempts) string {
	switch {
	case len(address.Names) == 0:
		return "Names that do not exist"
	case address.HasUnkeptNames:
		return strings.Join(address.Names, ", ") + " and names that do not exist"
	}
	return strings.Join(address.Names, ", ")
}

// lastTriedText is "Just now" and "31 minutes ago" within the hour, and then as a run is taken.
func lastTriedText(moment, now time.Time) string {
	since := now.Sub(moment)
	switch {
	case since < time.Minute:
		return "Just now"
	case since < time.Hour:
		return countOf(int(since/time.Minute), "minute", "minutes") + " ago"
	}
	return takenText(moment, now)
}

// addressState is "Blocked until 14:00", with the date when the block ends on another day, or
// Watched.
func addressState(blockedUntil, now time.Time) Status {
	if blockedUntil.IsZero() {
		return Watched
	}
	if blockedUntil.In(time.Local).Format(time.DateOnly) == now.In(time.Local).Format(time.DateOnly) {
		return Status("Blocked until " + blockedUntil.In(time.Local).Format("15:04"))
	}
	return Status("Blocked until " + momentText(blockedUntil))
}

// blockSignInAddresses blocks each ticked address for an hour by hand, as the Firewall's Block an
// address does, the first refusal ending the request.
func (site *site) blockSignInAddresses(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, signInAttemptsPage.Path, http.StatusSeeOther)
		return
	}
	if len(ticked) > firewall.MostFailingAddresses {
		refuse(w)
		return
	}
	requester, _ := netip.ParseAddrPort(r.RemoteAddr)
	watcher := site.watchJobs(r, activity.ForServer, firewall.BlockPhrase)
	var err error
	for _, address := range ticked {
		if err = site.firewall.BlockByHand(r.Context(), actor.Username, address, carerules.AutomaticBlockSeconds, requester.Addr(), watcher); err != nil {
			break
		}
	}
	site.answerFirewallChange(w, r, err, signInAttemptsPage.Path, noticeAddressBlocked, site.showSignInAttemptsRefusal(w, r, actor, ticked))
}

func (site *site) unblockSignInAddresses(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	if len(ticked) == 0 {
		http.Redirect(w, r, signInAttemptsPage.Path, http.StatusSeeOther)
		return
	}
	err := site.firewall.Unblock(r.Context(), ticked, site.watchJobs(r, activity.ForServer, firewall.UnblockPhrase))
	site.answerFirewallChange(w, r, err, signInAttemptsPage.Path, noticeAddressUnblocked, site.showSignInAttemptsRefusal(w, r, actor, ticked))
}

// showSignInAttemptsRefusal shows 056 with a refusal or a failure as the page's message and the
// rows as they were ticked.
func (site *site) showSignInAttemptsRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account, ticked []string) func(status int, refusal *accounts.FieldError) {
	return func(status int, refusal *accounts.FieldError) {
		site.showSignInAttempts(w, r, actor, status, ticked, refusalMessage(refusal))
	}
}

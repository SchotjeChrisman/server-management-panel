package web

import (
	"errors"
	"log"
	"net/http"
	"net/netip"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/firewall"
	"serverpanel/internal/steps"
)

// This file holds Firewall (028) at Admin level: the switch, the rules with Add firewall rule
// (149), and the blocked addresses with Block an address. Both dialogs are the page sent with the
// dialog open, at an address of their own, so they work without a script.

var firewallPage = Link{Name: "Firewall", Path: "/admin/firewall"}

const (
	firewallSwitchPath  = "/admin/firewall/switch"
	addFirewallRulePath = "/admin/firewall/rules/add"
	deleteRulesPath     = "/admin/firewall/rules/delete"
	blockAddressPath    = "/admin/firewall/blocked/add"
	unblockPath         = "/admin/firewall/blocked/remove"
)

// fieldFirewallOn is the switch of 028.
const fieldFirewallOn = "on"

// firewallNotAccepted is shown when the root service refused the firewall or the unit did not
// load it; the program's words are in Activity and the server's log.
const firewallNotAccepted = "The firewall did not accept the change. Nothing was changed."

// What the rows of 028 show of a protocol.
var protocolNames = map[string]string{
	carerules.ProtocolTCP:  "TCP",
	carerules.ProtocolUDP:  "UDP",
	carerules.ProtocolBoth: "TCP and UDP",
}

// The lengths Block an address offers, in the order of carerules.HandBlockSeconds.
var blockLengthNames = []string{"An hour", "A day", "A week", "30 days"}

const anywhere = "Anywhere"

// FirewallPage is the data of the page "firewall".
type FirewallPage struct {
	// IsInstalled is false when the server lacks the firewall's program or unit: the page says so
	// and shows nothing else.
	IsInstalled bool
	IsOn        bool
	Switch      Form
	Rules       Table
	AddRulePath string
	Blocks      Table
	BlockPath   string
	// Dialog is Add firewall rule or Block an address, sent open; no Title: none.
	Dialog FormDialog
}

// FormDialog is a dialog that holds a form, such as Add firewall rule. Its Close leads where the
// form's Cancel does.
type FormDialog struct {
	Title string
	Form  Form
}

// firewallView is what 028 shows beside the rows: the outcome of a change, the switch as a
// refusal to turn it on left it, and an open dialog.
type firewallView struct {
	status  int
	message Alert
	// sshClosed is the refusal to turn the firewall on, or to delete rules while it is on, while
	// SSH would be closed; nil: none.
	sshClosed *accounts.FieldError
	// deleted are the ticked rules of a delete sshClosed refused; empty: the switch was refused.
	deleted []string
	dialog  FormDialog
}

// addFirewallRoutes registers Firewall and what changes it.
//
//	GET  /admin/firewall                  028
//	POST /admin/firewall/switch           turn it on or off
//	GET  /admin/firewall/rules/add        028 with Add firewall rule open
//	POST /admin/firewall/rules/add        add a rule
//	POST /admin/firewall/rules/delete     delete the ticked rule
//	GET  /admin/firewall/blocked/add      028 with Block an address open
//	POST /admin/firewall/blocked/add      block an address
//	POST /admin/firewall/blocked/remove   unblock the ticked address
func (site *site) addFirewallRoutes(mux *http.ServeMux) {
	at := func(handler func(w http.ResponseWriter, r *http.Request, actor accounts.Account)) http.Handler {
		return site.at(accounts.LevelAdmin, handler)
	}
	mux.Handle("GET "+firewallPage.Path, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showFirewallWith(w, r, actor, firewallView{})
	}))
	mux.Handle("POST "+firewallSwitchPath, at(site.switchFirewall))
	mux.Handle("GET "+addFirewallRulePath, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showFirewallWith(w, r, actor, firewallView{dialog: addRuleDialog(firewall.TypedRule{Protocol: carerules.ProtocolTCP})})
	}))
	mux.Handle("POST "+addFirewallRulePath, at(site.addFirewallRule))
	mux.Handle("POST "+deleteRulesPath, at(site.deleteFirewallRules))
	mux.Handle("GET "+blockAddressPath, at(func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		site.showFirewallWith(w, r, actor, firewallView{dialog: blockDialog("", "")})
	}))
	mux.Handle("POST "+blockAddressPath, at(site.blockAddress))
	mux.Handle("POST "+unblockPath, at(site.unblockAddresses))
}

func (site *site) showFirewallWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, view firewallView) {
	overview, err := site.firewall.Overview(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	if view.status == 0 {
		view.status = http.StatusOK
	}
	showInFrame(w, r, view.status, actor, accounts.LevelAdmin, "firewall", Page{
		Title:      firewallPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Message:    view.message,
		Content: FirewallPage{
			IsInstalled: overview.IsInstalled,
			IsOn:        overview.IsOn,
			Switch:      switchForm(overview.IsOn, view.sshClosed, view.deleted),
			Rules:       rulesTable(overview),
			AddRulePath: addFirewallRulePath,
			Blocks:      site.blocksTable(overview.Blocks),
			BlockPath:   blockAddressPath,
			Dialog:      view.dialog,
		},
	})
}

// switchForm is the switch of 028. After a refusal to turn it on while SSH would be closed it
// stands on, with the tick that turns it on all the same. After such a refusal of a delete, the
// tick takes the switch's place and posts the same delete again.
func switchForm(isOn bool, sshClosed *accounts.FieldError, deleted []string) Form {
	if sshClosed != nil && len(deleted) > 0 {
		form := Form{
			Action: deleteRulesPath, Submit: "Delete", CancelPath: firewallPage.Path,
			Fields: []Field{{
				Kind: Checkbox, Name: firewall.FieldSSHClosed, Label: "Delete although SSH is closed to some or all addresses", Error: sshClosed.Message,
			}},
		}
		for _, number := range deleted {
			form.Hidden = append(form.Hidden, HiddenField{Name: TickedField, Value: number})
		}
		return form
	}
	isShownOn := isOn || sshClosed != nil
	label := "Firewall is off"
	if isShownOn {
		label = "Firewall is on"
	}
	form := Form{
		Action: firewallSwitchPath, Submit: "Save",
		Fields: []Field{{Kind: Switch, Name: fieldFirewallOn, Label: label, Checked: isShownOn, Help: "Everything not allowed below is refused."}},
	}
	if sshClosed != nil {
		form.Fields = append(form.Fields, Field{
			Kind: Checkbox, Name: firewall.FieldSSHClosed, Label: "Turn on although SSH is closed to some or all addresses", Error: sshClosed.Message,
		})
	}
	return form
}

// rulesTable lists the stored rules by their lowest port, then the panel's own port and the
// default rule, neither of which can be deleted.
func rulesTable(overview firewall.Overview) Table {
	table := Table{Label: "Rules", Columns: []Column{{Title: "Port"}, {Title: "Protocol"}, {Title: "From"}, {Title: "Action"}, {Title: "Note"}}}
	for _, rule := range overview.Rules {
		number := strconv.FormatInt(rule.Number, 10)
		from := anywhere
		if rule.Source != "" {
			from = carerules.ShownSource(rule.Source)
		}
		table.Rows = append(table.Rows, Row{
			Key:   number,
			Cells: []Cell{{Text: rule.Ports}, {Text: protocolNames[rule.Protocol]}, {Text: from}, {Status: "Allow"}, {Text: rule.Note}},
			Menu: RowMenu{ID: "row-menu-rule-" + number, Label: "Actions for the rule for " + rule.Ports, Items: []MenuItem{
				{Label: "Delete", PostsTo: deleteRulesPath, Field: TickedField, Value: number, IsDanger: true},
			}},
		})
	}
	table.Rows = append(table.Rows,
		Row{Cells: []Cell{{Text: strconv.Itoa(overview.PanelPort)}, {Text: protocolNames[carerules.ProtocolTCP]}, {Text: anywhere}, {Status: "Allow"}, {Text: "This panel"}}},
		Row{Cells: []Cell{{Text: "All other"}, {Text: "Any"}, {Text: anywhere}, {Status: "Deny"}, {Text: "Default rule"}}},
	)
	return table
}

func (site *site) blocksTable(blocks []firewall.ShownBlock) Table {
	table := Table{Label: "Blocked addresses", Columns: []Column{{Title: "Address"}, {Title: "Reason"}, {Title: "Blocked until"}}}
	now := site.now()
	for _, block := range blocks {
		shown := carerules.ShownBlockedAddress(block.Address)
		table.Rows = append(table.Rows, Row{
			Key:   block.Address,
			Cells: []Cell{{Text: shown}, {Text: blockReason(block)}, {Text: takenText(block.Until, now)}},
			Menu: RowMenu{ID: "row-menu-block-" + block.Address, Label: "Actions for " + shown, Items: []MenuItem{
				{Label: "Unblock", PostsTo: unblockPath, Field: TickedField, Value: block.Address},
			}},
		})
	}
	return table
}

// failureNames are what a block's reason calls a failed sign-in of each service.
var failureNames = map[firewall.Kind]struct{ one, many string }{
	firewall.KindPanel:     {"failed panel sign-in", "failed panel sign-ins"},
	firewall.KindFTP:       {"failed FTP sign-in", "failed FTP sign-ins"},
	firewall.KindSSH:       {"failed SSH sign-in", "failed SSH sign-ins"},
	firewall.KindMailboxes: {"failed mailbox sign-in", "failed mailbox sign-ins"},
	firewall.KindSMTP:      {"failed sign-in to send mail", "failed sign-ins to send mail"},
}

// blockReason is why an address is blocked: "Blocked by chris" or "12 failed panel sign-ins today".
func blockReason(block firewall.ShownBlock) string {
	if block.Kind == firewall.KindHand {
		return "Blocked by " + block.By
	}
	names := failureNames[block.Kind]
	return countOf(block.FailuresToday, names.one, names.many) + " today"
}

func addRuleDialog(typed firewall.TypedRule) FormDialog {
	var protocols []Option
	for _, protocol := range []string{carerules.ProtocolTCP, carerules.ProtocolUDP, carerules.ProtocolBoth} {
		protocols = append(protocols, Option{Value: protocol, Label: protocolNames[protocol]})
	}
	return FormDialog{Title: "Add firewall rule", Form: Form{
		Action: addFirewallRulePath, Columns: 2, Submit: "Add rule", CancelPath: firewallPage.Path,
		Fields: []Field{
			{Kind: Text, Name: firewall.FieldPorts, Label: "Port or range", Value: typed.Ports, Placeholder: "8080", Required: true, Autocomplete: "off", Autofocus: true},
			{Kind: Select, Name: firewall.FieldProtocol, Label: "Protocol", Value: typed.Protocol, Options: protocols},
			{
				Kind: Text, Name: firewall.FieldSource, Label: "Allow from", Value: typed.Source, Placeholder: anywhere, Autocomplete: "off", Wide: true,
				Help: "Or one address, or a range such as 10.0.0.0/24.",
			},
			{Kind: Text, Name: firewall.FieldNote, Label: "Note", Value: typed.Note, Placeholder: "What this rule is for", Autocomplete: "off", Wide: true},
		},
	}}
}

func blockDialog(address, seconds string) FormDialog {
	lengths := make([]Option, len(carerules.HandBlockSeconds))
	for position, length := range carerules.HandBlockSeconds {
		lengths[position] = Option{Value: strconv.Itoa(length), Label: blockLengthNames[position]}
	}
	return FormDialog{Title: "Block an address", Form: Form{
		Action: blockAddressPath, Submit: "Block", CancelPath: firewallPage.Path,
		Fields: []Field{
			{
				Kind: Text, Name: firewall.FieldAddress, Label: "Address", Value: address, Placeholder: "203.0.113.200", Required: true, Autocomplete: "off", Autofocus: true,
				Help: "An IPv6 address blocks its /64.",
			},
			{Kind: Select, Name: firewall.FieldSeconds, Label: "For how long", Value: seconds, Options: lengths},
		},
	}}
}

func (site *site) switchFirewall(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	turnOn := r.PostForm.Has(fieldFirewallOn)
	phrase := firewall.SwitchPhrase(turnOn)
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return phrase })
	err := site.firewall.Switch(r.Context(), turnOn, r.PostForm.Has(firewall.FieldSSHClosed), watcher)
	notice := noticeFirewallOff
	if turnOn {
		notice = noticeFirewallOn
	}
	site.answerFirewallChange(w, r, err, firewallPage.Path, notice, func(status int, refusal *accounts.FieldError) {
		view := firewallView{status: status, message: refusalMessage(refusal)}
		if refusal.Field == firewall.FieldSSHClosed {
			view = firewallView{status: status, sshClosed: refusal}
		}
		site.showFirewallWith(w, r, actor, view)
	})
}

func (site *site) addFirewallRule(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := firewall.TypedRule{
		Ports: r.PostFormValue(firewall.FieldPorts), Protocol: r.PostFormValue(firewall.FieldProtocol),
		Source: r.PostFormValue(firewall.FieldSource), Note: r.PostFormValue(firewall.FieldNote),
	}
	err := site.firewall.AddRule(r.Context(), typed, site.watchJobs(r, activity.ForServer, firewall.AddRulePhrase))
	site.answerFirewallChange(w, r, err, firewallPage.Path, noticeRuleAdded, func(status int, refusal *accounts.FieldError) {
		dialog := addRuleDialog(typed)
		dialog.Form = dialog.Form.withError(refusal)
		site.showFirewallWith(w, r, actor, firewallView{status: status, dialog: dialog})
	})
}

func (site *site) deleteFirewallRules(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	ticked := r.PostForm[TickedField]
	watcher := site.watchJobs(r, activity.ForServer, firewall.DeleteRulesPhrase)
	err := site.firewall.DeleteRules(r.Context(), ticked, r.PostForm.Has(firewall.FieldSSHClosed), watcher)
	site.answerFirewallChange(w, r, err, firewallPage.Path, noticeRuleDeleted, func(status int, refusal *accounts.FieldError) {
		view := firewallView{status: status, message: refusalMessage(refusal)}
		if refusal.Field == firewall.FieldSSHClosed {
			view = firewallView{status: status, sshClosed: refusal, deleted: ticked}
		}
		site.showFirewallWith(w, r, actor, view)
	})
}

func (site *site) blockAddress(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	address, length := r.PostFormValue(firewall.FieldAddress), r.PostFormValue(firewall.FieldSeconds)
	// A length that is no number is 0, which no choice of the form is.
	seconds, _ := strconv.Atoi(length)
	requester, _ := netip.ParseAddrPort(r.RemoteAddr)
	watcher := site.watchJobs(r, activity.ForServer, firewall.BlockPhrase)
	err := site.firewall.BlockByHand(r.Context(), actor.Username, address, seconds, requester.Addr(), watcher)
	site.answerFirewallChange(w, r, err, firewallPage.Path, noticeAddressBlocked, func(status int, refusal *accounts.FieldError) {
		dialog := blockDialog(address, length)
		dialog.Form = dialog.Form.withError(refusal)
		site.showFirewallWith(w, r, actor, firewallView{status: status, dialog: dialog})
	})
}

func (site *site) unblockAddresses(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	err := site.firewall.Unblock(r.Context(), r.PostForm[TickedField], site.watchJobs(r, activity.ForServer, firewall.UnblockPhrase))
	site.answerFirewallChange(w, r, err, firewallPage.Path, noticeAddressUnblocked, site.showFirewallRefusal(w, r, actor))
}

// showFirewallRefusal shows 028 with a refusal or a failure as the page's message.
func (site *site) showFirewallRefusal(w http.ResponseWriter, r *http.Request, actor accounts.Account) func(status int, refusal *accounts.FieldError) {
	return func(status int, refusal *accounts.FieldError) {
		site.showFirewallWith(w, r, actor, firewallView{status: status, message: refusalMessage(refusal)})
	}
}

// answerFirewallChange answers a request that changed the firewall. A change that worked sends
// the browser on to backTo, 028 or 056, with the notice of the key. A refusal shows the page again through
// showAgain with 422, and a firewall the root service did not take with 500 and
// firewallNotAccepted, its cause in the server's log. Anything else is answered as errorForForm
// does: a row that does not exist as a refusal, a held lock as 503.
func (site *site) answerFirewallChange(w http.ResponseWriter, r *http.Request, err error, backTo, noticeKey string, showAgain func(status int, refusal *accounts.FieldError)) {
	if err == nil {
		sendOnWithNotice(w, r, backTo, noticeKey)
		return
	}
	var failed *steps.FailedError
	if errors.As(err, &failed) {
		log.Printf("a change of the firewall failed: %v", err)
		showAgain(http.StatusInternalServerError, &accounts.FieldError{Message: firewallNotAccepted})
		return
	}
	if refusal := errorForForm(w, err); refusal != nil {
		showAgain(statusRefusedForm, refusal)
	}
}

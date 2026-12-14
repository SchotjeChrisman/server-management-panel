package rootservice

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
)

// This file holds write_firewall. The whole firewall of the server is one file the root service
// writes from the description panel-web sends, and the firewall unit loads it with nft: the root
// service's own unit has no network, so nft run here would reach none or the wrong one. nft takes
// the file whole or not at all, so a load that fails leaves the rules loaded before; the file
// that was there is then put back, and the next boot loads what the kernel has now.
//
// write_firewall takes the firewall lock first and holds it while the unit runs. Inside it, it
// takes the one-operation lock twice, once to check and write the file and once to take the
// unit's outcome, and gives it back while the unit runs. Nothing takes the firewall lock while it
// holds the one-operation lock.

const (
	nftProgram        = "/usr/sbin/nft"
	journalctlProgram = "/usr/bin/journalctl"
	firewallFolder    = "/etc/server-panel/firewall"
	firewallFileName  = "ruleset.nft"
	firewallFile      = firewallFolder + "/" + firewallFileName
	firewallUnit      = "server-panel-firewall.service"
	firewallUnitFile  = "/etc/systemd/system/" + firewallUnit
	firewallTemplate  = "ruleset.nft.tmpl"
	firewallRunLimit  = 30 * time.Second
	// firewallJournalLines is how many of the unit's journal lines a failed load answers with.
	firewallJournalLines = 10
)

var (
	errFirewallNotInstalled = errors.New("the firewall is not installed on this server")
	errNoPanelPort          = fmt.Errorf("the panel's port is a whole number from 1 to %d", carerules.MaxPort)
	errFirewallNotLoaded    = errors.New("the firewall unit did not load the rules; the file that was there was put back")
)

// protocolMatches are how a rule of each protocol matches its ports in the file.
var protocolMatches = map[string]string{
	carerules.ProtocolTCP:  "tcp dport",
	carerules.ProtocolUDP:  "udp dport",
	carerules.ProtocolBoth: "meta l4proto { tcp, udp } th dport",
}

// firewallView is what the template writes: every value parsed and written anew by this file.
type firewallView struct {
	Enabled   bool
	PanelPort int
	Rules     []firewallRuleView
	Blocked4  []carerules.Block
	Blocked6  []carerules.Block
}

type firewallRuleView struct {
	Source string
	Match  string
	Ports  string
}

// operateFirewall runs write_firewall as the lines at the top of this file say.
func (server *Server) operateFirewall(request rootapi.Request) rootapi.Answer {
	server.firewallLock.Lock()
	defer server.firewallLock.Unlock()
	job := server.newJob()
	err := server.writeFirewall(job, request)
	return server.answerOf(job, request, nil, err)
}

func (server *Server) writeFirewall(job *job, request rootapi.Request) error {
	var err error
	server.alone(func() { err = job.stageFirewall(request) })
	if err != nil {
		return err
	}
	// What systemctl says of a failed load points at the server's journal, which is read below.
	_, loadErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", firewallUnit}, Timeout: firewallRunLimit})
	server.alone(func() { err = job.takeFirewallLoad(loadErr) })
	return err
}

// stageFirewall checks the description and writes the file from it, keeping what was there.
func (job *job) stageFirewall(request rootapi.Request) error {
	fields, err := readFields[rootapi.FirewallFields](request.Fields)
	if err != nil {
		return withCode(rootapi.CodeInvalid, err)
	}
	view, err := firewallViewOf(fields)
	if err != nil {
		return withCode(rootapi.CodeInvalid, err)
	}
	if err := job.checkInstalled(errFirewallNotInstalled, nftProgram, firewallUnitFile, firewallFolder); err != nil {
		return err
	}
	content, err := render(firewallTemplate, view)
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	return failedUnlessCoded(job.stage(firewallFile, content))
}

// firewallViewOf checks every value of the description by its rule and parses it into what the
// file holds.
func firewallViewOf(fields rootapi.FirewallFields) (firewallView, error) {
	if fields.PanelPort < 1 || fields.PanelPort > carerules.MaxPort {
		return firewallView{}, errNoPanelPort
	}
	rules := make([]carerules.FirewallRule, len(fields.Rules))
	for index, rule := range fields.Rules {
		rules[index] = carerules.FirewallRule(rule)
	}
	if err := carerules.CheckFirewallRules(rules); err != nil {
		return firewallView{}, err
	}
	blocks := make([]carerules.Block, len(fields.Blocked))
	for index, block := range fields.Blocked {
		blocks[index] = carerules.Block(block)
	}
	if err := carerules.CheckBlocks(blocks); err != nil {
		return firewallView{}, err
	}
	view := firewallView{Enabled: fields.Enabled, PanelPort: fields.PanelPort}
	for _, rule := range rules {
		view.Rules = append(view.Rules, ruleViewOf(rule))
	}
	for _, block := range blocks {
		address := netip.MustParseAddr(block.Address)
		written := carerules.Block{Address: address.String(), Seconds: block.Seconds}
		if address.Is4() {
			view.Blocked4 = append(view.Blocked4, written)
		} else {
			view.Blocked6 = append(view.Blocked6, written)
		}
	}
	return view, nil
}

// ruleViewOf writes a rule that passed its check anew from what it parses into.
func ruleViewOf(rule carerules.FirewallRule) firewallRuleView {
	items, _ := carerules.ParsePorts(rule.Ports)
	view := firewallRuleView{Match: protocolMatches[rule.Protocol], Ports: carerules.PortsText(items)}
	if rule.Source != "" {
		view.Source = netip.MustParsePrefix(rule.Source).String()
	}
	return view
}

// takeFirewallLoad drops what was kept when the unit loaded the file, and otherwise puts it back
// and answers with the unit's last journal lines.
func (job *job) takeFirewallLoad(loadErr error) error {
	kept, err := job.keptFiles(firewallFolder, func(fileName string) bool { return fileName == firewallFileName })
	if err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	if loadErr == nil {
		job.say("loaded the firewall rules")
		return failedUnlessCoded(job.dropKept(kept))
	}
	job.say("%v", loadErr)
	job.sayJournalOf(firewallUnit, firewallJournalLines, "cat")
	return withCode(rootapi.CodeFailed, errors.Join(errFirewallNotLoaded, job.putBackKept(kept)))
}

// sayJournalOf adds the unit's last journal lines to the output, in journalctl's output form.
func (job *job) sayJournalOf(unit string, lines int, outputForm string) {
	arguments := []string{"--unit=" + unit, "--lines=" + strconv.Itoa(lines), "--output=" + outputForm, "--no-pager", "--quiet"}
	output, err := job.system.Run(Command{Program: journalctlProgram, Arguments: arguments})
	job.sayOutputOf(output)
	if err != nil {
		job.say("the journal was not read: %v", err)
	}
}

// checkInstalled answers unreachable, with the reason, when one of the paths is not there.
func (job *job) checkInstalled(notInstalled error, paths ...string) error {
	for _, path := range paths {
		isThere, err := exists(job.path(path))
		if err != nil {
			return withCode(rootapi.CodeUnreachable, err)
		}
		if !isThere {
			return withCode(rootapi.CodeUnreachable, notInstalled)
		}
	}
	return nil
}

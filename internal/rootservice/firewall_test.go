package rootservice

import (
	"fmt"
	"net/netip"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"serverpanel/internal/rootapi"
)

const panelPort = 2222

var startFirewallCommand = []string{"/usr/bin/systemctl", "start", "server-panel-firewall.service"}

// everyKindOfFirewall is a firewall that is on with a rule of each protocol, rules with and
// without a source, and blocks of both families.
func everyKindOfFirewall() rootapi.FirewallFields {
	return rootapi.FirewallFields{
		Enabled:   true,
		PanelPort: panelPort,
		Rules: []rootapi.FirewallRule{
			{Ports: "21, 49152-65534", Protocol: "tcp", Source: ""},
			{Ports: "22", Protocol: "tcp", Source: "203.0.113.7/32"},
			{Ports: "53", Protocol: "both", Source: ""},
			{Ports: "80, 443", Protocol: "tcp", Source: ""},
			{Ports: "51820", Protocol: "udp", Source: "10.0.0.0/24"},
		},
		Blocked: []rootapi.BlockedAddress{
			{Address: "203.0.113.200", Seconds: 3600},
			{Address: "2001:db8:1:2::", Seconds: 604800},
			{Address: "198.51.100.9", Seconds: 86400},
			{Address: "2001:db8:9::", Seconds: 2592000},
		},
	}
}

// firewallMachine is a server on a machine with the firewall installed. Its systemctl stands in
// for the firewall unit and fails with unitErr; its journalctl prints journal.
type firewallMachine struct {
	t       *testing.T
	server  *Server
	system  *fakeSystem
	job     *job
	unitErr error
	journal string
}

func newFirewallMachine(t *testing.T) *firewallMachine {
	t.Helper()
	system := &fakeSystem{}
	server, _ := newTestServer(t, system)
	machine := &firewallMachine{t: t, server: server, system: system, job: server.newJob()}
	for _, file := range []string{nftProgram, firewallUnitFile} {
		writeFile(t, machine.job.path(file), "")
	}
	if err := os.MkdirAll(machine.job.path(firewallFolder), 0o755); err != nil {
		t.Fatal(err)
	}
	system.answerCommand = func(command Command) ([]byte, error) {
		if command.Program == journalctlProgram {
			return []byte(machine.journal), nil
		}
		return nil, machine.unitErr
	}
	return machine
}

func (machine *firewallMachine) write(fields any) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateFirewall(requestFor(machine.t, rootapi.WriteFirewall, fields))
}

func (machine *firewallMachine) file() string {
	machine.t.Helper()
	return readFile(machine.t, machine.job.path(firewallFile))
}

func TestFirewallFilesAgainstTheirGoldenFiles(t *testing.T) {
	off := everyKindOfFirewall()
	off.Enabled = false
	tests := []struct {
		golden string
		fields rootapi.FirewallFields
	}{
		{"firewall-every-kind.nft", everyKindOfFirewall()},
		{"firewall-off.nft", off},
		{"firewall-without-rules.nft", rootapi.FirewallFields{Enabled: true, PanelPort: panelPort}},
	}
	for _, test := range tests {
		t.Run(test.golden, func(t *testing.T) {
			machine := newFirewallMachine(t)
			wantAnswerOK(t, machine.write(test.fields))
			checkGolden(t, test.golden, []byte(machine.file()))
		})
	}
}

func wantAnswerOK(t *testing.T, answer rootapi.Answer) {
	t.Helper()
	if !answer.OK {
		t.Fatalf("answered %+v, want ok", answer)
	}
}

// Rule: outside the template's fixed lines the file holds only numbers, port ranges, addresses,
// prefixes, seconds and the template's own words, for every description the checks take.
func TestTheFirewallFileHoldsOnlyParsedValues(t *testing.T) {
	fixedLines := firewallLinesOf(t, rootapi.FirewallFields{Enabled: true, PanelPort: panelPort})
	templateWords := []string{"ip", "saddr", "tcp", "udp", "meta", "l4proto", "{", "}", "th", "dport", "accept", "elements", "=", "timeout"}
	ports := []string{"1", "65535", "80, 443", "70-90, 80", "21, 49152-65534", "1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15"}
	sources := []string{"", "10.0.0.0/8", "192.168.1.0/24", "203.0.113.7/32"}
	addresses := []string{"203.0.113.200", "2001:db8:1:2::", "8.8.8.8", "2a01:4f8::"}
	for _, protocol := range []string{"tcp", "udp", "both"} {
		for _, port := range ports {
			for _, source := range sources {
				for index, address := range addresses {
					fields := rootapi.FirewallFields{
						Enabled: true, PanelPort: 65535,
						Rules:   []rootapi.FirewallRule{{Ports: port, Protocol: protocol, Source: source}},
						Blocked: []rootapi.BlockedAddress{{Address: address, Seconds: index*86400 + 1}},
					}
					for _, line := range firewallLinesOf(t, fields) {
						if slices.Contains(fixedLines, line) {
							continue
						}
						for _, token := range strings.FieldsFunc(line, func(character rune) bool { return character == ' ' || character == ',' }) {
							if !slices.Contains(templateWords, token) && !isParsedFirewallValue(token) {
								t.Errorf("the line %q holds %q", line, token)
							}
						}
					}
				}
			}
		}
	}
}

func firewallLinesOf(t *testing.T, fields rootapi.FirewallFields) []string {
	t.Helper()
	view, err := firewallViewOf(fields)
	if err != nil {
		t.Fatalf("firewallViewOf(%+v) = %v", fields, err)
	}
	content, err := render(firewallTemplate, view)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(content), "\n")
}

func isParsedFirewallValue(token string) bool {
	if _, err := netip.ParseAddr(token); err == nil {
		return true
	}
	if _, err := netip.ParsePrefix(token); err == nil {
		return true
	}
	first, last, _ := strings.Cut(strings.TrimSuffix(token, "s"), "-")
	_, firstErr := strconv.Atoi(first)
	_, lastErr := strconv.Atoi(last)
	return firstErr == nil && (last == "" || lastErr == nil)
}

func TestWriteFirewallStartsTheUnitAndKeepsNothing(t *testing.T) {
	machine := newFirewallMachine(t)

	wantAnswerOK(t, machine.write(everyKindOfFirewall()))

	if commands := machine.system.commandsRun(); !reflect.DeepEqual(commands, [][]string{startFirewallCommand}) {
		t.Errorf("ran %q, want the unit started alone", commands)
	}
	if entries, _ := os.ReadDir(machine.job.path(firewallFolder)); len(entries) != 1 {
		t.Errorf("the firewall folder holds %v, want the rules file alone", entries)
	}
}

func TestWriteFirewallPutsTheOldFileBackWhenTheUnitFails(t *testing.T) {
	machine := newFirewallMachine(t)
	wantAnswerOK(t, machine.write(everyKindOfFirewall()))
	loaded := machine.file()
	machine.unitErr = exitedWith(1)
	machine.journal = "/etc/server-panel/firewall/ruleset.nft:30:5-9: Error: syntax error\n"
	filesBefore := filesOf(t, machine.job)

	answer := machine.write(rootapi.FirewallFields{Enabled: true, PanelPort: panelPort})

	wantRefusal(t, answer, rootapi.CodeFailed)
	if machine.file() != loaded {
		t.Errorf("the rules file is\n%s\nwant the one loaded before", machine.file())
	}
	if filesAfter := filesOf(t, machine.job); !reflect.DeepEqual(filesAfter, filesBefore) {
		t.Errorf("the files changed:\nbefore: %q\nafter:  %q", filesBefore, filesAfter)
	}
	if !slices.ContainsFunc(answer.Output, func(line string) bool { return strings.Contains(line, "syntax error") }) {
		t.Errorf("output %q, want the unit's journal", answer.Output)
	}
	wantJournalRead := []string{
		"/usr/bin/journalctl", "--unit=server-panel-firewall.service", "--lines=10", "--output=cat", "--no-pager", "--quiet",
	}
	if commands := machine.system.commandsRun(); !slices.ContainsFunc(commands, func(command []string) bool { return slices.Equal(command, wantJournalRead) }) {
		t.Errorf("ran %q, want %q", commands, wantJournalRead)
	}
}

func TestAFirstFirewallFileThatFailsToLoadIsRemoved(t *testing.T) {
	machine := newFirewallMachine(t)
	machine.unitErr = exitedWith(1)

	wantRefusal(t, machine.write(everyKindOfFirewall()), rootapi.CodeFailed)

	if isThere, _ := exists(machine.job.path(firewallFile)); isThere {
		t.Error("the rules file is there, want none")
	}
	if entries, _ := os.ReadDir(machine.job.path(firewallFolder)); len(entries) != 0 {
		t.Errorf("the firewall folder holds %v, want nothing", entries)
	}
}

func TestWriteFirewallRefusesWithoutTheFirewall(t *testing.T) {
	for _, missing := range []string{nftProgram, firewallUnitFile, firewallFolder} {
		t.Run(missing, func(t *testing.T) {
			machine := newFirewallMachine(t)
			if err := os.Remove(machine.job.path(missing)); err != nil {
				t.Fatal(err)
			}
			filesBefore := filesOf(t, machine.job)

			wantRefusal(t, machine.write(everyKindOfFirewall()), rootapi.CodeUnreachable)
			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
}

func TestWriteFirewallRefusesFieldsThatBreakARule(t *testing.T) {
	withRule := func(rule rootapi.FirewallRule) rootapi.FirewallFields {
		fields := everyKindOfFirewall()
		fields.Rules = append(fields.Rules, rule)
		return fields
	}
	withBlock := func(block rootapi.BlockedAddress) rootapi.FirewallFields {
		fields := everyKindOfFirewall()
		fields.Blocked = append(fields.Blocked, block)
		return fields
	}
	manyRules, manyBlocks := everyKindOfFirewall(), everyKindOfFirewall()
	manyRules.Rules, manyBlocks.Blocked = nil, nil
	for port := 1; port <= 101; port++ {
		manyRules.Rules = append(manyRules.Rules, rootapi.FirewallRule{Ports: strconv.Itoa(port), Protocol: "tcp"})
	}
	for number := range 1001 {
		manyBlocks.Blocked = append(manyBlocks.Blocked, rootapi.BlockedAddress{Address: fmt.Sprintf("10.0.%d.%d", number/250, number%250+1), Seconds: 60})
	}
	noPort, highPort := everyKindOfFirewall(), everyKindOfFirewall()
	noPort.PanelPort, highPort.PanelPort = 0, 65536
	tests := map[string]any{
		"the panel's port 0":       noPort,
		"the panel's port 65536":   highPort,
		"a command after a port":   withRule(rootapi.FirewallRule{Ports: "80; flush ruleset", Protocol: "tcp"}),
		"a line feed in the ports": withRule(rootapi.FirewallRule{Ports: "80\n", Protocol: "tcp"}),
		"a port with a zero":       withRule(rootapi.FirewallRule{Ports: "080", Protocol: "tcp"}),
		"a range of one port":      withRule(rootapi.FirewallRule{Ports: "80-80", Protocol: "tcp"}),
		"ports as typed with ','":  withRule(rootapi.FirewallRule{Ports: "8080,8443", Protocol: "tcp"}),
		"another protocol":         withRule(rootapi.FirewallRule{Ports: "1", Protocol: "icmp"}),
		"a source with host bits":  withRule(rootapi.FirewallRule{Ports: "1", Protocol: "tcp", Source: "10.0.0.1/24"}),
		"an IPv6 source":           withRule(rootapi.FirewallRule{Ports: "1", Protocol: "tcp", Source: "2001:db8::/32"}),
		"a source without /32":     withRule(rootapi.FirewallRule{Ports: "1", Protocol: "tcp", Source: "10.0.0.1"}),
		"a rule twice":             withRule(rootapi.FirewallRule{Ports: "22", Protocol: "tcp", Source: "203.0.113.7/32"}),
		"101 rules":                manyRules,
		"a loopback block":         withBlock(rootapi.BlockedAddress{Address: "127.0.0.1", Seconds: 60}),
		"a block with a zone":      withBlock(rootapi.BlockedAddress{Address: "2001:db8::%eth0", Seconds: 60}),
		"a mapped block":           withBlock(rootapi.BlockedAddress{Address: "::ffff:203.0.113.9", Seconds: 60}),
		"an IPv6 block not a /64":  withBlock(rootapi.BlockedAddress{Address: "2001:db8:1:2::abcd", Seconds: 60}),
		"a block of 0 seconds":     withBlock(rootapi.BlockedAddress{Address: "203.0.113.9", Seconds: 0}),
		"a block of 30 days and 1": withBlock(rootapi.BlockedAddress{Address: "203.0.113.9", Seconds: 2592001}),
		"an address twice":         withBlock(rootapi.BlockedAddress{Address: "203.0.113.200", Seconds: 60}),
		"1001 blocks":              manyBlocks,
		"a member of its own":      map[string]any{"enabled": true, "panel_port": 1, "rules": []any{}, "blocked": []any{}, "flush": true},
		"a member left out":        map[string]any{"enabled": true, "panel_port": 1, "rules": []any{}},
	}
	for about, fields := range tests {
		t.Run(about, func(t *testing.T) {
			machine := newFirewallMachine(t)
			filesBefore := filesOf(t, machine.job)

			wantRefusal(t, machine.write(fields), rootapi.CodeInvalid)
			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
}

func TestTwoWritesOfTheFirewallTakeTurns(t *testing.T) {
	machine := newFirewallMachine(t)
	running := make(chan struct{})
	release := make(chan struct{})
	var firstUnit sync.Once
	machine.system.whileRunning = func() {
		firstUnit.Do(func() {
			close(running)
			<-release
		})
	}
	first := make(chan rootapi.Answer)
	go func() { first <- machine.write(everyKindOfFirewall()) }()
	<-running
	second := make(chan rootapi.Answer)
	go func() { second <- machine.write(rootapi.FirewallFields{Enabled: false, PanelPort: panelPort}) }()

	// The one-operation lock is free while the unit runs.
	wantAnswerOK(t, machine.server.operateOneAtATime(requestFor(t, rootapi.ReadRootVersion, rootapi.NoFields{})))
	select {
	case <-second:
		t.Fatal("the second write ended while the first one's unit ran")
	default:
	}
	close(release)
	wantAnswerOK(t, <-first)
	wantAnswerOK(t, <-second)
	if !strings.HasSuffix(machine.file(), "destroy table inet server_panel\n") {
		t.Errorf("the rules file is\n%s\nwant the second write's", machine.file())
	}
	if commands := machine.system.commandsRun(); len(commands) != 2 {
		t.Errorf("ran %q, want the unit started twice", commands)
	}
}

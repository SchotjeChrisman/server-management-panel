package firewall

import (
	"context"
	"errors"
	"slices"
	"time"

	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// WriteStep is the one step of every change of the firewall, as Activity shows it.
const WriteStep = "Write the firewall rules"

// firewallState is what a firewall file is written from.
type firewallState struct {
	isOn   bool
	rules  []Rule
	blocks []Block
}

// fieldsOf is the description of a firewall: while it is off, without rules and blocks, so that
// the file takes the panel's table away and nothing else. A block has the whole seconds it has
// left; one that ran out is not sent.
func (service *Service) fieldsOf(state firewallState) rootapi.FirewallFields {
	fields := rootapi.FirewallFields{Enabled: state.isOn, PanelPort: service.panelPort}
	if !state.isOn {
		return fields
	}
	for _, rule := range state.rules {
		fields.Rules = append(fields.Rules, rootapi.FirewallRule{Ports: rule.Ports, Protocol: rule.Protocol, Source: rule.Source})
	}
	now := service.now()
	for _, block := range state.blocks {
		if seconds := secondsLeft(block, now); seconds > 0 {
			fields.Blocked = append(fields.Blocked, rootapi.BlockedAddress{Address: block.Address, Seconds: seconds})
		}
	}
	return fields
}

func secondsLeft(block Block, now time.Time) int {
	return int(min(block.Until.Unix()-now.Unix(), carerules.MaxBlockSeconds))
}

// write sends the whole firewall to the root service as a job of one step, and stores the change
// with finish once the firewall unit has loaded it. A firewall that was not taken leaves the rows
// as they were.
func (service *Service) write(ctx context.Context, watcher steps.Watcher, subject string, state firewallState, finish func(ctx context.Context) error) error {
	fields := service.fieldsOf(state)
	step := steps.Step{Phrase: WriteStep, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.WriteFirewall(ctx, fields)
	}}
	err := steps.Run(ctx, watcher, subject, []steps.Step{step}, finish)
	service.noteInstalled(err)
	return err
}

// noteInstalled keeps what a write said of the firewall's program and unit, for the page.
func (service *Service) noteInstalled(err error) {
	var refused *rootapi.RefusedError
	isNotInstalled := errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable
	service.installedLock.Lock()
	defer service.installedLock.Unlock()
	if err == nil || isNotInstalled {
		service.isNotInstalled = isNotInstalled
	}
}

// IsInstalled says whether the server has the firewall's program and unit, as the last write
// found; before the first write it is taken to have them.
func (service *Service) IsInstalled() bool {
	service.installedLock.Lock()
	defer service.installedLock.Unlock()
	return !service.isNotInstalled
}

// readState reads what the firewall file is written from. The caller holds the lock.
func (service *Service) readState(ctx context.Context) (firewallState, error) {
	rules, err := service.rules(ctx)
	if err != nil {
		return firewallState{}, err
	}
	blocks, err := service.blocks(ctx)
	if err != nil {
		return firewallState{}, err
	}
	return firewallState{isOn: service.isOn(), rules: rules, blocks: blocks}, nil
}

// BringInStep sends the firewall as the rows have it, as the panel does once when it starts.
func (service *Service) BringInStep(ctx context.Context, watcher steps.Watcher) error {
	return service.changeAsPanel(ctx, func(ctx context.Context) error {
		state, err := service.readState(ctx)
		if err != nil {
			return err
		}
		return service.write(ctx, watcher, "", state, nil)
	})
}

// Overview is what Firewall (028) shows.
type Overview struct {
	IsOn        bool
	IsInstalled bool
	// PanelPort is the port of the row "This panel".
	PanelPort int
	// Rules are in the order of their lowest port.
	Rules []Rule
	// Blocks are those that have not run out, the one that lasts longest first, each with the
	// failed sign-ins of its kind from its address today.
	Blocks []ShownBlock
}

// ShownBlock is a block with the failed sign-ins its reason counts.
type ShownBlock struct {
	Block
	FailuresToday int
}

// Overview reads what Firewall shows.
func (service *Service) Overview(ctx context.Context) (Overview, error) {
	rules, err := service.rules(ctx)
	if err != nil {
		return Overview{}, err
	}
	blocks, err := service.blocks(ctx)
	if err != nil {
		return Overview{}, err
	}
	overview := Overview{IsOn: service.isOn(), IsInstalled: service.IsInstalled(), PanelPort: service.panelPort, Rules: rules}
	slices.SortStableFunc(blocks, func(a, b Block) int { return b.Until.Compare(a.Until) })
	for _, block := range blocks {
		failures, err := service.failuresToday(ctx, block)
		if err != nil {
			return Overview{}, err
		}
		overview.Blocks = append(overview.Blocks, ShownBlock{Block: block, FailuresToday: failures})
	}
	return overview, nil
}

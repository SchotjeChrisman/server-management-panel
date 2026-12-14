package firewall

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/steps"
)

// FieldSSHClosed is the tick the refusal to turn the firewall on offers: "Turn on although SSH
// is closed to some or all addresses".
const FieldSSHClosed = "ssh_closed"

// SwitchPhrase is what Activity calls turning the firewall on or off.
func SwitchPhrase(turnOn bool) string {
	if turnOn {
		return "Turn the firewall on"
	}
	return "Turn the firewall off"
}

// Switch turns the firewall on, with the rules, or off, without them, as one job. Turning it on
// is refused at FieldSSHClosed while a port the SSH server listens on is in no rule without a
// source, unless isSSHClosedAccepted: an admin who reaches the panel through an SSH tunnel needs
// SSH. Turning it off ends every block.
func (service *Service) Switch(ctx context.Context, turnOn, isSSHClosedAccepted bool, watcher steps.Watcher) error {
	return service.changeAsAdmin(ctx, func(ctx context.Context) error {
		state, err := service.readState(ctx)
		if err != nil {
			return err
		}
		if turnOn && !isSSHClosedAccepted {
			if err := service.checkSSHOpen(ctx, state.rules); err != nil {
				return err
			}
		}
		state.isOn = turnOn
		return service.write(ctx, watcher, "", state, func(ctx context.Context) error {
			if !turnOn {
				if _, err := service.database.ExecContext(ctx, "DELETE FROM blocked_addresses"); err != nil {
					return fmt.Errorf("end the blocks: %w", err)
				}
			}
			return service.settings.SetFirewallOn(ctx, turnOn)
		})
	})
}

// checkSSHOpen refuses while a port the SSH server listens on is open only to some sources or to
// none. A server without an SSH server has no such port.
func (service *Service) checkSSHOpen(ctx context.Context, rules []Rule) error {
	server, err := service.rootService.ReadSSH(ctx)
	var refused *rootapi.RefusedError
	if errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read the ports of the SSH server: %w", err)
	}
	var closed []string
	for _, port := range server.Ports {
		if port != service.panelPort && !isOpenToAll(rules, port) {
			closed = append(closed, strconv.Itoa(port))
		}
	}
	if len(closed) == 0 {
		return nil
	}
	return &accounts.FieldError{
		Field: FieldSSHClosed,
		Message: "SSH listens on port " + strings.Join(closed, ", ") + ", which no rule without an address opens. " +
			"Add such a rule first, or tick this to turn the firewall on all the same.",
	}
}

// isOpenToAll says whether a rule without a source opens the TCP port.
func isOpenToAll(rules []Rule, port int) bool {
	return slices.ContainsFunc(rules, func(rule Rule) bool {
		if rule.Source != "" || rule.Protocol == carerules.ProtocolUDP {
			return false
		}
		items, _ := carerules.ParsePorts(rule.Ports)
		return slices.ContainsFunc(items, func(item carerules.PortItem) bool { return item.First <= port && port <= item.Last })
	})
}

package firewall

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/steps"
)

// The fields of Add firewall rule (149), as accounts.FieldError.Field carries them.
const (
	FieldPorts    = "ports"
	FieldProtocol = "protocol"
	FieldSource   = "source"
	FieldNote     = "note"
)

// maxTicked bounds how many rows one delete names, so that a request cannot make the panel
// look up more rows than the firewall can hold.
const maxTicked = carerules.MaxFirewallRules

// Rule is a stored rule: each field in the form carerules' parser returns, the source empty for
// anywhere. Every rule allows.
type Rule struct {
	Number   int64
	Ports    string
	Protocol string
	Source   string
	Note     string
}

func (rule Rule) firewallRule() carerules.FirewallRule {
	return carerules.FirewallRule{Ports: rule.Ports, Protocol: rule.Protocol, Source: rule.Source}
}

// lowestPort is the first port the rule opens, which 028 orders the rules by.
func (rule Rule) lowestPort() int {
	items, _ := carerules.ParsePorts(rule.Ports)
	lowest := carerules.MaxPort
	for _, item := range items {
		lowest = min(lowest, item.First)
	}
	return lowest
}

// TypedRule is what Add firewall rule posts.
type TypedRule struct {
	Ports    string
	Protocol string
	Source   string
	Note     string
}

// AddRulePhrase and DeleteRulesPhrase are what Activity calls a change of the rules, after the
// ports of the rules it adds or deletes; several deleted rules have theirs joined by "; ".
func AddRulePhrase(ports string) string {
	return "Add a firewall rule for " + ports
}

func DeleteRulesPhrase(ports string) string {
	if strings.Contains(ports, rulesJoiner) {
		return "Delete the firewall rules for " + ports
	}
	return "Delete the firewall rule for " + ports
}

const rulesJoiner = "; "

// AddRule adds a rule that allows, as one job about its ports. It is refused when a field breaks
// its rule, when the firewall holds as many rules as it can, and when a rule with the same ports,
// protocol and source is there.
func (service *Service) AddRule(ctx context.Context, typed TypedRule, watcher steps.Watcher) error {
	rule, err := parseRule(typed)
	if err != nil {
		return err
	}
	return service.changeAsAdmin(ctx, func(ctx context.Context) error {
		state, err := service.readState(ctx)
		if err != nil {
			return err
		}
		state.rules = append(state.rules, rule)
		if err := checkRules(state.rules); err != nil {
			return err
		}
		return service.write(ctx, watcher, rule.Ports, state, func(ctx context.Context) error {
			return service.insertRule(ctx, rule)
		})
	})
}

// parseRule reads the typed fields into the forms they are stored in.
func parseRule(typed TypedRule) (Rule, error) {
	items, err := carerules.ParsePorts(typed.Ports)
	if err != nil {
		return Rule{}, &accounts.FieldError{Field: FieldPorts, Message: err.Error()}
	}
	if !carerules.IsProtocol(typed.Protocol) {
		return Rule{}, &accounts.FieldError{Field: FieldProtocol, Message: carerules.ErrNoProtocol.Error()}
	}
	source, err := carerules.ParseSource(typed.Source)
	if err != nil {
		return Rule{}, &accounts.FieldError{Field: FieldSource, Message: err.Error()}
	}
	if err := carerules.CheckNote(typed.Note); err != nil {
		return Rule{}, &accounts.FieldError{Field: FieldNote, Message: err.Error()}
	}
	return Rule{Ports: carerules.PortsText(items), Protocol: typed.Protocol, Source: source, Note: typed.Note}, nil
}

// checkRules holds the cap and the double against a whole set of rules, as a message above the form.
func checkRules(rules []Rule) error {
	checked := make([]carerules.FirewallRule, len(rules))
	for position, rule := range rules {
		checked[position] = rule.firewallRule()
	}
	if err := carerules.CheckFirewallRules(checked); err != nil {
		return &accounts.FieldError{Message: err.Error()}
	}
	return nil
}

// DeleteRules deletes the rules the ticked rows name by their numbers, as one job about their
// ports. A number that names no rule refuses the whole request with accounts.ErrNotAllowed.
// While the firewall is on, a delete that leaves a port the SSH server listens on in no rule
// without a source is refused as Switch refuses turning it on, unless isSSHClosedAccepted: it
// closes SSH just the same.
func (service *Service) DeleteRules(ctx context.Context, ticked []string, isSSHClosedAccepted bool, watcher steps.Watcher) error {
	if len(ticked) == 0 || len(ticked) > maxTicked {
		return accounts.ErrNotAllowed
	}
	return service.changeAsAdmin(ctx, func(ctx context.Context) error {
		state, err := service.readState(ctx)
		if err != nil {
			return err
		}
		numbers, ports, err := rulesNamed(state.rules, ticked)
		if err != nil {
			return err
		}
		state.rules = slices.DeleteFunc(state.rules, func(rule Rule) bool { return slices.Contains(numbers, rule.Number) })
		if state.isOn && !isSSHClosedAccepted {
			if err := service.checkSSHOpen(ctx, state.rules); err != nil {
				return err
			}
		}
		return service.write(ctx, watcher, strings.Join(ports, rulesJoiner), state, func(ctx context.Context) error {
			return service.removeRules(ctx, numbers)
		})
	})
}

// rulesNamed returns the numbers and the ports of the rules the ticked rows name, each of which
// must be written exactly as the number of one of these rules.
func rulesNamed(rules []Rule, ticked []string) (numbers []int64, ports []string, err error) {
	for _, text := range ticked {
		index := slices.IndexFunc(rules, func(rule Rule) bool { return strconv.FormatInt(rule.Number, 10) == text })
		if index < 0 {
			return nil, nil, accounts.ErrNotAllowed
		}
		if !slices.Contains(numbers, rules[index].Number) {
			numbers, ports = append(numbers, rules[index].Number), append(ports, rules[index].Ports)
		}
	}
	return numbers, ports, nil
}

// rules reads the stored rules in the order of their lowest port.
func (service *Service) rules(ctx context.Context) ([]Rule, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT number, ports, protocol, source, note FROM firewall_rules ORDER BY number")
	if err != nil {
		return nil, fmt.Errorf("read the firewall rules: %w", err)
	}
	defer rows.Close()
	var rules []Rule
	for rows.Next() {
		var rule Rule
		if err := rows.Scan(&rule.Number, &rule.Ports, &rule.Protocol, &rule.Source, &rule.Note); err != nil {
			return nil, fmt.Errorf("read the firewall rules: %w", err)
		}
		rules = append(rules, rule)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the firewall rules: %w", err)
	}
	slices.SortStableFunc(rules, func(a, b Rule) int { return cmp.Compare(a.lowestPort(), b.lowestPort()) })
	return rules, nil
}

func (service *Service) insertRule(ctx context.Context, rule Rule) error {
	const statement = "INSERT INTO firewall_rules (ports, protocol, source, note) VALUES (?, ?, ?, ?)"
	if _, err := service.database.ExecContext(ctx, statement, rule.Ports, rule.Protocol, rule.Source, rule.Note); err != nil {
		return fmt.Errorf("store the firewall rule for %s: %w", rule.Ports, err)
	}
	return nil
}

func (service *Service) removeRules(ctx context.Context, numbers []int64) error {
	return inTransaction(ctx, service.database, "delete the firewall rules", func(transaction *sql.Tx) error {
		for _, number := range numbers {
			if _, err := transaction.ExecContext(ctx, "DELETE FROM firewall_rules WHERE number = ?", number); err != nil {
				return err
			}
		}
		return nil
	})
}

// inTransaction runs statements in one transaction, which what names in an error.
func inTransaction(ctx context.Context, database *sql.DB, what string, statements func(transaction *sql.Tx) error) error {
	transaction, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	defer transaction.Rollback()
	if err := statements(transaction); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

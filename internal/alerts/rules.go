package alerts

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
)

// Rule is an alert rule as stored.
type Rule struct {
	Number int64
	// Seed is the key of a seeded rule; empty for a rule an admin added.
	Seed          string
	Name          string
	Watch         monitorrules.Watch
	Comparison    monitorrules.Comparison
	Value         int64
	Minutes       int
	Severity      monitorrules.Severity
	ByMail        bool
	ByWebhook     bool
	RemindSeconds int
	TellsWhenOver bool
	IsOn          bool
}

// IsSeeded says the rule is one of the drawn ones, which cannot be deleted.
func (rule Rule) IsSeeded() bool {
	return rule.Seed != ""
}

// HasFixedSentence says the rule watches what only seeded rules watch: its sentence is drawn and
// its numbers are constants, so its form changes severity, channels, reminder and the switch alone.
func (rule Rule) HasFixedSentence() bool {
	return monitorrules.CheckWatch(rule.Watch) != nil
}

// IsCritical says the rule opens critical alerts.
func (rule Rule) IsCritical() bool {
	return rule.Severity == monitorrules.SeverityCritical
}

// fixedSentences are the drawn sentences of the rules only the seed has.
var fixedSentences = map[monitorrules.Watch]string{
	monitorrules.WatchDiskFullSoon: "A file system is full within " + strconv.Itoa(monitorrules.FullSoonDays) + " days at the pace it grows",
	monitorrules.WatchDiskHealth:   "A disk reports bad sectors",
	monitorrules.WatchSiteCheck:    "A check fails 2 times in a row",
	monitorrules.WatchCertificate:  "Less than " + strconv.Itoa(monitorrules.LittleTimeLeftDays) + " days left, or a renewal fails",
	monitorrules.WatchUpdates:      "A security update has waited for more than " + strconv.Itoa(securityUpdateDays) + " days",
}

// securityUpdateDays is how long a security update may wait before the rule "Updates" holds.
const securityUpdateDays = 7

// halfOfAll is a share of 50 % in hundredths, which swap's sentence says in words.
const halfOfAll = 50 * monitorrules.HundredthsPerUnit

// Sentence is "Opens an alert when", put together from the rule's fields with fixed words.
func (rule Rule) Sentence() string {
	if sentence, isFixed := fixedSentences[rule.Watch]; isFixed {
		return sentence
	}
	var condition string
	switch rule.Watch {
	case monitorrules.WatchFileSystem:
		condition = "A file system is above " + ValueText(rule.Watch, rule.Value)
	case monitorrules.WatchMailQueue:
		condition = "More than " + ValueText(rule.Watch, rule.Value) + " messages"
	case monitorrules.WatchFailedSignIns:
		condition = "More than " + ValueText(rule.Watch, rule.Value) + " in an hour"
	case monitorrules.WatchService:
		condition = "A service is not running"
	case monitorrules.WatchBackups:
		condition = "A backup fails, or the last one is older than " + ValueText(rule.Watch, rule.Value) + " hours"
	case monitorrules.WatchSwap:
		condition = comparisonWord(rule.Comparison) + " " + ValueText(rule.Watch, rule.Value)
		if rule.Comparison == monitorrules.ComparisonAbove && rule.Value == halfOfAll {
			condition = "More than half in use"
		}
	default:
		condition = comparisonWord(rule.Comparison) + " " + ValueText(rule.Watch, rule.Value)
	}
	return condition + forText(rule.Minutes)
}

func comparisonWord(comparison monitorrules.Comparison) string {
	if comparison == monitorrules.ComparisonBelow {
		return "Below"
	}
	return "Above"
}

// forText is the end of a sentence for "For at least": nothing for at once.
func forText(minutes int) string {
	switch minutes {
	case 0:
		return ""
	case 1:
		return " for 1 minute"
	}
	return " for " + strconv.Itoa(minutes) + " minutes"
}

// ValueText writes a rule's value as typed: a load with up to two decimals, a share as a whole per
// cent, the others as whole numbers.
func ValueText(watch monitorrules.Watch, value int64) string {
	switch watch {
	case monitorrules.WatchLoad:
		return hundredthsText(value)
	case monitorrules.WatchProcessor, monitorrules.WatchMemory, monitorrules.WatchSwap, monitorrules.WatchFileSystem:
		return strconv.FormatInt(value/monitorrules.HundredthsPerUnit, 10) + "%"
	}
	return strconv.FormatInt(value, 10)
}

// hundredthsText writes hundredths with at most two decimals and no trailing zeros: "4", "1.5".
func hundredthsText(value int64) string {
	text := strconv.FormatFloat(float64(value)/monitorrules.HundredthsPerUnit, 'f', 2, 64)
	for text[len(text)-1] == '0' {
		text = text[:len(text)-1]
	}
	if text[len(text)-1] == '.' {
		text = text[:len(text)-1]
	}
	return text
}

// NotifiesText is "Notifies": "Mail", "Webhook", "Mail and webhook" or "Nobody".
func (rule Rule) NotifiesText() string {
	switch {
	case rule.ByMail && rule.ByWebhook:
		return "Mail and webhook"
	case rule.ByMail:
		return "Mail"
	case rule.ByWebhook:
		return "Webhook"
	}
	return "Nobody"
}

// RemindTexts are the choices of "Remind while open" in words.
var RemindTexts = map[int]string{0: "Never", 3600: "Every hour", 21600: "Every 6 hours", 86400: "Every day"}

// RemindsText is "Reminds": "Every hour while open", or "Never".
func (rule Rule) RemindsText() string {
	if rule.RemindSeconds == 0 {
		return RemindTexts[0]
	}
	return RemindTexts[rule.RemindSeconds] + " while open"
}

// SeverityText is the severity in words.
func SeverityText(severity monitorrules.Severity) string {
	if severity == monitorrules.SeverityCritical {
		return "Critical"
	}
	return "Warning"
}

// aboutTexts are what 048's "About" says of each watch.
var aboutTexts = map[monitorrules.Watch]string{
	monitorrules.WatchLoad: AboutServer, monitorrules.WatchProcessor: AboutServer, monitorrules.WatchMemory: AboutServer,
	monitorrules.WatchSwap: AboutServer, monitorrules.WatchFileSystem: AboutDisk, monitorrules.WatchDiskFullSoon: AboutDisk,
	monitorrules.WatchDiskHealth: AboutDisk, monitorrules.WatchMailQueue: AboutMail, monitorrules.WatchFailedSignIns: AboutSignIns,
	monitorrules.WatchService: AboutService, monitorrules.WatchBackups: AboutBackup, monitorrules.WatchSiteCheck: AboutSiteCheck,
	monitorrules.WatchCertificate: AboutCertificate, monitorrules.WatchUpdates: AboutUpdates,
}

// The kinds of what an alert is about.
const (
	AboutSiteCheck   = "Site check"
	AboutService     = "Service"
	AboutCertificate = "Certificate"
	AboutDisk        = "Disk"
	AboutServer      = "Server"
	AboutBackup      = "Backup"
	AboutMail        = "Mail"
	AboutSignIns     = "Sign-ins"
	AboutUpdates     = "Updates"
)

// About is the kind of what the rule's alerts are about.
func (rule Rule) About() string {
	return aboutTexts[rule.Watch]
}

// The form fields of a rule, as accounts.FieldError.Field carries them.
const (
	FieldName       = "name"
	FieldWatch      = "watch"
	FieldComparison = "comparison"
	FieldValue      = "value"
	FieldMinutes    = "minutes"
	FieldSeverity   = "severity"
	FieldMail       = "mail"
	FieldWebhook    = "webhook"
	FieldRemind     = "remind"
	FieldOver       = "over"
	// FieldOn is on the form of a rule with a fixed sentence alone: the others switch on 050.
	FieldOn = "on"
)

// ErrTooManyRules is the refusal of a rule past the cap.
var ErrTooManyRules = errors.New("The panel keeps at most " + strconv.Itoa(monitorrules.MaxAlertRules) + " alert rules. Delete one first.")

const ruleColumns = `number, COALESCE(seed, ''), name, watch, comparison, value, minutes, severity, mail, webhook,
	remind_seconds, tell_when_over, is_on`

func scanRule(row scanner) (Rule, error) {
	var rule Rule
	var watch, comparison, severity string
	err := row.Scan(&rule.Number, &rule.Seed, &rule.Name, &watch, &comparison, &rule.Value, &rule.Minutes, &severity,
		&rule.ByMail, &rule.ByWebhook, &rule.RemindSeconds, &rule.TellsWhenOver, &rule.IsOn)
	rule.Watch, rule.Comparison, rule.Severity = monitorrules.Watch(watch), monitorrules.Comparison(comparison), monitorrules.Severity(severity)
	return rule, err
}

type scanner interface {
	Scan(targets ...any) error
}

// Rules lists every rule in the order made, the seed first.
func (service *Service) Rules(ctx context.Context) ([]Rule, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT "+ruleColumns+" FROM alert_rules ORDER BY number")
	if err != nil {
		return nil, fmt.Errorf("read the alert rules: %w", err)
	}
	defer rows.Close()
	var rules []Rule
	for rows.Next() {
		rule, err := scanRule(rows)
		if err != nil {
			return nil, fmt.Errorf("read the alert rules: %w", err)
		}
		rules = append(rules, rule)
	}
	return rules, rows.Err()
}

// Numbered returns the rule with the number; accounts.ErrNotAllowed when there is none.
func (service *Service) Numbered(ctx context.Context, number int64) (Rule, error) {
	rule, err := scanRule(service.database.QueryRowContext(ctx, "SELECT "+ruleColumns+" FROM alert_rules WHERE number = ?", number))
	if errors.Is(err, sql.ErrNoRows) {
		return Rule{}, accounts.ErrNotAllowed
	}
	if err != nil {
		return Rule{}, fmt.Errorf("read alert rule %d: %w", number, err)
	}
	return rule, nil
}

// Add adds a rule from its form. A field outside its rule comes back as a *accounts.FieldError, the
// switch, which its form lacks, as accounts.ErrNotAllowed.
func (service *Service) Add(ctx context.Context, typed url.Values) (Rule, error) {
	rule, err := readForm(Rule{IsOn: true}, typed)
	if err != nil {
		return Rule{}, err
	}
	// The count and the insert are one statement, so that parallel adds cannot pass the cap together.
	const statement = `INSERT INTO alert_rules (name, watch, comparison, value, minutes, severity, mail, webhook, remind_seconds,
		tell_when_over, is_on) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1 WHERE (SELECT COUNT(*) FROM alert_rules) < ?`
	result, err := service.database.ExecContext(ctx, statement, rule.Name, string(rule.Watch), string(rule.Comparison), rule.Value,
		rule.Minutes, string(rule.Severity), rule.ByMail, rule.ByWebhook, rule.RemindSeconds, rule.TellsWhenOver, monitorrules.MaxAlertRules)
	if err != nil {
		return Rule{}, fmt.Errorf("add the alert rule %s: %w", rule.Name, err)
	}
	added, err := result.RowsAffected()
	if err != nil {
		return Rule{}, err
	}
	if added == 0 {
		return Rule{}, &accounts.FieldError{Message: ErrTooManyRules.Error()}
	}
	rule.Number, err = result.LastInsertId()
	return rule, err
}

// Save changes a rule from its form. A rule with a fixed sentence takes severity, channels,
// reminder, "Also tell when it is over" and the switch alone, and refuses a field of its condition
// with accounts.ErrNotAllowed; any other rule refuses the switch so.
func (service *Service) Save(ctx context.Context, rule Rule, typed url.Values) (Rule, error) {
	changed, err := readForm(rule, typed)
	if err != nil {
		return Rule{}, err
	}
	const statement = `UPDATE alert_rules SET name = ?, watch = ?, comparison = ?, value = ?, minutes = ?, severity = ?, mail = ?,
		webhook = ?, remind_seconds = ?, tell_when_over = ?, is_on = ? WHERE number = ?`
	_, err = service.database.ExecContext(ctx, statement, changed.Name, string(changed.Watch), string(changed.Comparison), changed.Value,
		changed.Minutes, string(changed.Severity), changed.ByMail, changed.ByWebhook, changed.RemindSeconds, changed.TellsWhenOver,
		changed.IsOn, rule.Number)
	if err != nil {
		return Rule{}, fmt.Errorf("save alert rule %d: %w", rule.Number, err)
	}
	return changed, nil
}

// Switch turns a rule on or off. Its open alerts close at the next look.
func (service *Service) Switch(ctx context.Context, rule Rule) (Rule, error) {
	rule.IsOn = !rule.IsOn
	if _, err := service.database.ExecContext(ctx, "UPDATE alert_rules SET is_on = ? WHERE number = ?", rule.IsOn, rule.Number); err != nil {
		return Rule{}, fmt.Errorf("switch alert rule %d: %w", rule.Number, err)
	}
	return rule, nil
}

// Delete removes a rule an admin added, with its alerts; a seeded rule is accounts.ErrNotAllowed.
func (service *Service) Delete(ctx context.Context, rule Rule) error {
	if rule.IsSeeded() {
		return accounts.ErrNotAllowed
	}
	if _, err := service.database.ExecContext(ctx, "DELETE FROM alert_rules WHERE number = ? AND seed IS NULL", rule.Number); err != nil {
		return fmt.Errorf("delete alert rule %d: %w", rule.Number, err)
	}
	return nil
}

// conditionFields are the fields of what a rule watches, compares and how long, which a rule with
// a fixed sentence keeps.
var conditionFields = []string{FieldName, FieldWatch, FieldComparison, FieldValue, FieldMinutes}

// readForm reads a rule's form over what the rule holds; a rule not stored yet has number 0.
// Every field is checked against the rules of monitorrules; a rule with a fixed sentence keeps its
// name, watch and numbers. A rule field the rule's form does not offer is accounts.ErrNotAllowed,
// as a field of another kind is on a check's form: dropping it would save something other than
// what was sent.
func readForm(rule Rule, typed url.Values) (Rule, error) {
	hasFixedForm := rule.Number != 0 && rule.HasFixedSentence()
	if hasFixedForm && slices.ContainsFunc(conditionFields, typed.Has) || !hasFixedForm && typed.Has(FieldOn) {
		return Rule{}, accounts.ErrNotAllowed
	}
	if !hasFixedForm {
		if err := readCondition(&rule, typed); err != nil {
			return Rule{}, err
		}
	}
	rule.Severity = monitorrules.Severity(typed.Get(FieldSeverity))
	if !rule.Severity.IsKnown() {
		return Rule{}, &accounts.FieldError{Field: FieldSeverity, Message: "Choose one of the choices offered."}
	}
	remind, err := monitorrules.ParseRemindSeconds(typed.Get(FieldRemind))
	if err != nil {
		return Rule{}, &accounts.FieldError{Field: FieldRemind, Message: err.Error()}
	}
	rule.RemindSeconds = remind
	rule.ByMail, rule.ByWebhook, rule.TellsWhenOver = typed.Has(FieldMail), typed.Has(FieldWebhook), typed.Has(FieldOver)
	if hasFixedForm {
		rule.IsOn = typed.Has(FieldOn)
	}
	return rule, nil
}

// readCondition reads the name and what the rule watches, compares and how long.
func readCondition(rule *Rule, typed url.Values) error {
	name, err := monitorrules.CheckName(typed.Get(FieldName))
	if err != nil {
		return &accounts.FieldError{Field: FieldName, Message: err.Error()}
	}
	watch := monitorrules.Watch(typed.Get(FieldWatch))
	if err := monitorrules.CheckWatch(watch); err != nil {
		return &accounts.FieldError{Field: FieldWatch, Message: err.Error()}
	}
	comparison := monitorrules.Comparison(typed.Get(FieldComparison))
	if err := monitorrules.CheckComparison(watch, comparison); err != nil {
		return &accounts.FieldError{Field: FieldComparison, Message: err.Error()}
	}
	value, err := monitorrules.ParseRuleValue(watch, typed.Get(FieldValue))
	if err != nil {
		return &accounts.FieldError{Field: FieldValue, Message: err.Error()}
	}
	minutes, err := monitorrules.ParseForAtLeastMinutes(typed.Get(FieldMinutes))
	if err != nil {
		return &accounts.FieldError{Field: FieldMinutes, Message: err.Error()}
	}
	rule.Name, rule.Watch, rule.Comparison, rule.Value, rule.Minutes = name, watch, comparison, value, minutes
	return nil
}

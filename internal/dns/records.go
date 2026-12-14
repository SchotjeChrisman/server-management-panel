package dns

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds what the zone pages do with the records of a finished domain: DNS records
// and the zone of DNS administration work on all of them, MX records on the MX records at the
// domain itself. Each change is a job of its own under the one lock of sites.

// The form fields of the zone pages, as accounts.FieldError.Field carries them.
const (
	FieldName       = "name"
	FieldType       = "type"
	FieldValue      = "value"
	FieldMailServer = "mail_server"
	FieldPriority   = "priority"
)

// Record is a record of a domain's zone as a page lists it.
type Record struct {
	// Number is the row's number, by which a delete request names the record.
	Number int64
	dnsrules.Record
}

// TypedRecord is a record as the form of a zone page carries it.
type TypedRecord struct {
	Name  string
	Type  string
	Value string
}

var (
	errMailServerNotFull  = errors.New("Give the mail server's full name with a period at the end, such as mail.example.net.")
	errPriorityNotOffered = errors.New("Choose one from the list.")
)

// The priorities MX records offers: 0 to 100 in steps of 10.
const (
	highestOfferedPriority = 100
	priorityStep           = 10
)

// MXPriorities returns the priorities MX records offers, as its form writes them.
func MXPriorities() []string {
	var priorities []string
	for priority := 0; priority <= highestOfferedPriority; priority += priorityStep {
		priorities = append(priorities, strconv.Itoa(priority))
	}
	return priorities
}

// Records lists the records of a domain's zone in the order they were added.
func (service *Service) Records(ctx context.Context, domain string) ([]Record, error) {
	stored, err := service.readRecords(ctx, domain)
	if err != nil {
		return nil, err
	}
	records := make([]Record, len(stored))
	for position, record := range stored {
		records[position] = Record{Number: record.number, Record: record.Record}
	}
	return records, nil
}

// MXRecords lists the MX records at the domain itself, by priority and then by mail server.
func (service *Service) MXRecords(ctx context.Context, domain string) ([]Record, error) {
	records, err := service.Records(ctx, domain)
	if err != nil {
		return nil, err
	}
	records = slices.DeleteFunc(records, func(record Record) bool { return !isMXAtDomain(record.Record) })
	slices.SortStableFunc(records, func(a, b Record) int {
		return cmp.Or(cmp.Compare(a.Priority, b.Priority), cmp.Compare(a.Value, b.Value))
	})
	return records, nil
}

func isMXAtDomain(record dnsrules.Record) bool {
	return record.Type == dnsrules.MX && record.Name == ""
}

// AddRecord adds the record typed on a zone page to the zone of a finished domain. domain is
// the one the page checked; the job checks it again once it holds the server.
func (service *Service) AddRecord(ctx context.Context, domain sites.Domain, typed TypedRecord, watcher steps.Watcher) error {
	record, err := parseRecord(typed, domain.Name)
	if err != nil {
		return err
	}
	return service.addRecord(ctx, domain, record, FieldValue, watcher)
}

// parseRecord reads a typed record into what is kept, each field by its rule.
func parseRecord(typed TypedRecord, domain string) (dnsrules.Record, error) {
	recordType, err := dnsrules.ParseType(typed.Type)
	if err != nil {
		return dnsrules.Record{}, refusedAt(FieldType, err)
	}
	name, err := dnsrules.ParseName(recordType, typed.Name, domain)
	if err != nil {
		return dnsrules.Record{}, refusedAt(FieldName, err)
	}
	value, priority, err := dnsrules.ParseValue(recordType, typed.Value, domain)
	if err != nil {
		return dnsrules.Record{}, refusedAt(FieldValue, err)
	}
	return dnsrules.Record{Name: name, Type: recordType, Value: value, Priority: priority}, nil
}

// AddMXRecord adds an MX record at the domain itself, as MX records takes it: a mail server,
// which there must be a full name with its period, and a priority from MXPriorities. It is the
// record the zone page would add from the same priority and name.
func (service *Service) AddMXRecord(ctx context.Context, domain sites.Domain, mailServer, priority string, watcher steps.Watcher) error {
	if !slices.Contains(MXPriorities(), priority) {
		return refusedAt(FieldPriority, errPriorityNotOffered)
	}
	if !strings.HasSuffix(mailServer, ".") {
		return refusedAt(FieldMailServer, errMailServerNotFull)
	}
	value, parsedPriority, err := dnsrules.ParseValue(dnsrules.MX, priority+" "+mailServer, domain.Name)
	if err != nil {
		return refusedAt(FieldMailServer, err)
	}
	record := dnsrules.Record{Type: dnsrules.MX, Value: value, Priority: parsedPriority}
	return service.addRecord(ctx, domain, record, FieldMailServer, watcher)
}

// addRecord adds a record that passed its rules; a zone that cannot take it is refused at field.
func (service *Service) addRecord(ctx context.Context, domain sites.Domain, record dnsrules.Record, field string, watcher steps.Watcher) error {
	return service.changeRecords(ctx, domain, field, watcher, func(records []storedRecord) ([]storedRecord, error) {
		return append(records, storedRecord{Record: record}), nil
	})
}

// DeleteRecords deletes the ticked records of a domain's zone, each named by its number.
func (service *Service) DeleteRecords(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	isAny := func(dnsrules.Record) bool { return true }
	return service.deleteRecords(ctx, domain, ticked, isAny, watcher)
}

// DeleteMXRecords deletes ticked MX records at the domain itself; the number of any other
// record refuses the request. The domain may be left without MX records.
func (service *Service) DeleteMXRecords(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	return service.deleteRecords(ctx, domain, ticked, isMXAtDomain, watcher)
}

// deleteRecords deletes the records whose numbers are ticked, each once. A number that is not
// that of a record of the domain that mayGo refuses the whole request before anything changes,
// as a domain of another account would be. A zone that would then break a rule is refused as
// a whole.
func (service *Service) deleteRecords(ctx context.Context, domain sites.Domain, ticked []string, mayGo func(dnsrules.Record) bool, watcher steps.Watcher) error {
	return service.changeRecords(ctx, domain, "", watcher, func(records []storedRecord) ([]storedRecord, error) {
		for _, number := range slices.Compact(slices.Sorted(slices.Values(ticked))) {
			position := slices.IndexFunc(records, func(record storedRecord) bool {
				return strconv.FormatInt(record.number, 10) == number && mayGo(record.Record)
			})
			if position < 0 {
				return nil, accounts.ErrNotAllowed
			}
			records = slices.Delete(records, position, position+1)
		}
		return records, nil
	})
}

// changeRecords does one change of the records of a finished domain as a job of its own.
// change returns the records as they are to be, from a copy of those stored. The zones of the
// domain and its pointers as they would be then are checked as a whole, and a zone that breaks
// a rule is refused at field. Then the rows are written with the next serial and the zones are
// sent and loaded; when the name server does not take them, the rows and the serial go back.
// Once it has taken them, the steps of what CallToFollowRecords was given follow them in the same
// job; when one of those fails the records stay changed.
func (service *Service) changeRecords(ctx context.Context, domain sites.Domain, field string, watcher steps.Watcher, change func(records []storedRecord) ([]storedRecord, error)) error {
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		if err := service.checkStillFinished(ctx, domain); err != nil {
			return err
		}
		before, err := service.zoneOf(ctx, domain)
		if err != nil {
			return err
		}
		records, err := change(slices.Clone(before.records))
		if err != nil {
			return err
		}
		changed := before.changedRecords(records, service.now())
		pointers, err := service.pointersOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		if err := checkZones(zonesFields(domain, pointers, changed)); err != nil {
			return refusedAt(field, err)
		}
		zoneChange, err := service.changed(ctx, domain, before, changed)
		if err != nil {
			return err
		}
		if service.followRecords != nil {
			zoneChange.After, err = service.followRecords(ctx, domain, mailServersOf(before.records))
			if err != nil {
				return errors.Join(err, zoneChange.PutBack(ctx))
			}
			zoneChange.AfterFailed = " The records are changed all the same."
		}
		return sites.FollowZones(ctx, watcher, domain, zoneChange)
	})
}

// mailServersOf returns the targets of the MX records at the domain itself among these records.
func mailServersOf(records []storedRecord) []string {
	var mailServers []string
	for _, record := range records {
		if isMXAtDomain(record.Record) {
			mailServers = append(mailServers, record.Value)
		}
	}
	return mailServers
}

// checkStillFinished checks, once the job holds the server, that the domain a page checked is
// still a finished domain of the same account: in between it may have been deleted, or deleted
// and added again by another account.
func (service *Service) checkStillFinished(ctx context.Context, domain sites.Domain) error {
	own, err := service.sites.Of(ctx, domain.Username)
	if err != nil {
		return err
	}
	isFinished := slices.ContainsFunc(own, func(stored sites.Domain) bool {
		return stored.Name == domain.Name && !stored.NotFinished
	})
	if !isFinished {
		return accounts.ErrNotAllowed
	}
	return nil
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

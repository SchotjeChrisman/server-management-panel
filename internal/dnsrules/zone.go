package dnsrules

import (
	"errors"
	"fmt"
	"strings"
)

// ErrZoneFull refuses a record beyond the cap, and one that would make the request that carries
// the zone too long for the root service.
var ErrZoneFull = fmt.Errorf("A zone holds at most %d records.", MaxRecords)

var errNoNameServer = errors.New("A zone needs at least one NS record.")

// recordSet is what the caps of one set count: the records of one type under one name.
type recordSet struct {
	name       string
	recordType Type
}

// CheckZones is the rule of a zone as a whole, for the zone of the domain and the zone of each of
// its pointers, which hold the same records under their own name. BIND refuses or drops a zone
// that breaks one of these; the records are taken to pass CheckRecord already.
func CheckZones(domain string, pointers []string, records []Record) error {
	if err := checkRecordSets(domain, records); err != nil {
		return err
	}
	if err := checkNameServerAddresses(domain, records); err != nil {
		return err
	}
	if name, isTooLong := nameTooLongUnder(domain, records); isTooLong {
		return fmt.Errorf("%s has more than %d characters with the domain.", name, MaxNameBytes)
	}
	for _, pointer := range pointers {
		if err := checkNameServerAddresses(pointer, records); err != nil {
			return fmt.Errorf("In the zone of the pointer %s: %w", pointer, err)
		}
		// A pointer can be longer than its domain, so a name that fits under the domain may not.
		if name, isTooLong := nameTooLongUnder(pointer, records); isTooLong {
			return fmt.Errorf("%s is too long under the pointer %s.", name, pointer)
		}
	}
	return nil
}

// checkRecordSets holds the rules that are the same under every zone name: the caps, no record
// twice, a CNAME alone under its name, and at least one NS record.
func checkRecordSets(domain string, records []Record) error {
	if len(records) > MaxRecords {
		return ErrZoneFull
	}
	isKept := make(map[Record]bool, len(records))
	recordsInSet := make(map[recordSet]int)
	recordsUnderName := make(map[string]int)
	hasNameServer := false
	for _, record := range records {
		shownName := ShownName(record.Name, domain)
		if isKept[record] {
			return fmt.Errorf("%s already has this %s record.", shownName, record.Type)
		}
		isKept[record] = true
		set := recordSet{name: record.Name, recordType: record.Type}
		recordsInSet[set]++
		if recordsInSet[set] > MaxRecordsPerSet {
			return fmt.Errorf("%s can hold at most %d %s records.", shownName, MaxRecordsPerSet, record.Type)
		}
		recordsUnderName[record.Name]++
		hasNameServer = hasNameServer || record.Type == NS
	}
	for _, record := range records {
		if record.Type == CNAME && recordsUnderName[record.Name] > 1 {
			return fmt.Errorf("%s is a CNAME and can hold nothing else.", ShownName(record.Name, domain))
		}
	}
	if !hasNameServer {
		return errNoNameServer
	}
	return nil
}

// checkNameServerAddresses says whether every NS record whose target lies in the zone has an A or
// AAAA record under the target's name.
func checkNameServerAddresses(zone string, records []Record) error {
	hasAddress := make(map[string]bool)
	for _, record := range records {
		if record.Type == A || record.Type == AAAA {
			hasAddress[record.Name] = true
		}
	}
	for _, record := range records {
		if record.Type != NS {
			continue
		}
		name, isInZone := nameInZone(record.Value, zone)
		if isInZone && !hasAddress[name] {
			return fmt.Errorf("%s is a name server of this zone and needs an address.", record.Value)
		}
	}
	return nil
}

// nameTooLongUnder returns the first name of the records that is past the cap under the zone.
func nameTooLongUnder(zone string, records []Record) (name string, isTooLong bool) {
	for _, record := range records {
		if !fitsUnder(record.Name, zone) {
			return record.Name, true
		}
	}
	return "", false
}

// nameInZone returns the part of a full name before the zone's name, when the name is the zone or
// lies under it.
func nameInZone(fullName, zone string) (name string, isInZone bool) {
	if fullName == zone {
		return "", true
	}
	return strings.CutSuffix(fullName, "."+zone)
}

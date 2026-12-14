package rootservice

import (
	"slices"
	"strings"

	"serverpanel/internal/dnsrules"
	"serverpanel/internal/rootapi"
)

const (
	zoneTemplate     = "zone.tmpl"
	zoneListTemplate = "zone-list.tmpl"

	// maxTextPieceBytes is the most one quoted piece of a TXT record holds; BIND takes a piece of
	// 256 bytes as a syntax error.
	maxTextPieceBytes = 255
)

// zoneView is what the zone template is filled with.
type zoneView struct {
	Username string
	Domain   string
	Zone     string
	// FirstNameServer is the target of the first NS record, which the SOA record names.
	FirstNameServer string
	Serial          int64
	Records         []zoneRecordView
}

type zoneRecordView struct {
	// Owner is the record's name in full, with its period.
	Owner string
	TTL   int
	Type  dnsrules.Type
	// Data is what follows the type: the address, the target with its period, the priority and
	// the target, or the text in quoted pieces.
	Data string
}

// zoneListLine is one zone the name server loads.
type zoneListLine struct {
	Zone string
	File string
}

// keptRecords reads the records of a request as package dnsrules keeps them.
func keptRecords(records []rootapi.ZoneRecord) []dnsrules.Record {
	kept := make([]dnsrules.Record, 0, len(records))
	for _, record := range records {
		kept = append(kept, dnsrules.Record{
			Name: record.Name, Type: dnsrules.Type(record.Type), Value: record.Value, Priority: record.Priority,
		})
	}
	return kept
}

// zoneFileContent returns the file of one zone of a request that passed checkZones: the domain's
// own zone or a pointer's, which holds the same records under its own name.
func zoneFileContent(fields rootapi.ZonesFields, zone string) ([]byte, error) {
	view := zoneView{Username: fields.Username, Domain: fields.Domain, Zone: zone, Serial: fields.Serial}
	for _, record := range keptRecords(fields.Records) {
		if record.Type == dnsrules.NS && view.FirstNameServer == "" {
			view.FirstNameServer = record.Value
		}
		view.Records = append(view.Records, zoneRecordView{
			Owner: ownerName(record.Name, zone),
			TTL:   dnsrules.TTL(record.Type),
			Type:  record.Type,
			Data:  recordData(record),
		})
	}
	return render(zoneTemplate, view)
}

func ownerName(name, zone string) string {
	if name == "" {
		return zone + "."
	}
	return name + "." + zone + "."
}

// recordData writes a value as the zone file takes it. A text value holds no quote and no
// backslash, so nothing in it ends its quotes.
func recordData(record dnsrules.Record) string {
	if record.Type != dnsrules.TXT {
		return dnsrules.ShownValue(record)
	}
	var pieces []string
	for piece := range slices.Chunk([]byte(record.Value), maxTextPieceBytes) {
		pieces = append(pieces, `"`+string(piece)+`"`)
	}
	return strings.Join(pieces, " ")
}

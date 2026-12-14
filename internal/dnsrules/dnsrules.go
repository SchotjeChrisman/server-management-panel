// Package dnsrules holds every rule on the records of a zone: what a record's name, type and
// value may be, what a zone as a whole must hold, the caps and the TTL of each type. The web part
// checks what a person typed with these functions, and the root service checks every field of a
// request with the same ones again before it writes a zone file. All of them are pure, and the
// package uses nothing of the panel but siterules.
//
// A name or a target that passes its rule holds only lower-case letters, digits, "-", "_", "*" and
// dots, and a text value nothing outside 0x20 to 0x7E and neither `"` nor `\`, so nothing that
// passes can end a quote, start a line or be read as zone-file syntax. An error is a sentence to
// show at the field.
package dnsrules

import (
	"errors"
	"fmt"
)

// Type is the type of a record. Only the types below are offered.
type Type string

const (
	A     Type = "A"
	AAAA  Type = "AAAA"
	CNAME Type = "CNAME"
	MX    Type = "MX"
	NS    Type = "NS"
	TXT   Type = "TXT"
)

// Types are the record types in the order of the type choice.
var Types = []Type{A, AAAA, CNAME, MX, NS, TXT}

// The caps of a zone. BIND stops loading a zone at 101 records of one type under one name.
const (
	MaxRecordsPerSet = 20
	MaxRecords       = 300
	MaxTextBytes     = 1000
	// MaxNameBytes is the most a record's name may have with the name of its zone.
	MaxNameBytes = 253
)

// The range of a zone's serial: what a zone file's SOA record takes.
const (
	MinSerial = 1
	MaxSerial = 4294967295
)

// TTL is not a choice: name servers change seldom, everything else may change within the hour.
const (
	nameServerTTL = 86400
	otherTTL      = 3600
)

// Record is a record as it is kept: Name is the part before the domain ("" for the domain
// itself), Value the address, the target without its period or the text, and Priority that of an
// MX record and 0 for every other type.
type Record struct {
	Name     string
	Type     Type
	Value    string
	Priority int
}

var errNoType = errors.New("Choose A, AAAA, CNAME, MX, NS or TXT.")

// ParseType reads the chosen type.
func ParseType(typed string) (Type, error) {
	for _, recordType := range Types {
		if string(recordType) == typed {
			return recordType, nil
		}
	}
	return "", errNoType
}

// TTL returns the time to live a record of the type is written with.
func TTL(recordType Type) int {
	if recordType == NS {
		return nameServerTTL
	}
	return otherTTL
}

// CheckRecord is the rule of a record as it is kept: its type, its name under the domain and its
// value by the rule of its type.
func CheckRecord(record Record, domain string) error {
	if _, err := ParseType(string(record.Type)); err != nil {
		return err
	}
	if err := checkName(record.Type, record.Name, domain); err != nil {
		return err
	}
	return checkValue(record)
}

// CheckSerial is the rule of a zone's serial.
func CheckSerial(serial int64) error {
	if serial < MinSerial || serial > MaxSerial {
		return fmt.Errorf("A serial is a number from %d to %d.", MinSerial, MaxSerial)
	}
	return nil
}

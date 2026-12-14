package dnsrules

import (
	"slices"
	"testing"
)

func TestCaps(t *testing.T) {
	caps := []struct {
		name string
		cap  int
		want int
	}{
		{"records of one set", MaxRecordsPerSet, 20},
		{"records of a zone", MaxRecords, 300},
		{"bytes of a TXT value", MaxTextBytes, 1000},
		{"bytes of a name with its zone", MaxNameBytes, 253},
	}
	for _, test := range caps {
		if test.cap != test.want {
			t.Errorf("the cap on %s is %d, want %d", test.name, test.cap, test.want)
		}
	}
}

func TestTypes(t *testing.T) {
	want := []Type{A, AAAA, CNAME, MX, NS, TXT}
	if !slices.Equal(Types, want) {
		t.Errorf("Types = %v, want %v", Types, want)
	}
	for _, recordType := range want {
		if parsed, err := ParseType(string(recordType)); err != nil || parsed != recordType {
			t.Errorf("ParseType(%q) = %q, %v, want it taken", recordType, parsed, err)
		}
	}
	for _, typed := range []string{"", "a", "Mx", "PTR", "SRV", "CAA", "SOA", "ANY", "A ", " A", "A\n"} {
		if parsed, err := ParseType(typed); err == nil {
			t.Errorf("ParseType(%q) = %q, want it refused", typed, parsed)
		}
	}
}

func TestTTL(t *testing.T) {
	for _, recordType := range Types {
		want := 3600
		if recordType == NS {
			want = 86400
		}
		if ttl := TTL(recordType); ttl != want {
			t.Errorf("TTL(%s) = %d, want %d", recordType, ttl, want)
		}
	}
}

func TestCheckSerial(t *testing.T) {
	for _, serial := range []int64{1, 1765400000, 4294967295} {
		if err := CheckSerial(serial); err != nil {
			t.Errorf("CheckSerial(%d) = %v, want it taken", serial, err)
		}
	}
	for _, serial := range []int64{0, -1, 4294967296} {
		if err := CheckSerial(serial); err == nil {
			t.Errorf("CheckSerial(%d) was taken, want it refused", serial)
		}
	}
}

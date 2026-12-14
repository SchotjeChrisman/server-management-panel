package mailrules

import "testing"

// checkEach runs one rule over the values it must take and the values it must refuse.
func checkEach(t *testing.T, rule string, check func(string) error, taken, refused []string) {
	t.Helper()
	for _, value := range taken {
		if err := check(value); err != nil {
			t.Errorf("%s(%q) = %v, want it taken", rule, value, err)
		}
	}
	for _, value := range refused {
		if err := check(value); err == nil {
			t.Errorf("%s(%q) was taken, want it refused", rule, value)
		}
	}
}

// typedCase is what a person typed and what the form stores; nothing stored means refused.
type typedCase struct {
	typed  string
	stored string
}

func checkTyped(t *testing.T, rule string, typed func(string) (string, error), cases []typedCase) {
	t.Helper()
	for _, test := range cases {
		stored, err := typed(test.typed)
		if taken := err == nil; stored != test.stored || taken != (test.stored != "") {
			t.Errorf("%s(%q) = %q, %v; want %q", rule, test.typed, stored, err, test.stored)
		}
	}
}

func TestCaps(t *testing.T) {
	caps := []struct {
		name string
		cap  int
		want int
	}{
		{"mailboxes per domain", MaxMailboxesPerDomain, 500},
		{"forwarders per domain", MaxForwardersPerDomain, 500},
		{"autoresponders per domain", MaxAutorespondersPerDomain, 500},
		{"blocks per domain", MaxBlocksPerDomain, 200},
		{"addresses of a destination", MaxDestinationAddresses, 10},
		{"mailbox size in MB", MaxMailboxMB, 1000000},
		{"message size in KB", MaxMessageKB, 51200},
	}
	for _, test := range caps {
		if test.cap != test.want {
			t.Errorf("cap on %s = %d, want %d", test.name, test.cap, test.want)
		}
	}
}

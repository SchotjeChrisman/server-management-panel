package mailrules

import "testing"

// eximSigns are what the plan names as meaning something in the files Exim reads: no name,
// address, destination or block that passes its rule holds one, wherever it stands.
var eximSigns = []string{
	":", "|", "/", `\`, "$", "{", "}", `"`, ",", ";", "*", "!", "^", " ",
	"\x00", "\t", "\n", "\r", "\x1b", "\x7f", "\u0085",
	"${run{/bin/id}}", ":include:", ":fail:",
}

// patternSigns are what means something in a pattern; a word block holds none of them.
var patternSigns = []string{".", "(", ")", "[", "]", "?", "+", "|", `\`, "^", "$", "*", "{", "}"}

// withSignAtEveryPlace returns the value with the sign put in before each of its bytes and after
// the last.
func withSignAtEveryPlace(value, sign string) []string {
	var values []string
	for place := 0; place <= len(value); place++ {
		values = append(values, value[:place]+sign+value[place:])
	}
	return values
}

func TestNoRuleTakesASignOfExim(t *testing.T) {
	rules := []struct {
		name  string
		check func(string) error
		// valid is a value the rule takes, with every kind of character the rule lets in.
		valid string
		// separator is the one sign the rule lets in, between the parts of a value, so it is
		// not tried. Every part of a destination holds "@", so a comma put anywhere is refused.
		separator string
	}{
		{"CheckName", CheckName, "a.b_c-1", ""},
		{"CheckOutsideAddress", CheckOutsideAddress, "Jo.b_c+d-e=f@mail-1.example.com", ""},
		{"CheckDestination", CheckDestination, "jo@example.com,info@other.example", ""},
		{"CheckCatchAll", CheckCatchAll, "jo@example.com", ""},
		{"CheckBlockedAddress", CheckBlockedAddress, "jo.b_c+d-e=f@example.com", ""},
		{"CheckBlockedDomain", CheckBlockedDomain, "mail-1.example.com", ""},
		{"CheckBlockedWord", CheckBlockedWord, "cheap pills-2", " "},
	}
	for _, rule := range rules {
		if err := rule.check(rule.valid); err != nil {
			t.Fatalf("%s(%q) = %v, want the valid value taken", rule.name, rule.valid, err)
		}
		for _, sign := range eximSigns {
			if sign == rule.separator {
				continue
			}
			for _, value := range withSignAtEveryPlace(rule.valid, sign) {
				if rule.check(value) == nil {
					t.Errorf("%s(%q) was taken", rule.name, value)
				}
			}
		}
	}
}

func TestNoWordBlockTakesASignOfAPattern(t *testing.T) {
	for _, sign := range patternSigns {
		for _, value := range withSignAtEveryPlace("cheap pills-2", sign) {
			if CheckBlockedWord(value) == nil {
				t.Errorf("CheckBlockedWord(%q) was taken", value)
			}
		}
	}
}

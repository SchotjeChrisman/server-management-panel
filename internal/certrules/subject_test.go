package certrules

import (
	"strings"
	"testing"
)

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

func TestCheckCountry(t *testing.T) {
	checkEach(t, "CheckCountry", CheckCountry,
		[]string{"NL", "AA", "ZZ"},
		[]string{"", "N", "NLD", "nl", "Nl", "N1", "N ", " N", "ÑL", "N\n", "@A", "[A"})
}

func TestTypedCountry(t *testing.T) {
	tests := []struct{ typed, want string }{
		{"nl", "NL"},
		{"Nl", "NL"},
		{"NL", "NL"},
		{"ñl", ""},
		{"n", ""},
	}
	for _, test := range tests {
		country, err := TypedCountry(test.typed)
		if country != test.want || (err == nil) != (test.want != "") {
			t.Errorf("TypedCountry(%q) = %q, %v; want %q", test.typed, country, err, test.want)
		}
	}
}

func TestCheckSubjectText(t *testing.T) {
	checkEach(t, "CheckSubjectText", CheckSubjectText,
		[]string{"A", "Noord-Holland", " Example BV ", strings.Repeat("a", 64), strings.Repeat("é", 32), "Ünïcode & <signs> \"quoted\" ${x}"},
		[]string{"", " ", "   ", strings.Repeat("a", 65), strings.Repeat("é", 33), strings.Repeat("a", 63) + "é", "a\tb", "a\nb", "a\rb", "a\x00b", "a\u0085b", "\xff"})
}

func TestCheckDivision(t *testing.T) {
	checkEach(t, "CheckDivision", CheckDivision,
		[]string{"", "Administration", strings.Repeat("a", 64)},
		[]string{" ", strings.Repeat("a", 65), strings.Repeat("é", 33), "a\nb"})
}

func TestCheckCommonName(t *testing.T) {
	long := strings.Repeat("a", 51) + ".example.com" // 63 bytes
	tooLong := strings.Repeat("a", 53) + ".example.com"
	names := append([]string{long, tooLong}, theDomainNames...)
	check := func(name string) error { return CheckCommonName(name, names) }
	checkEach(t, "CheckCommonName", check,
		[]string{"example.com", "www.example.com", "shop.example.com", long},
		[]string{"", "example.org", "WWW.example.com", "*.example.com", "www.example.com ", tooLong})
}

func validSubject() Subject {
	return Subject{
		Country:    "NL",
		State:      "Noord-Holland",
		City:       "Amsterdam",
		Company:    "Example BV",
		Division:   "Administration",
		CommonName: "www.example.com",
		Email:      "anna@example.com",
	}
}

func TestSubjectCheck(t *testing.T) {
	if err := validSubject().Check(theDomainNames); err != nil {
		t.Fatalf("the drawn subject: %v", err)
	}
	withoutDivision := validSubject()
	withoutDivision.Division = ""
	if err := withoutDivision.Check(theDomainNames); err != nil {
		t.Errorf("without a division: %v", err)
	}

	tests := []struct {
		label  string
		change func(*Subject)
	}{
		{"2-letter country code", func(subject *Subject) { subject.Country = "nl" }},
		{"State / province", func(subject *Subject) { subject.State = "" }},
		{"City", func(subject *Subject) { subject.City = "a\nb" }},
		{"Company", func(subject *Subject) { subject.Company = strings.Repeat("a", 65) }},
		{"Company division", func(subject *Subject) { subject.Division = " " }},
		{"Common name", func(subject *Subject) { subject.CommonName = "www.example.org" }},
		{"E-mail", func(subject *Subject) { subject.Email = "anna" }},
	}
	for _, test := range tests {
		subject := validSubject()
		test.change(&subject)
		err := subject.Check(theDomainNames)
		if err == nil || !strings.HasPrefix(err.Error(), test.label+": ") {
			t.Errorf("a wrong %s: %v, want it refused under its label", test.label, err)
		}
	}
}

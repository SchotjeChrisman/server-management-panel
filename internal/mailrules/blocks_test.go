package mailrules

import (
	"strings"
	"testing"
)

func TestCheckBlockedAddress(t *testing.T) {
	taken := []string{"spam@example.com", "jo.smith+x@example.com"}
	refused := []string{"Spam@example.com", "spam@Example.com", "spam", "spam@example", "*@example.com"}
	checkEach(t, "CheckBlockedAddress", CheckBlockedAddress, taken, refused)
}

func TestCheckBlockedDomain(t *testing.T) {
	taken := []string{"example.com", "mail.example.com", strings.Repeat("d", 63) + ".com"}
	refused := []string{"", "com", "Example.com", "*.example.com", "@example.com", "example.com.", "203.0.113.10"}
	checkEach(t, "CheckBlockedDomain", CheckBlockedDomain, taken, refused)
}

func TestCheckBlockedWord(t *testing.T) {
	taken := []string{
		"ab",
		"viagra",
		"cheap pills",
		"buy now 2-for-1",
		"--",
		strings.Repeat("w", 40),
		strings.Repeat("ab ", 13) + "a",
	}
	refused := []string{
		"",
		"a",
		strings.Repeat("w", 41),
		" ab",
		"ab ",
		"cheap  pills",
		"cheap\tpills",
		"cheap\npills",
		"Viagra",
		"v.agra",
		"v|agra",
		"v(agra)",
		"v*",
		"v?",
		"v+",
		"[v]",
		`v\b`,
		"^v$",
		"vïagra",
	}
	checkEach(t, "CheckBlockedWord", CheckBlockedWord, taken, refused)
}

func TestCheckSizeBlock(t *testing.T) {
	for _, taken := range []int{1, 10, 51200} {
		if err := CheckSizeBlock(taken); err != nil {
			t.Errorf("CheckSizeBlock(%d) = %v", taken, err)
		}
	}
	for _, refused := range []int{-1, 0, 51201} {
		if CheckSizeBlock(refused) == nil {
			t.Errorf("CheckSizeBlock(%d) was taken", refused)
		}
	}
}

func TestTypedBlock(t *testing.T) {
	tests := []struct {
		kind  BlockKind
		typed string
		want  Block
		taken bool
	}{
		{BlockAddress, "Spam@Example.COM", Block{BlockAddress, "spam@example.com"}, true},
		{BlockDomain, "Example.COM", Block{BlockDomain, "example.com"}, true},
		{BlockWord, "Cheap PILLS", Block{BlockWord, "cheap pills"}, true},
		{BlockSize, "10", Block{BlockSize, "10"}, true},
		{BlockSize, "51200", Block{BlockSize, "51200"}, true},

		{BlockAddress, "example.com", Block{}, false},
		{BlockDomain, "spam@example.com", Block{}, false},
		{BlockWord, "x", Block{}, false},
		{BlockSize, "0", Block{}, false},
		{BlockSize, "010", Block{}, false},
		{BlockSize, "51201", Block{}, false},
		{BlockSize, "10 KB", Block{}, false},
		{"", "spam@example.com", Block{}, false},
		{"pattern", "spam", Block{}, false},
	}
	for _, test := range tests {
		block, err := TypedBlock(test.kind, test.typed)
		if taken := err == nil; block != test.want || taken != test.taken {
			t.Errorf("TypedBlock(%q, %q) = %v, %v; want %v, taken %v", test.kind, test.typed, block, err, test.want, test.taken)
		}
	}
}

func TestCheckNewBlock(t *testing.T) {
	existing := []Block{
		{BlockAddress, "spam@example.com"},
		{BlockWord, "example.com"},
		{BlockSize, "100"},
	}
	tests := []struct {
		added Block
		want  error
	}{
		{Block{BlockAddress, "other@example.com"}, nil},
		{Block{BlockDomain, "example.com"}, nil},
		{Block{BlockAddress, "spam@example.com"}, errBlockedAlready},
		{Block{BlockSize, "100"}, errBlockedAlready},
		{Block{BlockSize, "200"}, errSecondSizeBlock},
	}
	for _, test := range tests {
		if err := CheckNewBlock(existing, test.added); err != test.want {
			t.Errorf("CheckNewBlock(%v) = %v, want %v", test.added, err, test.want)
		}
	}
	if err := CheckNewBlock(nil, Block{BlockSize, "100"}); err != nil {
		t.Errorf("the first size block: %v", err)
	}
}

func TestAdultWords(t *testing.T) {
	if len(AdultWords) == 0 || len(AdultWords) > 30 {
		t.Errorf("the adult filter has %d words, want 1 to 30", len(AdultWords))
	}
	seen := map[string]bool{}
	for _, word := range AdultWords {
		if err := CheckBlockedWord(word); err != nil {
			t.Errorf("adult word %q breaks the word rule: %v", word, err)
		}
		if seen[word] {
			t.Errorf("adult word %q stands twice", word)
		}
		seen[word] = true
	}
	if !seen["xxx"] {
		t.Error(`the adult filter lacks "xxx", the plan's tried case`)
	}
}

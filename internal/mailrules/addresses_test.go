package mailrules

import (
	"strings"
	"testing"
)

func TestCheckOutsideAddress(t *testing.T) {
	label63 := strings.Repeat("h", 63)
	host189 := label63 + "." + label63 + "." + strings.Repeat("h", 57) + ".com"
	taken := []string{
		"a@example.com",
		"0@example.com",
		"Jo.Smith@example.com",
		"jo+news@example.com",
		"bounce=x_y-z@example.com",
		"jo_@example.com",
		"jo-@example.com",
		"jo=@example.com",
		"jo+@example.com",
		"a@b.c",
		"info@mail.xn--bcher-kva.example",
		strings.Repeat("l", 64) + "@example.com",
		strings.Repeat("l", 64) + "@" + host189,
	}
	refused := []string{
		"",
		"example.com",
		"@example.com",
		"jo@",
		"jo@@example.com",
		"jo@ex@ample.com",
		strings.Repeat("l", 65) + "@example.com",
		strings.Repeat("l", 64) + "@" + host189 + "h",
		".jo@example.com",
		"_jo@example.com",
		"+jo@example.com",
		"-jo@example.com",
		"=jo@example.com",
		"jo.@example.com",
		"jo..smith@example.com",
		"jo@Example.com",
		"jo@example.COM",
		"jo@example",
		"jo@localhost",
		"jo@203.0.113.10",
		"jo@[203.0.113.10]",
		"jo@example.com.",
		"jo@-example.com",
		"jo@exa_mple.com",
		`"jo smith"@example.com`,
		"jo%smith@example.com",
		"jo&smith@example.com",
		"jo'smith@example.com",
		"jo#smith@example.com",
		"jo?smith@example.com",
		"jo~smith@example.com",
		"jö@example.com",
		"jo@exämple.com",
		"jo\xff@example.com",
	}
	checkEach(t, "CheckOutsideAddress", CheckOutsideAddress, taken, refused)
}

func TestTypedOutsideAddress(t *testing.T) {
	checkTyped(t, "TypedOutsideAddress", TypedOutsideAddress, []typedCase{
		{"jo@example.com", "jo@example.com"},
		{"Jo.Smith@Example.COM", "Jo.Smith@example.com"},
		{"JO@EXAMPLE.COM", "JO@example.com"},
		{"jo@exKample.com", ""},
		{"jo", ""},
		{"jo@Ex@ample.com", ""},
	})
}

func TestCheckDestination(t *testing.T) {
	ten := make([]string, 10)
	for index := range ten {
		ten[index] = string(rune('a'+index)) + "@example.com"
	}
	taken := []string{
		":fail:",
		":blackhole:",
		"jo@example.com",
		"jo@example.com,Jo@example.com",
		"jo@example.com,info@other.example",
		strings.Join(ten, ","),
	}
	refused := []string{
		"",
		":FAIL:",
		":fail: No such person here",
		":fail:,jo@example.com",
		"jo@example.com,:blackhole:",
		":defer:",
		":include:/etc/passwd",
		"|/bin/touch /tmp/x",
		"/home/alice/file",
		"jo@example.com,",
		",jo@example.com",
		"jo@example.com,,info@example.com",
		"jo@example.com, info@example.com",
		"jo@example.com info@example.com",
		"jo@example.com;info@example.com",
		"jo@example.com,jo@example.com",
		"jo@example.com,Jo@Example.com",
		strings.Join(ten, ",") + ",k@example.com",
	}
	checkEach(t, "CheckDestination", CheckDestination, taken, refused)
}

func TestCheckDestinationNamesTheRepeatedAddress(t *testing.T) {
	err := CheckDestination("jo@example.com,info@example.com,jo@example.com")
	if err == nil || err.Error() != "jo@example.com is named twice." {
		t.Errorf("CheckDestination = %v, want the repeated address named", err)
	}
}

func TestTypedDestination(t *testing.T) {
	checkTyped(t, "TypedDestination", TypedDestination, []typedCase{
		{":fail:", ":fail:"},
		{":blackhole:", ":blackhole:"},
		{"Jo@Example.com,Info@OTHER.example", "Jo@example.com,Info@other.example"},
		{"jo@example.com,jo@EXAMPLE.com", ""},
		{":Fail:", ""},
	})
}

func TestCheckCatchAll(t *testing.T) {
	taken := []string{"", ":blackhole:", "jo@example.com", "Jo@other.example"}
	refused := []string{":fail:", " ", "jo@Example.com", "jo@example.com,info@example.com", ":blackhole: "}
	checkEach(t, "CheckCatchAll", CheckCatchAll, taken, refused)
}

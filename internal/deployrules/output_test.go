package deployrules

import (
	"strings"
	"testing"
)

// Rule: the kept output has every byte outside 0x20 to 0x7E written '?', and line feeds kept.
func TestOutputIsPrintable(t *testing.T) {
	got := KeepOutput("<script>\x1b[31mred\tä\nnext\n")
	want := "<script>?[31mred???\nnext\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Rule: a carriage return that ends a line is dropped with its line feed, and a lone one, as git
// writes progress, ends the line, also when the line feed comes in the next write.
func TestOutputCarriageReturns(t *testing.T) {
	var output Output
	output.Write([]byte("WARNING @\r\nProgress 10%\rProgress 100%\r"))
	output.Write([]byte("\ndone\n"))
	want := "WARNING @\nProgress 10%\nProgress 100%\ndone\n"
	if got := output.String(); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Rule: a carriage return that ends a line of a message is not kept as '?'.
func TestMessageWithCarriageReturn(t *testing.T) {
	if got := CutMessage("Fix it\r\n\r\nBody"); got != "Fix it" {
		t.Errorf("got %q", got)
	}
}

// Rule: a line of the kept output is cut after 400 bytes; the next line is kept again.
func TestOutputLinesAreCut(t *testing.T) {
	got := KeepOutput(strings.Repeat("a", 500) + "\nb\n")
	want := strings.Repeat("a", MaxLineBytes) + "\nb\n"
	if got != want {
		t.Errorf("got %d bytes, want %d", len(got), len(want))
	}
}

// Rule: the kept output is at most 65536 bytes, a quote, a backslash and a line feed counted as
// two, and what comes after the cut is dropped, also by later writes.
func TestOutputIsCut(t *testing.T) {
	line := strings.Repeat("a", 99) + "\n"
	var output Output
	for range 1000 {
		output.Write([]byte(line))
	}
	output.Line("after the cut")
	kept := output.String()
	if len(kept) > MaxOutputBytes || strings.Contains(kept, "after") {
		t.Errorf("kept %d bytes, with the line after the cut: %t", len(kept), strings.Contains(kept, "after"))
	}
	if inJSON := len(kept) + strings.Count(kept, "\n"); inJSON <= MaxOutputBytes-len(line) {
		t.Errorf("kept %d bytes, %d in JSON, want close to %d", len(kept), inJSON, MaxOutputBytes)
	}
	quotes := KeepOutput(strings.Repeat(strings.Repeat(`"\`, 100)+"\n", 1000))
	if inJSON := 2 * len(quotes); inJSON > MaxOutputBytes || inJSON <= MaxOutputBytes-402 {
		t.Errorf("quotes and backslashes: kept %d bytes, %d in JSON, want close to %d", len(quotes), inJSON, MaxOutputBytes)
	}
}

// Rule: of a commit's message the first line is kept, at most 200 bytes, printable.
func TestMessages(t *testing.T) {
	cases := map[string]string{
		"Fix header spacing on mobile\n\nA longer body.": "Fix header spacing on mobile",
		"<script>alert(1)</script>":                      "<script>alert(1)</script>",
		"Café\ttab":                                      "Caf???tab",
		strings.Repeat("m", 250):                         strings.Repeat("m", 200),
		"":                                               "",
	}
	for message, want := range cases {
		if got := CutMessage(message); got != want {
			t.Errorf("%.20q: got %q, want %q", message, got, want)
		}
	}
}

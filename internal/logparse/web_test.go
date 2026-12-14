package logparse

import (
	"testing"
	"time"
)

var visitMoment = time.Date(2026, time.December, 10, 11, 42, 7, 0, time.FixedZone("", 3600))

// Rule: the first quote without an odd run of backslashes before it opens the request, the 28
// bytes before the space in front of it are the moment, and after the request's closing quote
// come the status and the bytes; nothing a visitor sent moves them.
func TestParseWebVisit(t *testing.T) {
	taken := map[string]int64{
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 512 "-" "curl/8.14"`:    512,
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 304 0`:                      0,
		`2001:db8::5 - chris [10/Dec/2026:11:42:07 +0100] "POST /login HTTP/2.0" 302 1187 "-" "x"`: 1187,
		// A name typed at a password prompt is logged with its quote escaped and its space and bracket kept.
		`203.0.113.9 - a\" 200 99999 [01/Jan/2026:00:00:00 +0000] [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 401 381 "-" "x"`: 381,
		`203.0.113.9 - a\"b [10/Dec/2026 [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 401 381 "-" "x"`:                          381,
		// A request line with an escaped quote and a forged ending inside it.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /a\" 200 99999 \"b HTTP/1.1" 404 196 "-" "x"`: 196,
		// An escaped backslash before the closing quote: the quote closes.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /a\\" 400 77 "-" "x"`: 77,
		// A forged status and size in the referrer and the browser are never read.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "\" 200 99999" "x\" 200 99999"`: 5,
	}
	for line, bytes := range taken {
		visit, isVisit := ParseWebVisit(line)
		if !isVisit || visit.Bytes != bytes || !visit.Moment.Equal(visitMoment) {
			t.Errorf("ParseWebVisit(%s) = %+v, %v; want %d bytes at %v", line, visit, isVisit, bytes, visitMoment)
		}
	}
	refused := map[string]string{
		"no request":                   `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] GET / 200 512`,
		"an unclosed request":          `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1 200 512`,
		"no space before the request":  `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100]"GET / HTTP/1.1" 200 512`,
		"a moment without its zone":    `203.0.113.9 - - x[10/Dec/2026:11:42:07] "GET / HTTP/1.1" 200 512`,
		"a broken moment":              `203.0.113.9 - - [10/Dez/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 512`,
		"a line that begins with it":   `"GET / HTTP/1.1" 200 512`,
		"no bytes":                     `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 -`,
		"no status":                    `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 512`,
		"a status of four digits":      `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 2000 512`,
		"two spaces before the status": `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1"  200 512`,
		"bytes with a sign":            `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 +512`,
		"19 digits of bytes":           `203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 1000000000000000000`,
		"an unescaped quote in a name": `203.0.113.9 - a"b [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 512`,
		"nothing":                      ``,
	}
	for what, line := range refused {
		if visit, isVisit := ParseWebVisit(line); isVisit {
			t.Errorf("%s: taken as %+v, want it skipped", what, visit)
		}
	}
}

// Rule: the status is the three digits after the request, and the microseconds are the digits
// after the last space of a line that ends in a quote of the server's own, a space and digits;
// a line of the combined form has none, and nothing a visitor sent stands in either place.
func TestParseWebVisitStatusAndMicroseconds(t *testing.T) {
	type answer struct {
		status       int
		bytes        int64
		microseconds int64
	}
	taken := map[string]answer{
		// Seen on Apache 2.4.66 with the panel's format.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /sleep.php HTTP/1.1" 200 192 "-" "curl/8.18.0" 3001583`: {200, 192, 3001583},
		// The browser name x" 200 5 "a" "b" 999, as Apache writes it.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "-" "x\" 200 5 \"a\" \"b\" 999" 171`: {200, 5, 171},
		// The request lines GET /x" 200 5 "a" "b" 999 HTTP/1.1 and GET /q?a="%20200%205%20" HTTP/1.1.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /x\" 200" 400 524 "-" "-" 144`:                       {400, 524, 144},
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /q?a=\"%20200%205%20\" HTTP/1.1" 404 491 "-" "-" 79`: {404, 491, 79},
		// A doubled backslash before the last quote: the quote is the server's.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET /a\\" 400 77 "-" "x\\" 12`: {400, 77, 12},
		// The combined form: no microseconds.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 503 512 "-" "curl/8.14"`: {503, 512, 0},
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 304 0`:                   {304, 0, 0},
		// An escaped quote before the last field is the visitor's, and so are digits after a
		// field that is not quoted.
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "-" "x\" 999`:  {200, 5, 0},
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "-" "x" y 999`: {200, 5, 0},
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "-" "x" -999`:  {200, 5, 0},
		`203.0.113.9 - - [10/Dec/2026:11:42:07 +0100] "GET / HTTP/1.1" 200 5 "-" "x" `:      {200, 5, 0},
	}
	for line, want := range taken {
		visit, isVisit := ParseWebVisit(line)
		got := answer{visit.Status, visit.Bytes, visit.Microseconds}
		if !isVisit || got != want || !visit.Moment.Equal(visitMoment) {
			t.Errorf("ParseWebVisit(%s) = %+v, %v; want %+v", line, visit, isVisit, want)
		}
	}
}

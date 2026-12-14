package mailserver

import (
	"bytes"
	"io"
	"mime"
	"mime/quotedprintable"
	"net/mail"
	"strings"
	"testing"
)

func TestMessageParsesBackToWhatWentIn(t *testing.T) {
	tests := []struct {
		name, subject, text string
	}{
		{"ascii", "Reset your password", "Open this link:\nhttps://server.example.net:2222/reset-password/abc\n"},
		{"not ascii", "Grüße – nouvelle tâche ✓", "Größe: 5 MB\nÇa marche.\n= is a sign of its own\n"},
		{"long line", strings.Repeat("Subject ", 24) + "Subject", strings.Repeat("word ", 400)},
		{"long not ascii", strings.Repeat("ü", 100), strings.Repeat("ü", 8192)},
		{"carriage return", "Text with a CR", "first\r\nsecond\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			content := Message(hostname, "anna@elsewhere.example", test.subject, test.text)
			if bytes.Contains(content, []byte("\r")) {
				t.Error("the message holds a CR; its lines end in a line feed alone")
			}
			message, err := mail.ReadMessage(bytes.NewReader(content))
			if err != nil {
				t.Fatal(err)
			}
			from, err := mail.ParseAddress(message.Header.Get("From"))
			if err != nil || from.Name != "Server Panel" || from.Address != "noreply@"+hostname {
				t.Errorf("From is %+v, %v", from, err)
			}
			if to := message.Header.Get("To"); to != "anna@elsewhere.example" {
				t.Errorf("To is %q", to)
			}
			subject, err := new(mime.WordDecoder).DecodeHeader(message.Header.Get("Subject"))
			if err != nil || subject != test.subject {
				t.Errorf("the subject reads back as %q, %v; want %q", subject, err, test.subject)
			}
			wantHeaders := map[string]string{
				"Auto-Submitted":            "auto-generated",
				"Mime-Version":              "1.0",
				"Content-Type":              "text/plain; charset=utf-8",
				"Content-Transfer-Encoding": "quoted-printable",
			}
			for name, want := range wantHeaders {
				if got := message.Header.Get(name); got != want {
					t.Errorf("%s is %q, want %q", name, got, want)
				}
			}
			body, err := io.ReadAll(quotedprintable.NewReader(message.Body))
			wantText := strings.ReplaceAll(test.text, "\r\n", "\n")
			// The reader gives back the line ends the decoder of a mail program would.
			if text := strings.ReplaceAll(string(body), "\r\n", "\n"); err != nil || text != wantText {
				t.Errorf("the text reads back as %q, %v; want %q", text, err, wantText)
			}
		})
	}
}

func TestMessageWritesAnAsciiSubjectAsItIs(t *testing.T) {
	content := string(Message(hostname, "anna@elsewhere.example", "Reset your password", "Text\n"))
	if !strings.Contains(content, "\nSubject: Reset your password\n") {
		t.Errorf("the message is\n%s\nwant the subject as it is", content)
	}
}

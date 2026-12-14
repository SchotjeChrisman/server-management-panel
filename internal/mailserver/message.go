package mailserver

import (
	"bytes"
	"fmt"
	"mime"
	"mime/quotedprintable"
)

// SenderLocalPart is the local part of the address the panel's own mail comes from, at the
// hostname.
const SenderLocalPart = "noreply"

// Message returns the whole message of send_mail, plain text from the panel to one receiver. The
// subject and the text must have passed their rules, the receiver the outside address rule.
func Message(hostname, to, subject, text string) []byte {
	var message bytes.Buffer
	fmt.Fprintf(&message, "From: Server Panel <%s@%s>\n", SenderLocalPart, hostname)
	fmt.Fprintf(&message, "To: %s\n", to)
	fmt.Fprintf(&message, "Subject: %s\n", mime.QEncoding.Encode("utf-8", subject))
	message.WriteString("Auto-Submitted: auto-generated\n")
	message.WriteString("MIME-Version: 1.0\n")
	message.WriteString("Content-Type: text/plain; charset=utf-8\n")
	message.WriteString("Content-Transfer-Encoding: quoted-printable\n")
	message.WriteString(lineEnd)
	message.Write(quotedPrintable(text))
	return message.Bytes()
}

// quotedPrintable encodes the text with a line feed at the end of every line, as the headers
// have it: Exim reads a message on its standard input that way, as every sendmail caller writes
// it. The encoder ends every line it writes with CR LF, also where the text has a CR of its own,
// and writes no CR anywhere else.
func quotedPrintable(text string) []byte {
	var encoded bytes.Buffer
	writer := quotedprintable.NewWriter(&encoded)
	// A bytes.Buffer takes every write.
	writer.Write([]byte(text))
	writer.Close()
	return bytes.ReplaceAll(encoded.Bytes(), []byte("\r\n"), []byte(lineEnd))
}

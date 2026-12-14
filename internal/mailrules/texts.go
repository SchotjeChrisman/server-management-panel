package mailrules

import (
	"fmt"

	"serverpanel/internal/plaintext"
)

// The lengths of this milestone's texts are counted in bytes. A rule's MaxLength in characters is
// the same number, so a text within the bytes is within the characters too.
var (
	replyTextRule   = plaintext.Rule{MinLength: 1, MaxLength: 4096, SeveralLines: true}
	subjectRule     = plaintext.Rule{MinLength: 1, MaxLength: 200}
	messageTextRule = plaintext.Rule{MinLength: 1, MaxLength: 16384, SeveralLines: true}
)

// CheckReplyText is the rule of an autoresponder's or vacation message's text: 1 to 4096 bytes by
// the text rule, line feeds allowed. It returns the text as it is to be stored.
func CheckReplyText(typed string) (string, error) {
	return checkWithinBytes(replyTextRule, typed)
}

// CheckSubject is the rule of the subject of mail the panel sends: 1 to 200 bytes on one line.
func CheckSubject(subject string) error {
	_, err := checkWithinBytes(subjectRule, subject)
	return err
}

// CheckMessageText is the rule of the text of mail the panel sends: 1 to 16384 bytes by the text
// rule.
func CheckMessageText(text string) error {
	_, err := checkWithinBytes(messageTextRule, text)
	return err
}

func checkWithinBytes(rule plaintext.Rule, typed string) (string, error) {
	stored, err := rule.Check(typed)
	if err != nil {
		return "", err
	}
	if len(stored) > rule.MaxLength {
		return "", fmt.Errorf("Use at most %d bytes; a letter such as é takes two.", rule.MaxLength)
	}
	return stored, nil
}

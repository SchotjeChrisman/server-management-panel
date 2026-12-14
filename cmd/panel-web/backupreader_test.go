package main

import (
	"testing"

	"serverpanel/internal/mail"
	"serverpanel/internal/mailrules"
)

// Rule: a mailbox in a backup's manifest holds what Create mail account takes, so a restore
// creates it again; a mailbox without a size limit included.
func TestAMailboxInTheManifestIsWhatTheFormTakes(t *testing.T) {
	for _, sizeMB := range []int{0, 5} {
		size := manifestMailbox(mail.Mailbox{Name: "info", SizeMB: sizeMB}).Size
		if _, err := mailrules.ParseMailboxSize(size); err != nil {
			t.Errorf("a mailbox of %d MB is written as %q, which the form refuses: %v", sizeMB, size, err)
		}
	}
}

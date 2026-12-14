package mailserver

import (
	"strconv"
	"strings"

	"serverpanel/internal/rootapi"
)

// HeldAccount is an account held from sending for the rest of the day. Exim's held file names it
// twice: by its username, which a signed-in mailbox of the account is looked up by, and by the uid
// its scripts hand mail to Exim with.
type HeldAccount struct {
	Uid      uint32
	Username string
}

const (
	heldData  = ": held"
	uidPrefix = "uid"
)

// HeldFile returns Exim's held file with two lines per account, in the order given.
func HeldFile(accounts []HeldAccount) []byte {
	return joinLines(accounts, func(account HeldAccount) string {
		return account.Username + heldData + lineEnd + uidPrefix + strconv.FormatUint(uint64(account.Uid), 10) + heldData + lineEnd
	})
}

// ParseHeld reads a file HeldFile wrote, with no uid and no username twice.
func ParseHeld(content []byte) ([]HeldAccount, error) {
	texts, err := splitLines(content)
	if err != nil || len(texts)%2 != 0 {
		return nil, errNotAsWritten
	}
	var accounts []HeldAccount
	isUidListed, isUsernameListed := map[uint32]bool{}, map[string]bool{}
	for index := 0; index < len(texts); index += 2 {
		username, isNameLine := strings.CutSuffix(texts[index], heldData)
		uidText, isUidLine := strings.CutSuffix(strings.TrimPrefix(texts[index+1], uidPrefix), heldData)
		uid, err := parseNumber(uidText, 32)
		if !isNameLine || !isUidLine || !strings.HasPrefix(texts[index+1], uidPrefix) || err != nil || rootapi.ValidUsername(username) != nil {
			return nil, errNotAsWritten
		}
		account := HeldAccount{Uid: uint32(uid), Username: username}
		if isUidListed[account.Uid] || isUsernameListed[account.Username] {
			return nil, errNotAsWritten
		}
		isUidListed[account.Uid], isUsernameListed[account.Username] = true, true
		accounts = append(accounts, account)
	}
	return accounts, nil
}

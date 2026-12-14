package welcome

import (
	"strings"

	"serverpanel/internal/accounts"
)

const (
	// passwordNotShown stands where the password would: the panel keeps no readable password.
	passwordNotShown = "(not shown)"
	// panelWithoutAddress stands where the panel's address would while it has no hostname.
	panelWithoutAddress = "the panel"
	unlimited           = "unlimited"
)

// For returns the text for one new account: every word between bars the panel knows becomes
// that account's detail. panelAddress is where the account signs in, such as
// "https://panel.example.com:2222"; empty: the panel has no hostname yet.
//
// The text is read once from its start to its end, so a detail that itself holds a word between
// bars stays as it is. A word between bars the panel does not know stays as typed.
func (text Text) For(account accounts.Account, panelAddress string) Text {
	if panelAddress == "" {
		panelAddress = panelWithoutAddress
	}
	limits := account.Limits
	words := strings.NewReplacer(
		"|username|", account.Username,
		"|email|", account.Email,
		"|package|", account.PackageName,
		"|bandwidth|", limitText(limits.BandwidthMB),
		"|quota|", limitText(limits.DiskSpaceMB),
		"|vdomains|", limitText(limits.Domains),
		"|nemails|", limitText(limits.EmailAccounts),
		"|ips|", limitText(limits.IPs),
		"|panel|", panelAddress,
		"|password|", passwordNotShown,
	)
	return Text{Subject: words.Replace(text.Subject), Message: words.Replace(text.Message)}
}

func limitText(limit accounts.Limit) string {
	if limit.Unlimited {
		return unlimited
	}
	return limit.String()
}

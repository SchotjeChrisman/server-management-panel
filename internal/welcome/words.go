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

// Details is what a welcome message can name beside the account itself.
type Details struct {
	// PanelAddress is where the account signs in, such as "https://panel.example.com:2222";
	// empty: the panel has no hostname yet.
	PanelAddress string
	// Domain is the domain the account was created with and IP the address its sites answer
	// on; both are empty for an admin, which is created without either.
	Domain string
	IP     string
}

// For returns the text for one new account: every word between bars the panel knows becomes
// that account's detail.
//
// The text is read once from its start to its end, so a detail that itself holds a word between
// bars stays as it is. A word between bars the panel does not know stays as typed.
func (text Text) For(account accounts.Account, details Details) Text {
	panelAddress := details.PanelAddress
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
		"|domain|", details.Domain,
		"|ip|", details.IP,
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

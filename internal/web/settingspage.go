package web

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/certificates"
	"serverpanel/internal/releaserules"
	"serverpanel/internal/settings"
	"serverpanel/internal/steps"
)

// This file holds Administrator settings: two cards, each a form that saves all of its fields
// or none. The settings and their rules are in the package settings; a field here carries the
// key of its setting as its name.

var adminSettingsPage = Link{Name: "Administrator settings", Path: "/admin/settings"}

// requestCertificatePath is where "Request a certificate now" posts to.
var requestCertificatePath = adminSettingsPage.Path + "/certificate"

func settingsCardPath(card settings.Card) string {
	return adminSettingsPage.Path + "/" + string(card)
}

// addSettingsRoutes registers the page. Any admin may save.
//
//	GET  /admin/settings                 both cards
//	POST /admin/settings/administrator   save the first card
//	POST /admin/settings/server          save the second card
//	POST /admin/settings/certificate     ask Let's Encrypt for the hostname's certificates now
func (site *site) addSettingsRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+adminSettingsPage.Path, site.at(accounts.LevelAdmin, site.showSettings))
	for _, card := range []settings.Card{settings.CardAdministrator, settings.CardServer} {
		mux.Handle("POST "+settingsCardPath(card), site.at(accounts.LevelAdmin, site.saveSettings(card)))
	}
	mux.Handle("POST "+requestCertificatePath, site.at(accounts.LevelAdmin, site.requestServerCertificate))
}

// AdminSettings is the data of the page "admin-settings".
type AdminSettings struct {
	// Unconfirmed warns that the hostname was changed and no admin has signed in under the new
	// name yet; no Title: nothing to warn of.
	Unconfirmed Alert
	// NoAddress warns of each of the server's own names that a zone here answers for without
	// an address.
	NoAddress []Alert
	Cards     []SettingsCard
}

// SettingsCard is the data of the template "settings-card": one card of settings, a form whose
// rows hold their fields beside each other.
type SettingsCard struct {
	Title  string
	Action string
	Error  string // a failure that belongs to no single field; empty: none
	Rows   [][]Field
	// Certificate stands under the first row; zero: the card has no such part.
	Certificate CertificateLines
}

// CertificateLines is the part of the server card about the server's certificate, under
// "Server's hostname": what it is, and the button that asks Let's Encrypt at once, which posts
// a form of its own to Path.
type CertificateLines struct {
	Lines []string
	Path  string
	// Error is why the button was refused; empty: it was not.
	Error string
}

// ErrorAlert turns the card's own error into the alert shown above its fields.
func (card SettingsCard) ErrorAlert() Alert {
	return Alert{Kind: Failure, Title: card.Error}
}

// shownSettings is where the fields of a card take what they show from: the stored settings,
// or what was typed into a card that was refused.
type shownSettings struct {
	text     func(key settings.Key) string
	isTicked func(key settings.Key) bool
}

func storedSettings(stored settings.Values) shownSettings {
	return shownSettings{text: stored.Text, isTicked: stored.IsOn}
}

// settingsOfForm returns the fields of a posted form by the key of their setting. The settings
// take those of the card that is saved and look at no other.
func settingsOfForm(r *http.Request) map[settings.Key]string {
	typed := make(map[settings.Key]string, len(r.PostForm))
	for name := range r.PostForm {
		typed[settings.Key(name)] = r.PostForm.Get(name)
	}
	return typed
}

func typedSettings(r *http.Request) shownSettings {
	return shownSettings{
		text:     func(key settings.Key) string { return r.PostFormValue(string(key)) },
		isTicked: func(key settings.Key) bool { return r.PostForm.Has(string(key)) },
	}
}

func (shown shownSettings) tick(key settings.Key, label string) []Field {
	return []Field{{Kind: Checkbox, Name: string(key), Label: label, Checked: shown.isTicked(key)}}
}

func (shown shownSettings) hostname(key settings.Key, label, help string) Field {
	return Field{Kind: Text, Name: string(key), Label: label, Value: shown.text(key), Help: help, Autocomplete: "off"}
}

func (shown shownSettings) number(key settings.Key, label string) Field {
	return Field{Kind: Text, Name: string(key), Label: label, Value: shown.text(key), Numeric: true, Required: true, Autocomplete: "off"}
}

// inSentence is a number inside a line of running text: the words before it and behind it.
func (shown shownSettings) inSentence(key settings.Key, before, after string) Field {
	return Field{Kind: Text, Name: string(key), Label: before, After: after, Value: shown.text(key), Required: true}
}

func sentence(inputs ...Field) []Field {
	return []Field{{Kind: Sentence, Inputs: inputs}}
}

// The helper lines of updating the panel automatically and of the release channel.
const (
	automaticPanelUpdatesHelp = "Once a day the panel checks GitHub Releases for a newer version of its channel and installs it."
	noReleaseKeyHelp          = "Does nothing while the panel holds no release key."
	releaseChannelHelp        = "Stable: tested versions only. Testing: alphas and betas too. Rolling: every change to main, for development."
)

// administratorCard is the first card. holdsReleaseKey says whether updating the panel
// automatically can do anything.
func administratorCard(shown shownSettings, holdsReleaseKey bool) SettingsCard {
	automatic := shown.tick(settings.UpdatePanelAutomatically, "Update the panel automatically")
	automatic[0].Help = automaticPanelUpdatesHelp
	if !holdsReleaseKey {
		automatic[0].Help = noReleaseKeyHelp
	}
	channel := Field{Kind: Select, Name: string(settings.ReleaseChannel), Label: "Release channel", Value: shown.text(settings.ReleaseChannel), Help: releaseChannelHelp}
	for _, value := range releaserules.Channels {
		channel.Options = append(channel.Options, Option{Value: value, Label: channelNames[value]})
	}
	return SettingsCard{
		Title:  "Administrator settings",
		Action: settingsCardPath(settings.CardAdministrator),
		Rows: [][]Field{
			shown.tick(settings.NotifyAdminsOfDownService, "Notify all admins through the message system when a service goes down"),
			shown.tick(settings.Overselling, "Overselling: allow resellers to sell more than they are allowed"),
			shown.tick(settings.SuspendResellerOverBandwidth, "Suspend a reseller and his users when the reseller goes over his bandwidth limit"),
			shown.tick(settings.ResellersBackUpUsers, "Allow a reseller to back up and restore his users"),
			automatic,
			sentence(channel),
			sentence(shown.inSentence(settings.BackupMaxDiskUsagePercent,
				"Allow users with less than", "% disk usage to create backups (0 is off, 100 is always)")),
		},
	}
}

// nameServersHelp says before saving what NS1 and NS2 do.
const nameServersHelp = "Name servers of new zones, for accounts without name servers of their own. A zone that exists keeps its NS records."

// hostnameHelp says before saving what a new hostname does.
const hostnameHelp = "The name the panel answers under. After a change the old name keeps answering until an admin has signed in under the new one."

func serverCard(shown shownSettings, certificate CertificateLines) SettingsCard {
	checkedEvery := Field{
		Kind: Select, Name: string(settings.PartitionCheckEvery), Label: "checked every", Value: shown.text(settings.PartitionCheckEvery),
		Options: []Option{
			{Value: settings.EveryHour, Label: "Hour"},
			{Value: settings.EveryDay, Label: "Day"},
			{Value: settings.EveryWeek, Label: "Week"},
		},
	}
	return SettingsCard{
		Title:  "Server settings",
		Action: settingsCardPath(settings.CardServer),
		Rows: [][]Field{
			{
				shown.hostname(settings.Hostname, "Server's hostname", hostnameHelp),
				shown.hostname(settings.NameServer1, "NS1", nameServersHelp),
				shown.hostname(settings.NameServer2, "NS2", ""),
			},
			{
				shown.number(settings.TimeoutSeconds, "Timeout (seconds)"),
				shown.number(settings.SessionTimeoutMinutes, "Session timeout (minutes)"),
				shown.number(settings.MaxUploadBytes, "Max file upload size (bytes)"),
				shown.number(settings.ApacheLogBackups, "Apache log backups to keep"),
			},
			shown.tick(settings.LostPasswordRecovery, "Automatic lost password recovery"),
			sentence(shown.inSentence(settings.FailedSignInsBeforeBlock, "Blacklist IPs after", "failed sign-in attempts")),
			shown.tick(settings.NeverBlockLoopback, "Prevent 127.0.0.1 from being blacklisted"),
			sentence(shown.inSentence(settings.PartitionWarningPercent, "Warn admins at", "% partition usage,"), checkedEvery),
		},
		Certificate: certificate,
	}
}

// certificateLines is what the server card says of the hostname's two pairs: the panel's, and the
// server's of mail, FTP and the default site when it says something else; after a failed try,
// when it was. refusal is why the button was refused, empty when it was not.
func (site *site) certificateLines(ctx context.Context, refusal string) (CertificateLines, error) {
	certificate, err := site.certificates.ServerCertificate(ctx)
	if err != nil {
		return CertificateLines{}, err
	}
	lines := CertificateLines{Path: requestCertificatePath, Error: refusal}
	if !certificate.IsKnown {
		return lines, nil
	}
	now := site.now()
	panel := pairSentence(certificate.Panel, certificate.Hostname, now)
	lines.Lines = []string{"Certificate: " + panel}
	if server := pairSentence(certificate.Server, certificate.Hostname, now); server != panel {
		lines.Lines = append(lines.Lines, "Mail, FTP and the default site: "+server)
	}
	if try := certificate.LastTry(); try.HasFailed {
		lines.Lines = append(lines.Lines, "Last try, "+momentText(try.Moment)+": Let's Encrypt did not issue the certificate; see Activity.")
	}
	return lines, nil
}

// pairSentence says where a pair for the hostname came from and what that means.
func pairSentence(pair certificates.ServerPair, hostname string, now time.Time) string {
	if pair.IsFromLetsEncrypt() {
		return "Let's Encrypt, ends " + dayWithDistance(time.Unix(pair.Facts.ValidUntilUnix, 0), now) + "."
	}
	const warned = "signed by this server, so browsers and mail programs warn. "
	if hostname == "" {
		return warned + "Let's Encrypt is asked once the server has a hostname that points at it."
	}
	return warned + "Let's Encrypt is asked once " + hostname + " points at this server."
}

// withError returns the card with the error under the field it names.
func (card SettingsCard) withError(fieldError *settings.FieldError) SettingsCard {
	underField := &accounts.FieldError{Field: string(fieldError.Field), Message: fieldError.Message}
	for _, row := range card.Rows {
		if showErrorUnder(row, underField) {
			return card
		}
	}
	card.Error = fieldError.Message
	return card
}

func (site *site) showSettings(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	certificate, err := site.certificateLines(r.Context(), "")
	if err != nil {
		fail(w, err)
		return
	}
	stored := storedSettings(site.settings.Current())
	site.showSettingsCards(w, r, actor, http.StatusOK, administratorCard(stored, site.panelUpdates.HoldsKey()), serverCard(stored, certificate))
}

func (site *site) showSettingsCards(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, cards ...SettingsCard) {
	noAddress, err := site.namesWithoutAddress(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	showInFrame(w, r, status, actor, accounts.LevelAdmin, "admin-settings", Page{
		Title:      adminSettingsPage.Name,
		Breadcrumb: []Link{AdminLevel},
		Content:    AdminSettings{Unconfirmed: site.unconfirmedHostname(r), NoAddress: noAddress, Cards: cards},
	})
}

// namesWithoutAddress warns of the stored hostname, NS1 and NS2 each when a zone of this server
// answers for it without an address: nothing writes one into a zone that exists. For the
// hostname a CNAME counts as an address.
func (site *site) namesWithoutAddress(ctx context.Context) ([]Alert, error) {
	current := site.settings.Current()
	var warnings []Alert
	for _, key := range []settings.Key{settings.Hostname, settings.NameServer1, settings.NameServer2} {
		name := current.Text(key)
		if name == "" {
			continue
		}
		zone, err := site.dns.ZoneWithoutAddress(ctx, name, key == settings.Hostname)
		if err != nil {
			return nil, err
		}
		if zone != "" {
			warnings = append(warnings, Alert{
				Kind:  Warning,
				Title: name + " has no address in the zone " + zone + " on this server.",
				Text:  "Add an A record under DNS administration.",
				Link:  dnsAdministrationPage,
			})
		}
	}
	return warnings, nil
}

// unconfirmedHostname is the warning shown while the previous hostname is kept: the panel
// answers under both names until an admin has signed in under the new one.
func (site *site) unconfirmedHostname(r *http.Request) Alert {
	current := site.settings.Current()
	previous, hostname := current.Text(settings.PreviousHostname), current.Text(settings.Hostname)
	if previous == "" {
		return Alert{}
	}
	return Alert{
		Kind:  Warning,
		Title: "The new hostname is not confirmed yet",
		Text: "The panel answers under " + previous + " and under " + hostname + ". Sign in as an admin under " + hostname +
			" to confirm that it reaches the panel; from then on " + previous + " no longer answers.",
		Link: Link{Name: "Sign in under " + hostname, Path: site.panelAddress(r) + signInPath},
	}
}

// saveSettings returns the handler that saves one card.
func (site *site) saveSettings(card settings.Card) levelHandler {
	return func(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
		typed := settingsOfForm(r)
		if card == settings.CardServer {
			refusal, err := site.refuseServerNames(r.Context(), typed)
			if err != nil {
				fail(w, err)
				return
			}
			if refusal != nil {
				site.showRefusedCard(w, r, actor, card, refusal)
				return
			}
		}
		before := site.settings.Current()
		err := site.settings.Save(r.Context(), card, typed)
		var fieldError *settings.FieldError
		if errors.As(err, &fieldError) {
			site.showRefusedCard(w, r, actor, card, fieldError)
			return
		}
		if err != nil {
			fail(w, err)
			return
		}
		if before.Text(settings.ReleaseChannel) != site.settings.Current().Text(settings.ReleaseChannel) {
			site.panelUpdates.ForgetCheck()
		}
		if before.IsOn(settings.SuspendResellerOverBandwidth) && !site.settings.Current().IsOn(settings.SuspendResellerOverBandwidth) {
			// The resellers the count suspended are let in at once, not at the next count.
			lines, err := site.usage.LetInResellers(r.Context())
			for _, line := range lines {
				log.Print(line)
			}
			if err != nil {
				fail(w, err)
				return
			}
		}
		if card == settings.CardServer {
			// The certificate the panel made itself must be one for the names it now answers under.
			if err := site.keepCertificate(site.settings.Current().Hostnames()); err != nil {
				fail(w, err)
				return
			}
			// The card holds how many rotated logs of a site are kept, which logrotate reads
			// from the file the root service writes.
			if err := site.sites.WriteLogRotation(r.Context()); err != nil {
				fail(w, err)
				return
			}
			after := site.settings.Current()
			isHostnameKept := before.Text(settings.Hostname) == after.Text(settings.Hostname)
			// The server's pairs first: the mail servers serve the server's pair.
			areCertificatesFollowing := isHostnameKept || site.followSave(r, site.certificates.KeepServerCertificate)
			if !isHostnameKept && areCertificatesFollowing {
				site.tryLetsEncryptForHostname(r)
			}
			isFTPFollowing := !changesFTPServer(before, after) || site.followSave(r, site.ftp.WriteServer)
			isMailFollowing := isHostnameKept || site.followSave(r, site.mail.WriteServer)
			switch {
			case !areCertificatesFollowing:
				sendOnWithNotice(w, r, adminSettingsPage.Path, noticeSettingsSavedCertNot)
				return
			case !isFTPFollowing:
				sendOnWithNotice(w, r, adminSettingsPage.Path, noticeSettingsSavedFTPNot)
				return
			case !isMailFollowing:
				sendOnWithNotice(w, r, adminSettingsPage.Path, noticeSettingsSavedMailNot)
				return
			}
		}
		sendOnWithNotice(w, r, adminSettingsPage.Path, noticeSettingsSaved)
	}
}

// tryLetsEncryptForHostname asks Let's Encrypt for the new hostname's pairs right after its save,
// when a try is due. What it brings is shown on the page; the settings are saved either way.
func (site *site) tryLetsEncryptForHostname(r *http.Request) {
	try, isDue, err := site.certificates.DueServerTry(r.Context())
	if err == nil && isDue {
		watcher := site.watchJobs(r, activity.ForServer, func(string) string { return try.What() })
		err = site.certificates.RequestServerCertificate(r.Context(), watcher, try, false)
	}
	if err != nil {
		log.Printf("Let's Encrypt was not asked for the new hostname: %v", err)
	}
}

// requestServerCertificate handles "Request a certificate now": Let's Encrypt is asked at once
// for each pair for the hostname that is due, and the page shows why when it was not or did not
// issue.
func (site *site) requestServerCertificate(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	try, err := site.certificates.ServerTryNow(r.Context())
	if err == nil {
		watcher := site.watchJobs(r, activity.ForServer, func(string) string { return try.What() })
		err = site.certificates.RequestServerCertificate(r.Context(), watcher, try, true)
	}
	if err == nil {
		sendOnWithNotice(w, r, adminSettingsPage.Path, noticeServerCertificateIssued)
		return
	}
	fieldError := errorForForm(w, err)
	if fieldError == nil {
		return
	}
	certificate, err := site.certificateLines(r.Context(), fieldError.Message)
	if err != nil {
		fail(w, err)
		return
	}
	stored := storedSettings(site.settings.Current())
	site.showSettingsCards(w, r, actor, statusRefusedForm, administratorCard(stored, site.panelUpdates.HoldsKey()), serverCard(stored, certificate))
}

// changesFTPServer says whether a save changed a setting the FTP server takes: Timeout, its
// TimeoutStalled, and Max file upload size, the most an anonymous visitor may store.
func changesFTPServer(before, after settings.Values) bool {
	return before.Number(settings.TimeoutSeconds) != after.Number(settings.TimeoutSeconds) ||
		before.Number(settings.MaxUploadBytes) != after.Number(settings.MaxUploadBytes)
}

// followSave has a server follow the saved settings, the FTP server their Timeout and upload size,
// or the root service's pairs and the mail servers a new hostname, as the save's Activity entry with its steps, and says
// whether it did. The settings stay saved when it did not, and the next change of that server or
// start of the panel sends them again.
func (site *site) followSave(r *http.Request, write func(ctx context.Context, watcher steps.Watcher) error) bool {
	phrase := activityPhrases[r.Pattern].what
	watcher := site.watchJobs(r, activity.ForServer, func(string) string { return phrase })
	if err := write(r.Context(), watcher); err != nil {
		log.Printf("a server did not take the saved settings: %v", err)
		return false
	}
	return true
}

// refuseServerNames is the refusal of a server card whose hostname a site answers on, which
// would hand the panel's session cookie to that site, or whose hostname, NS1 or NS2 is or lies
// under a domain or pointer of an account that is not an admin, whose zone would answer for it.
// nil: none.
func (site *site) refuseServerNames(ctx context.Context, typed map[settings.Key]string) (*settings.FieldError, error) {
	isOfSite, err := site.sites.Answers(ctx, typed[settings.Hostname])
	if err != nil {
		return nil, err
	}
	if isOfSite {
		return &settings.FieldError{Field: settings.Hostname, Message: "A site on this server answers on this name."}, nil
	}
	for _, key := range []settings.Key{settings.Hostname, settings.NameServer1, settings.NameServer2} {
		if typed[key] == "" {
			continue
		}
		isInAccountsDomain, err := site.sites.LiesInAccountsDomain(ctx, typed[key])
		if err != nil {
			return nil, err
		}
		if isInAccountsDomain {
			return &settings.FieldError{Field: key, Message: "This name lies in a domain of an account on this server, whose zone would answer for it."}, nil
		}
	}
	return nil, nil
}

// showRefusedCard shows the page again after a card was refused: that card as it was typed,
// with what was wrong, and the other as it is stored.
func (site *site) showRefusedCard(w http.ResponseWriter, r *http.Request, actor accounts.Account, card settings.Card, fieldError *settings.FieldError) {
	certificate, err := site.certificateLines(r.Context(), "")
	if err != nil {
		fail(w, err)
		return
	}
	stored := storedSettings(site.settings.Current())
	administrator, server := administratorCard(stored, site.panelUpdates.HoldsKey()), serverCard(stored, certificate)
	if card == settings.CardAdministrator {
		administrator = administratorCard(typedSettings(r), site.panelUpdates.HoldsKey()).withError(fieldError)
	} else {
		server = serverCard(typedSettings(r), certificate).withError(fieldError)
	}
	site.showSettingsCards(w, r, actor, statusRefusedForm, administrator, server)
}

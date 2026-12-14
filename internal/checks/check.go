package checks

import (
	"database/sql"
	"strconv"
	"time"

	"serverpanel/internal/monitorrules"
)

// Owner is whose a check is: a user's own domain, or the Admin level, which has neither.
type Owner struct {
	Username string
	Domain   string
}

// IsUser says the check is a user's.
func (owner Owner) IsUser() bool {
	return owner.Username != ""
}

// Check is a check as stored. Address holds what it asks: for a Web page every part; for a Port
// the host and the port; for a Ping the host; for a DNS record the name as the host.
type Check struct {
	Number             int64
	Owner              Owner
	Name               string
	Kind               monitorrules.Kind
	Address            monitorrules.Address
	RecordType         string
	ExpectedAnswer     string
	ExpectedStatus     int
	PageText           string
	Seconds            int
	Every              int
	FailuresForDown    int
	WarnsOfCertificate bool
	IsPaused           bool
	Made               time.Time
	State              State
}

// State is what the runner keeps of a check.
type State struct {
	LastStart     time.Time
	FailuresInRow int
	// DownSince is when the check counted as down; zero while it is up.
	DownSince time.Time
	// LastResult is that of the last run; HasRun is false before the first.
	LastResult Result
	HasRun     bool
	// CertificateEnds is the end of the certificate the last https run was given; zero: none.
	CertificateEnds time.Time
	// MailHeldAt is when the brake held a mail back, and IsHeldMailAboutDown what it was about;
	// zero: no mail is held back since the last one sent.
	MailHeldAt          time.Time
	IsHeldMailAboutDown bool
}

// IsDown says the check counts as down.
func (check Check) IsDown() bool {
	return !check.State.DownSince.IsZero()
}

// Watches is what the check asks, as 045 and 046 write it: "https://shop.example.org/checkout",
// "mail.example.com, port 25", "mail.example.com, ping" or "example.com, MX record".
func (check Check) Watches() string {
	switch check.Kind {
	case monitorrules.KindPort:
		return check.Address.Host + ", port " + strconv.Itoa(check.Address.Port)
	case monitorrules.KindPing:
		return check.Address.Host + ", ping"
	case monitorrules.KindDNS:
		return check.Address.Host + ", " + check.RecordType + " record"
	}
	return check.Address.String()
}

// everyTexts are the choices of "Every" in words.
var everyTexts = map[int]string{60: "Minute", 300: "5 minutes", 900: "15 minutes", 3600: "Hour"}

// EveryText is a choice of "Every" as the form offers it: "Minute", "5 minutes".
func EveryText(seconds int) string {
	return everyTexts[seconds]
}

// checkColumns are the columns scanCheck reads, in its order.
const checkColumns = `number, COALESCE(username, ''), COALESCE(domain, ''), name, kind, scheme, host, port, path, record_type,
	expected_answer, expected_status, page_text, seconds, every, failures_for_down, warns_of_certificate, paused, made,
	last_start, failures_in_row, down_since, last_milliseconds, last_failure, last_failure_first, last_failure_second,
	certificate_ends, mail_held_at, mail_held_was_down`

type scanner interface {
	Scan(targets ...any) error
}

func scanCheck(row scanner) (Check, error) {
	var check Check
	var kind string
	var made, lastStart, downSince, certificateEnds, mailHeldAt int64
	var lastMilliseconds sql.NullInt64
	var failure Failure
	err := row.Scan(&check.Number, &check.Owner.Username, &check.Owner.Domain, &check.Name, &kind, &check.Address.Scheme,
		&check.Address.Host, &check.Address.Port, &check.Address.Path, &check.RecordType, &check.ExpectedAnswer,
		&check.ExpectedStatus, &check.PageText, &check.Seconds, &check.Every, &check.FailuresForDown, &check.WarnsOfCertificate,
		&check.IsPaused, &made, &lastStart, &check.State.FailuresInRow, &downSince, &lastMilliseconds, &failure.Reason,
		&failure.First, &failure.Second, &certificateEnds, &mailHeldAt, &check.State.IsHeldMailAboutDown)
	if err != nil {
		return Check{}, err
	}
	check.Kind = monitorrules.Kind(kind)
	check.Made = time.Unix(made, 0)
	check.State.LastStart = momentOrZero(lastStart)
	check.State.DownSince = momentOrZero(downSince)
	check.State.CertificateEnds = momentOrZero(certificateEnds)
	check.State.MailHeldAt = momentOrZero(mailHeldAt)
	check.State.HasRun = lastMilliseconds.Valid || failure.Reason != ""
	check.State.LastResult = Result{Milliseconds: lastMilliseconds.Int64, Failure: failure}
	return check, nil
}

// momentOrZero reads a stored moment, where 0 stands for none.
func momentOrZero(seconds int64) time.Time {
	if seconds == 0 {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

// secondsOrZero writes a moment as stored, the zero time as 0.
func secondsOrZero(moment time.Time) int64 {
	if moment.IsZero() {
		return 0
	}
	return moment.Unix()
}

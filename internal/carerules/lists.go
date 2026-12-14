package carerules

import (
	"slices"

	"serverpanel/internal/plaintext"
)

// Service is a unit the services pages list: what it does, and the package whose version they
// show.
type Service struct {
	Unit    string
	Purpose string
	Package string
}

// Services are the units of 021, 072 and 087 in their order. The panel's own two units are not
// among them: stopping one from a page of the panel ends the page.
var Services = []Service{
	{Unit: "apache2.service", Purpose: "Web server", Package: "apache2"},
	{Unit: "php8.5-fpm.service", Purpose: "PHP", Package: "php8.5-fpm"},
	{Unit: "mariadb.service", Purpose: "Databases", Package: "mariadb-server"},
	{Unit: "exim4.service", Purpose: "Sends mail", Package: "exim4-daemon-heavy"},
	{Unit: "dovecot.service", Purpose: "Mailboxes", Package: "dovecot-imapd"},
	{Unit: "spamd.service", Purpose: "Spam filter", Package: "spamd"},
	{Unit: "proftpd.service", Purpose: "FTP", Package: "proftpd-core"},
	{Unit: "named.service", Purpose: "DNS", Package: "bind9"},
	{Unit: "cron.service", Purpose: "Cron jobs", Package: "cron"},
	{Unit: "ssh.service", Purpose: "SSH", Package: "openssh-server"},
}

// The actions an admin can ask of a service.
const (
	ActionStart   = "start"
	ActionStop    = "stop"
	ActionRestart = "restart"
)

// ServiceOf returns the service of a unit, and whether the unit is one of the list.
func ServiceOf(unit string) (Service, bool) {
	index := slices.IndexFunc(Services, func(service Service) bool { return service.Unit == unit })
	if index < 0 {
		return Service{}, false
	}
	return Services[index], true
}

// IsServiceAction says whether a text is one of the three actions.
func IsServiceAction(action string) bool {
	return action == ActionStart || action == ActionStop || action == ActionRestart
}

// Log is a log 033 shows. A file log has its File; a journal log its Unit, or, read from the
// whole journal, the lowest Priority it shows.
type Log struct {
	Key      string
	Name     string
	File     string
	Unit     string
	Priority string
}

// Logs are the logs of 033 in their order. A site's own logs stay on 144.
var Logs = []Log{
	{Key: "web-errors", Name: "Web server errors", File: "/var/log/apache2/error.log"},
	{Key: "php", Name: "PHP", File: "/var/log/php8.5-fpm.log"},
	{Key: "mail", Name: "Mail", File: "/var/log/exim4/mainlog"},
	{Key: "mail-rejected", Name: "Mail, refused", File: "/var/log/exim4/rejectlog"},
	{Key: "ftp", Name: "FTP", File: "/var/log/proftpd/proftpd.log"},
	{Key: "ftp-transfers", Name: "FTP transfers", File: "/var/log/proftpd/xferlog"},
	{Key: "updates", Name: "Operating system updates", File: "/var/log/unattended-upgrades/unattended-upgrades.log"},
	{Key: "mailboxes", Name: "Mailboxes", Unit: "dovecot.service"},
	{Key: "dns", Name: "DNS", Unit: "named.service"},
	{Key: "databases", Name: "Databases", Unit: "mariadb.service"},
	{Key: "ssh", Name: "SSH", Unit: "ssh.service"},
	{Key: "cron", Name: "Cron jobs", Unit: "cron.service"},
	{Key: "panel", Name: "Panel", Unit: "panel-web.service"},
	{Key: "root-service", Name: "Root service", Unit: "panel-root.service"},
	{Key: "system", Name: "System", Priority: "warning"},
}

// LogSinceSeconds are 033's time choices: everything, the last hour, the last 24 hours.
var LogSinceSeconds = []int{0, 3600, 86400}

const MaxLogSearchCharacters = 64

var logSearchRule = plaintext.Rule{MaxLength: MaxLogSearchCharacters}

// LogOf returns the log of a key, and whether the key is one of the list.
func LogOf(key string) (Log, bool) {
	index := slices.IndexFunc(Logs, func(log Log) bool { return log.Key == key })
	if index < 0 {
		return Log{}, false
	}
	return Logs[index], true
}

// IsLogSince says whether a number of seconds is one of 033's time choices.
func IsLogSince(seconds int) bool {
	return slices.Contains(LogSinceSeconds, seconds)
}

// CheckLogSearch is the rule of the text a log's lines are searched for: 0 to 64 characters on
// one line. It is compared by the root service's own code and reaches no command line.
func CheckLogSearch(text string) error {
	_, err := logSearchRule.Check(text)
	return err
}

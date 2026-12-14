package settings

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/releaserules"
	"serverpanel/internal/siterules"
)

// Key names one setting: in the database, in the form of its card and in a FieldError.
type Key string

// The first card of Administrator settings.
const (
	NotifyAdminsOfDownService    Key = "notify_admins_of_down_service"
	Overselling                  Key = "overselling"
	SuspendResellerOverBandwidth Key = "suspend_reseller_over_bandwidth"
	ResellersBackUpUsers         Key = "resellers_back_up_users"
	UpdatePanelAutomatically     Key = "update_panel_automatically"
	// ReleaseChannel is the channel whose releases the panel offers and installs: Stable,
	// Testing or Rolling.
	ReleaseChannel            Key = "release_channel"
	BackupMaxDiskUsagePercent Key = "backup_max_disk_usage_percent"
)

// The second card, "Server settings".
const (
	Hostname                 Key = "hostname"
	NameServer1              Key = "ns1"
	NameServer2              Key = "ns2"
	TimeoutSeconds           Key = "timeout_seconds"
	SessionTimeoutMinutes    Key = "session_timeout_minutes"
	MaxUploadBytes           Key = "max_upload_bytes"
	ApacheLogBackups         Key = "apache_log_backups"
	LostPasswordRecovery     Key = "lost_password_recovery"
	FailedSignInsBeforeBlock Key = "failed_sign_ins_before_block"
	NeverBlockLoopback       Key = "never_block_loopback"
	PartitionWarningPercent  Key = "partition_warning_percent"
	PartitionCheckEvery      Key = "partition_check_every"
)

// The card "Defaults for new sites" of PHP versions: what the PHP settings of a new domain start
// with, and what "Reset to server defaults" gives a domain again.
const (
	PHPMemoryLimit Key = "php_memory_limit"
	PHPUploadLimit Key = "php_upload_limit"
	PHPRunSeconds  Key = "php_run_seconds"
	PHPOPcache     Key = "php_opcache"
)

// The schedule of the server's backups, Edit schedule of Backups (032): whether a run starts every
// night, the whole hour it starts at, how many daily and weekly runs are kept, and the number of
// the storage the runs are sent to, 1 for "This server".
const (
	BackupScheduleOn Key = "backup_schedule_on"
	BackupHour       Key = "backup_hour"
	BackupDailyKept  Key = "backup_daily_kept"
	BackupWeeklyKept Key = "backup_weekly_kept"
	BackupStorage    Key = "backup_storage"
)

// PreviousHostname is on no card: the panel keeps it by itself. It is the name the panel answered
// on before the hostname was changed on the page, and it is empty once an admin has signed in
// under the new name.
const PreviousHostname Key = "previous_hostname"

// FirewallOn is on no card: Firewall (028) turns it on and off, and package firewall stores it
// once the server has loaded the matching rules. It is off on a fresh install, so that installing
// the panel never closes a port by itself.
const FirewallOn Key = "firewall_on"

// SSHPasswordLogins is on no card: the switch of SSH keys (030) sets it, and package sshkeys
// stores it once the SSH server has taken it. It is empty until then, and the panel leaves the
// SSH server's own setting alone; otherwise it is one of rootapi's words "on" and "off".
const SSHPasswordLogins Key = "ssh_password_logins"

// MonitoringSince is on no card: milestone 11's schema step stores the moment it ran, in seconds
// since 1970, and Service uptime (052) counts from it while it is less than 30 days ago. It is
// empty only in a file that did not go through that step.
const MonitoringSince Key = "monitoring_since"

// The heartbeat of Alert rules (050) is on no card: its own form saves it. HeartbeatAddress is
// the address the panel calls, empty while no call goes out, and HeartbeatEvery the seconds
// between two calls.
const (
	HeartbeatAddress Key = "heartbeat_address"
	HeartbeatEvery   Key = "heartbeat_every"
)

// SecurityUpdateSince is on no card: the count at 00:10 stores the moment it first found security
// updates waiting, in seconds since 1970, and empties it when none wait. The rule "Updates" reads it.
const SecurityUpdateSince Key = "security_update_since"

// Card is one form of settings: one of the two of Administrator settings, or the one of PHP
// versions. A save writes all fields of its card or none.
type Card string

const (
	CardAdministrator Card = "administrator"
	CardServer        Card = "server"
	CardPHP           Card = "php"
	CardSchedule      Card = "schedule"
)

// What a tick is stored as.
const (
	tickOn  = "on"
	tickOff = "off"
)

// How often the partitions are checked.
const (
	EveryHour = "hour"
	EveryDay  = "day"
	EveryWeek = "week"
)

// field is one setting: where it is saved from, what it holds on a fresh install, and its rule.
type field struct {
	key      Key
	card     Card
	fallback string
	// check says what is wrong with a value, as a sentence to show. A tick has none.
	check func(value string) error
}

// fields is every setting, in the order the page shows them.
var fields = []field{
	{key: NotifyAdminsOfDownService, card: CardAdministrator, fallback: tickOn},
	{key: Overselling, card: CardAdministrator, fallback: tickOff},
	{key: SuspendResellerOverBandwidth, card: CardAdministrator, fallback: tickOff},
	{key: ResellersBackUpUsers, card: CardAdministrator, fallback: tickOn},
	{key: UpdatePanelAutomatically, card: CardAdministrator, fallback: tickOff},
	{key: ReleaseChannel, card: CardAdministrator, fallback: releaserules.Stable, check: oneOf(releaserules.Channels...)},
	{key: BackupMaxDiskUsagePercent, card: CardAdministrator, fallback: "60", check: numberFrom(0, 100)},

	{key: Hostname, card: CardServer, fallback: "", check: hostnameOrNothing},
	{key: NameServer1, card: CardServer, fallback: "", check: hostnameOrNothing},
	{key: NameServer2, card: CardServer, fallback: "", check: hostnameOrNothing},
	{key: TimeoutSeconds, card: CardServer, fallback: "20", check: numberFrom(1, 3600)},
	{key: SessionTimeoutMinutes, card: CardServer, fallback: "60", check: numberFrom(5, 1440)},
	{key: MaxUploadBytes, card: CardServer, fallback: "10485760", check: numberFrom(1, 2147483647)},
	{key: ApacheLogBackups, card: CardServer, fallback: "3", check: numberFrom(1, 99)},
	{key: LostPasswordRecovery, card: CardServer, fallback: tickOn},
	{key: FailedSignInsBeforeBlock, card: CardServer, fallback: "10", check: numberFrom(3, 100)},
	{key: NeverBlockLoopback, card: CardServer, fallback: tickOff},
	{key: PartitionWarningPercent, card: CardServer, fallback: "90", check: numberFrom(1, 100)},
	{key: PartitionCheckEvery, card: CardServer, fallback: EveryDay, check: oneOf(EveryHour, EveryDay, EveryWeek)},

	{key: PHPMemoryLimit, card: CardPHP, fallback: "256M", check: readBy(siterules.ParseMemoryLimit)},
	{key: PHPUploadLimit, card: CardPHP, fallback: "64M", check: readBy(siterules.ParseUploadLimit)},
	{key: PHPRunSeconds, card: CardPHP, fallback: "60", check: readBy(siterules.ParseRunSeconds)},
	{key: PHPOPcache, card: CardPHP, fallback: tickOn},

	{key: BackupScheduleOn, card: CardSchedule, fallback: tickOff},
	{key: BackupHour, card: CardSchedule, fallback: "3", check: numberFrom(0, 23)},
	{key: BackupDailyKept, card: CardSchedule, fallback: "14", check: numberFrom(1, 90)},
	{key: BackupWeeklyKept, card: CardSchedule, fallback: "8", check: numberFrom(0, 52)},
	{key: BackupStorage, card: CardSchedule, fallback: "1", check: numberFrom(1, 2147483647)},

	{key: PreviousHostname, fallback: "", check: hostnameOrNothing},
	{key: FirewallOn, fallback: tickOff},
	{key: SSHPasswordLogins, fallback: "", check: oneOf("", tickOn, tickOff)},
	{key: MonitoringSince, fallback: "", check: momentOrNothing},
	{key: HeartbeatAddress, fallback: "", check: visibleASCIIOrNothing},
	{key: HeartbeatEvery, fallback: "60", check: oneOf("60", "300", "900")},
	{key: SecurityUpdateSince, fallback: "", check: momentOrNothing},
}

func (field field) isTick() bool {
	return field.check == nil
}

// checkStored says what is wrong with a value as the database holds it.
func (field field) checkStored(value string) error {
	if !field.isTick() {
		return field.check(value)
	}
	if value != tickOn && value != tickOff {
		return errors.New("a tick is stored as on or off")
	}
	return nil
}

func tickText(isTicked bool) string {
	if isTicked {
		return tickOn
	}
	return tickOff
}

// numberFrom is the rule of a number field: ASCII digits only, without sign, space or leading
// zero, and within the two ends.
func numberFrom(lowest, highest int) func(string) error {
	return func(value string) error {
		hasLeadingZero := len(value) > 1 && value[0] == '0'
		// ParseUint takes no sign, no space and no digits but 0 to 9.
		number, err := strconv.ParseUint(value, 10, 31)
		if err != nil || hasLeadingZero || int(number) < lowest || int(number) > highest {
			return fmt.Errorf("Give a whole number from %d to %d.", lowest, highest)
		}
		return nil
	}
}

// readBy is the rule of a setting that a domain's PHP settings have too: a default is taken
// when the rule of the domain's own field reads it.
func readBy(read func(typed string) (int, error)) func(string) error {
	return func(value string) error {
		_, err := read(value)
		return err
	}
}

func hostnameOrNothing(value string) error {
	if value == "" {
		return nil
	}
	return CheckHostname(value)
}

// momentOrNothing is the rule of a moment the panel stores by itself: empty, or whole seconds
// since 1970 without sign or leading zero.
func momentOrNothing(value string) error {
	if value == "" {
		return nil
	}
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil || seconds <= 0 || value[0] == '0' {
		return errors.New("A moment is whole seconds since 1970.")
	}
	return nil
}

// maxStoredAddressBytes is the longest address the panel stores, as notify's webhook rule allows.
const maxStoredAddressBytes = 2048

// visibleASCIIOrNothing is the rule of an address the panel stores after notify checked it:
// empty, or at most maxStoredAddressBytes of visible ASCII.
func visibleASCIIOrNothing(value string) error {
	isVisible := func(character rune) bool { return character > ' ' && character < 0x7F }
	if len(value) > maxStoredAddressBytes || strings.ContainsFunc(value, func(character rune) bool { return !isVisible(character) }) {
		return errors.New("An address is visible ASCII of at most 2048 bytes.")
	}
	return nil
}

func oneOf(choices ...string) func(string) error {
	return func(value string) error {
		if !slices.Contains(choices, value) {
			return errors.New("Choose one from the list.")
		}
		return nil
	}
}

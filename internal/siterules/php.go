package siterules

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	minMemoryMegabytes = 16
	maxMemoryMegabytes = 1024
	minUploadMegabytes = 1
	maxUploadMegabytes = 1024
	minRunSeconds      = 1
	// Apache's own Timeout in Ubuntu's apache2.conf is 300 seconds.
	maxRunSeconds = 300

	megabytesSuffix = "M"
)

var (
	errMemoryLimit = fmt.Errorf("Give a size from %dM to %dM, in digits and an M.", minMemoryMegabytes, maxMemoryMegabytes)
	errUploadLimit = fmt.Errorf("Give a size from %dM to %dM, in digits and an M.", minUploadMegabytes, maxUploadMegabytes)
	errRunSeconds  = fmt.Errorf("Give a whole number from %d to %d.", minRunSeconds, maxRunSeconds)
)

// ParseMemoryLimit reads a domain's PHP memory limit as typed: digits and "M", 16M to 1024M.
func ParseMemoryLimit(typed string) (megabytes int, err error) {
	megabytes, isSize := parseMegabytes(typed)
	if !isSize {
		return 0, errMemoryLimit
	}
	return megabytes, CheckMemoryMegabytes(megabytes)
}

// CheckMemoryMegabytes is the rule of a PHP memory limit: 16 to 1024 megabytes.
func CheckMemoryMegabytes(megabytes int) error {
	if megabytes < minMemoryMegabytes || megabytes > maxMemoryMegabytes {
		return errMemoryLimit
	}
	return nil
}

// ParseUploadLimit reads a domain's largest PHP upload as typed: digits and "M", 1M to 1024M.
func ParseUploadLimit(typed string) (megabytes int, err error) {
	megabytes, isSize := parseMegabytes(typed)
	if !isSize {
		return 0, errUploadLimit
	}
	return megabytes, CheckUploadMegabytes(megabytes)
}

// CheckUploadMegabytes is the rule of the largest PHP upload: 1 to 1024 megabytes.
func CheckUploadMegabytes(megabytes int) error {
	if megabytes < minUploadMegabytes || megabytes > maxUploadMegabytes {
		return errUploadLimit
	}
	return nil
}

// ParseRunSeconds reads PHP's longest run time as typed: digits, 1 to 300.
func ParseRunSeconds(typed string) (seconds int, err error) {
	seconds, isNumber := wholeNumber(typed)
	if !isNumber {
		return 0, errRunSeconds
	}
	return seconds, CheckRunSeconds(seconds)
}

// CheckRunSeconds is the rule of PHP's longest run time: 1 to 300 seconds.
func CheckRunSeconds(seconds int) error {
	if seconds < minRunSeconds || seconds > maxRunSeconds {
		return errRunSeconds
	}
	return nil
}

func parseMegabytes(typed string) (megabytes int, isSize bool) {
	number, hasSuffix := strings.CutSuffix(typed, megabytesSuffix)
	megabytes, isNumber := wholeNumber(number)
	return megabytes, hasSuffix && isNumber
}

// MegabytesText writes a size the way ParseMemoryLimit and ParseUploadLimit read it: "256M".
func MegabytesText(megabytes int) string {
	return strconv.Itoa(megabytes) + megabytesSuffix
}

// ExtraSetting is one extra php.ini line of a domain, stored as its two parts and never as the
// typed text.
type ExtraSetting struct {
	Name  string
	Value string
}

// extraKind is what the value of an extra setting may be.
type extraKind int

const (
	extraWholeNumber extraKind = iota // 0 to 2147483647
	extraSwitch                       // On or Off
	extraTimezone
	extraCharset
)

const (
	switchOn  = "On"
	switchOff = "Off"

	maxTimezoneBytes   = 64
	maxCharsetBytes    = 32
	timezoneCharacters = letters + digits + "/_+-"
	charsetCharacters  = letters + digits + "-_"
)

// extraSettingKinds names every setting an extra line may set. A setting that is not here is
// refused, whatever it is: open_basedir and auto_prepend_file are php.ini settings too.
var extraSettingKinds = map[string]extraKind{
	"max_input_vars":          extraWholeNumber,
	"max_input_time":          extraWholeNumber,
	"max_file_uploads":        extraWholeNumber,
	"session.gc_maxlifetime":  extraWholeNumber,
	"session.cookie_lifetime": extraWholeNumber,
	"default_socket_timeout":  extraWholeNumber,
	"output_buffering":        extraWholeNumber,
	"error_reporting":         extraWholeNumber,
	"short_open_tag":          extraSwitch,
	"session.cookie_httponly": extraSwitch,
	"session.use_strict_mode": extraSwitch,
	"date.timezone":           extraTimezone,
	"default_charset":         extraCharset,
}

var (
	errNoExtraLine      = errors.New("Write a setting as name = value.")
	errUnknownExtra     = errors.New("The panel does not take this setting.")
	errExtraTwice       = errors.New("This setting is given twice.")
	errExtraCount       = fmt.Errorf("Give at most %d settings.", MaxExtraSettings)
	errExtraWholeNumber = errors.New("This setting takes a whole number from 0 to 2147483647.")
	errExtraSwitch      = fmt.Errorf("This setting takes %s or %s.", switchOn, switchOff)
	errExtraTimezone    = fmt.Errorf("A time zone is 1 to %d letters, digits, / _ + and -, such as Europe/Amsterdam.", maxTimezoneBytes)
	errExtraCharset     = fmt.Errorf("A character set is 1 to %d letters, digits, - and _, such as UTF-8.", maxCharsetBytes)
)

const extraLineErrorFormat = "Line %d: %w"

// ParseExtraLines reads the "Extra php.ini lines" field: each line "name = value", empty lines
// skipped, at most 20 settings, a name once, and only the names and values CheckExtraSettings
// takes. Space around the line, the name and the value is dropped, a browser's CR included, so
// what is stored is the two checked parts. An error names the line it is about.
func ParseExtraLines(typed string) ([]ExtraSetting, error) {
	var settings []ExtraSetting
	var lineNumbers []int
	for index, line := range strings.Split(typed, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		name, value, hasEquals := strings.Cut(line, "=")
		if !hasEquals {
			return nil, fmt.Errorf(extraLineErrorFormat, index+1, errNoExtraLine)
		}
		settings = append(settings, ExtraSetting{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value)})
		lineNumbers = append(lineNumbers, index+1)
	}
	if len(settings) > MaxExtraSettings {
		return nil, errExtraCount
	}
	if position, err := brokenExtraSetting(settings); err != nil {
		return nil, fmt.Errorf(extraLineErrorFormat, lineNumbers[position], err)
	}
	return settings, nil
}

// ExtraLines writes extra settings the way ParseExtraLines reads them, for the form's field: one
// "name = value" on each line.
func ExtraLines(settings []ExtraSetting) string {
	lines := make([]string, len(settings))
	for position, setting := range settings {
		lines[position] = setting.Name + " = " + setting.Value
	}
	return strings.Join(lines, "\n")
}

// ExtraSettingNames lists the settings an extra line may set, by name.
func ExtraSettingNames() []string {
	return slices.Sorted(maps.Keys(extraSettingKinds))
}

// CheckExtraSettings is the rule of a domain's extra PHP settings: at most 20, a name once, only
// the names of the fixed list and each with its kind of value.
func CheckExtraSettings(settings []ExtraSetting) error {
	if len(settings) > MaxExtraSettings {
		return errExtraCount
	}
	_, err := brokenExtraSetting(settings)
	return err
}

// ExtraSettingIsSwitch says whether an extra setting of this name holds On or Off, which a pool
// file writes as a flag and not as a value.
func ExtraSettingIsSwitch(name string) bool {
	kind, isKnown := extraSettingKinds[name]
	return isKnown && kind == extraSwitch
}

// brokenExtraSetting returns the place in the list of the first setting that breaks a rule, with
// the rule's sentence.
func brokenExtraSetting(settings []ExtraSetting) (position int, err error) {
	seenNames := make(map[string]bool, len(settings))
	for position, setting := range settings {
		kind, isKnown := extraSettingKinds[setting.Name]
		if !isKnown {
			return position, errUnknownExtra
		}
		if err := kind.check(setting.Value); err != nil {
			return position, err
		}
		if seenNames[setting.Name] {
			return position, errExtraTwice
		}
		seenNames[setting.Name] = true
	}
	return 0, nil
}

func (kind extraKind) check(value string) error {
	switch kind {
	case extraWholeNumber:
		if _, isNumber := wholeNumber(value); !isNumber {
			return errExtraWholeNumber
		}
	case extraSwitch:
		if value != switchOn && value != switchOff {
			return errExtraSwitch
		}
	case extraTimezone:
		if value == "" || len(value) > maxTimezoneBytes || !hasOnly(value, timezoneCharacters) {
			return errExtraTimezone
		}
	case extraCharset:
		if value == "" || len(value) > maxCharsetBytes || !hasOnly(value, charsetCharacters) {
			return errExtraCharset
		}
	}
	return nil
}

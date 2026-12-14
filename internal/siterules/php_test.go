package siterules

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParseSizesAndRunTime(t *testing.T) {
	neverASize := []string{
		"", "M", "256", "256m", "256MB", "256 M", " 256M", "256M ", "256M\n", "0256M", "+256M", "-256M", "25.6M", "1G",
		"２５６M", "0x10M", "256M; x", `256M"`, "${APACHE_RUN_USER}", strings.Repeat("9", 40) + "M",
	}
	neverSeconds := []string{
		"", "060", "+60", "-1", "60s", "6 0", " 60", "60 ", "60\n", "1e2", "6.0", "６０", "60; x", `60"`,
		"${APACHE_RUN_USER}", strings.Repeat("9", 40),
	}
	fields := []struct {
		name    string
		parse   func(string) (int, error)
		taken   map[string]int
		refused []string
	}{
		{
			"ParseMemoryLimit", ParseMemoryLimit,
			map[string]int{"16M": 16, "256M": 256, "1024M": 1024},
			append([]string{"0M", "15M", "1025M", "4096M"}, neverASize...),
		},
		{
			"ParseUploadLimit", ParseUploadLimit,
			map[string]int{"1M": 1, "64M": 64, "1024M": 1024},
			append([]string{"0M", "1025M"}, neverASize...),
		},
		{
			"ParseRunSeconds", ParseRunSeconds,
			map[string]int{"1": 1, "60": 60, "300": 300},
			append([]string{"0", "301", "3600"}, neverSeconds...),
		},
	}
	for _, field := range fields {
		for typed, want := range field.taken {
			if number, err := field.parse(typed); err != nil || number != want {
				t.Errorf("%s(%q) = %d, %v; want %d", field.name, typed, number, err, want)
			}
		}
		for _, typed := range field.refused {
			if number, err := field.parse(typed); err == nil {
				t.Errorf("%s(%q) = %d, want it refused", field.name, typed, number)
			}
		}
	}
}

func TestCheckSizesAndRunTime(t *testing.T) {
	rules := []struct {
		name    string
		check   func(int) error
		taken   []int
		refused []int
	}{
		{"CheckMemoryMegabytes", CheckMemoryMegabytes, []int{16, 256, 1024}, []int{-256, 0, 15, 1025, 1 << 40}},
		{"CheckUploadMegabytes", CheckUploadMegabytes, []int{1, 64, 1024}, []int{-1, 0, 1025, 1 << 40}},
		{"CheckRunSeconds", CheckRunSeconds, []int{1, 60, 300}, []int{-1, 0, 301, 1 << 40}},
	}
	for _, rule := range rules {
		for _, number := range rule.taken {
			if err := rule.check(number); err != nil {
				t.Errorf("%s(%d) = %v, want it taken", rule.name, number, err)
			}
		}
		for _, number := range rule.refused {
			if err := rule.check(number); err == nil {
				t.Errorf("%s(%d) was taken, want it refused", rule.name, number)
			}
		}
	}
}

// Every setting an extra line may set, with values of its kind and values outside it. A setting
// that is added to the rule without a row here fails TestExtraSettingNames.
var extraSettingExamples = []struct {
	name     string
	isSwitch bool
	taken    []string
	refused  []string
}{
	{"max_input_vars", false, wholeNumbersTaken, wholeNumbersRefused},
	{"max_input_time", false, wholeNumbersTaken, wholeNumbersRefused},
	{"max_file_uploads", false, wholeNumbersTaken, wholeNumbersRefused},
	{"session.gc_maxlifetime", false, wholeNumbersTaken, wholeNumbersRefused},
	{"session.cookie_lifetime", false, wholeNumbersTaken, wholeNumbersRefused},
	{"default_socket_timeout", false, wholeNumbersTaken, wholeNumbersRefused},
	{"output_buffering", false, wholeNumbersTaken, wholeNumbersRefused},
	{"error_reporting", false, wholeNumbersTaken, wholeNumbersRefused},
	{"short_open_tag", true, switchesTaken, switchesRefused},
	{"session.cookie_httponly", true, switchesTaken, switchesRefused},
	{"session.use_strict_mode", true, switchesTaken, switchesRefused},
	{
		"date.timezone", false,
		[]string{"UTC", "Europe/Amsterdam", "America/Argentina/Buenos_Aires", "Etc/GMT+1", "Etc/GMT-14", strings.Repeat("a", 64)},
		[]string{
			"", "Europe Amsterdam", "Europe/Amsterdam; x", `"UTC"`, `UTC\`, "UTC\n", "${TZ}", "UTC:1", "UTC,1", "Zürich",
			strings.Repeat("a", 65),
		},
	},
	{
		"default_charset", false,
		[]string{"UTF-8", "ISO-8859-1", "windows_1252", "a", strings.Repeat("a", 32)},
		[]string{"", "UTF 8", "UTF-8; x", `"UTF-8"`, `UTF-8\`, "UTF-8\n", "${X}", "UTF/8", "UTF+8", "ÜTF-8", strings.Repeat("a", 33)},
	},
}

var (
	wholeNumbersTaken   = []string{"0", "1", "3000", "32767", "2147483647"}
	wholeNumbersRefused = []string{
		"", "-1", "+1", "01", "1.5", "1e3", "1 2", "2147483648", "On", "E_ALL", "E_ALL & ~E_NOTICE", "1; x", `"1"`, `1\`, "1\n2",
		"${X}",
	}
	switchesTaken   = []string{"On", "Off"}
	switchesRefused = []string{"", "on", "off", "ON", "OFF", "1", "0", "true", "false", "yes", "no", "On ", "On; x", `"On"`, "On\n", "${X}"}
)

func TestExtraSettingNames(t *testing.T) {
	if len(extraSettingKinds) != len(extraSettingExamples) {
		t.Errorf("the rule knows %d settings, this test %d", len(extraSettingKinds), len(extraSettingExamples))
	}
	for _, example := range extraSettingExamples {
		if _, isKnown := extraSettingKinds[example.name]; !isKnown {
			t.Errorf("%s is not a setting the rule takes", example.name)
		}
		if isSwitch := ExtraSettingIsSwitch(example.name); isSwitch != example.isSwitch {
			t.Errorf("ExtraSettingIsSwitch(%q) = %v, want %v", example.name, isSwitch, example.isSwitch)
		}
	}
	if ExtraSettingIsSwitch("allow_url_include") {
		t.Error("a setting the rule does not know counts as a switch")
	}
}

func TestCheckExtraSettingsValues(t *testing.T) {
	for _, example := range extraSettingExamples {
		oneSetting := func(value string) error {
			return CheckExtraSettings([]ExtraSetting{{Name: example.name, Value: value}})
		}
		checkEach(t, "CheckExtraSettings of "+example.name, oneSetting, example.taken, example.refused)
	}
}

func TestCheckExtraSettings(t *testing.T) {
	twentyOne := make([]ExtraSetting, MaxExtraSettings+1)
	for index := range twentyOne {
		twentyOne[index] = ExtraSetting{Name: "max_input_vars", Value: "1"}
	}
	tests := []struct {
		name     string
		settings []ExtraSetting
		want     error
	}{
		{"none", nil, nil},
		{"one of each kind", []ExtraSetting{
			{"max_input_vars", "3000"}, {"short_open_tag", "On"}, {"date.timezone", "Europe/Amsterdam"}, {"default_charset", "UTF-8"},
		}, nil},
		{"a name twice", []ExtraSetting{{"max_input_vars", "1"}, {"short_open_tag", "On"}, {"max_input_vars", "2"}}, errExtraTwice},
		{"twenty-one", twentyOne, errExtraCount},
		{"a value of another kind", []ExtraSetting{{"max_input_vars", "On"}}, errExtraWholeNumber},
		{"a space kept before the name", []ExtraSetting{{" max_input_vars", "1"}}, errUnknownExtra},
		{"a space kept before the value", []ExtraSetting{{"max_input_vars", " 1"}}, errExtraWholeNumber},
		{"no name", []ExtraSetting{{"", "1"}}, errUnknownExtra},
		{"a name in upper case", []ExtraSetting{{"MAX_INPUT_VARS", "1"}}, errUnknownExtra},
		{"open_basedir", []ExtraSetting{{"open_basedir", "/"}}, errUnknownExtra},
		{"auto_prepend_file", []ExtraSetting{{"auto_prepend_file", "x"}}, errUnknownExtra},
		{"a setting the page has a field for", []ExtraSetting{{"memory_limit", "1024M"}}, errUnknownExtra},
		{"a setting the pool file fixes", []ExtraSetting{{"session.save_path", "/tmp"}}, errUnknownExtra},
		{"disable_functions", []ExtraSetting{{"disable_functions", ""}}, errUnknownExtra},
		{"extension", []ExtraSetting{{"extension", "evil.so"}}, errUnknownExtra},
		{"sendmail_path", []ExtraSetting{{"sendmail_path", "/bin/sh"}}, errUnknownExtra},
		{"a name that closes the bracket", []ExtraSetting{{"max_input_vars] = 1\nphp_admin_value[open_basedir", "/"}}, errUnknownExtra},
	}
	for _, test := range tests {
		if err := CheckExtraSettings(test.settings); !errors.Is(err, test.want) {
			t.Errorf("%s: CheckExtraSettings = %v, want %v", test.name, err, test.want)
		}
	}
}

func TestParseExtraLinesTaken(t *testing.T) {
	tests := []struct {
		name  string
		typed string
		want  []ExtraSetting
	}{
		{"nothing", "", nil},
		{"empty lines only", "\n\r\n   \n\t\n", nil},
		{"one line", "max_input_vars = 3000", []ExtraSetting{{"max_input_vars", "3000"}}},
		{"no spaces around the sign", "max_input_vars=3000", []ExtraSetting{{"max_input_vars", "3000"}}},
		{"spaces everywhere", "   session.gc_maxlifetime   =   0   ", []ExtraSetting{{"session.gc_maxlifetime", "0"}}},
		{
			"a browser's line ends and empty lines between",
			"max_input_vars = 3000\r\nshort_open_tag = On\r\n\r\ndate.timezone =Europe/Amsterdam\r\ndefault_charset= UTF-8\r\n",
			[]ExtraSetting{
				{"max_input_vars", "3000"}, {"short_open_tag", "On"}, {"date.timezone", "Europe/Amsterdam"}, {"default_charset", "UTF-8"},
			},
		},
	}
	for _, test := range tests {
		settings, err := ParseExtraLines(test.typed)
		if err != nil || !slices.Equal(settings, test.want) {
			t.Errorf("%s: ParseExtraLines(%q) = %v, %v; want %v", test.name, test.typed, settings, err, test.want)
		}
	}
}

func TestParseExtraLinesTakesEverySettingOnce(t *testing.T) {
	var lines []string
	for _, example := range extraSettingExamples {
		lines = append(lines, example.name+" = "+example.taken[0])
	}
	settings, err := ParseExtraLines(strings.Join(lines, "\n"))
	if err != nil || len(settings) != len(extraSettingExamples) {
		t.Fatalf("ParseExtraLines of every setting = %d settings, %v; want %d", len(settings), err, len(extraSettingExamples))
	}
	for index, example := range extraSettingExamples {
		if want := (ExtraSetting{example.name, example.taken[0]}); settings[index] != want {
			t.Errorf("setting %d = %v, want %v", index, settings[index], want)
		}
	}
}

func TestParseExtraLinesRefused(t *testing.T) {
	tests := []struct {
		name  string
		typed string
		// line is the line the error names, as "Line <n>:".
		line string
		want error
	}{
		{"open_basedir", "open_basedir = /", "Line 1:", errUnknownExtra},
		{"auto_prepend_file after a good line", "max_input_vars = 1\nauto_prepend_file = x", "Line 2:", errUnknownExtra},
		{"a line without the sign, after empty lines", "\n\nmax_input_vars", "Line 3:", errNoExtraLine},
		{"a section", "max_input_vars = 1\r\n[www]\r\nuser = root", "Line 2:", errNoExtraLine},
		{"a name twice", "max_input_vars = 1\n\nmax_input_vars = 2", "Line 3:", errExtraTwice},
		{"a value of another kind", "short_open_tag = On\nmax_input_vars = On", "Line 2:", errExtraWholeNumber},
		{"a switch in lower case", "short_open_tag = on", "Line 1:", errExtraSwitch},
		{"no value", "max_input_vars =", "Line 1:", errExtraWholeNumber},
		{"no name", "= 1", "Line 1:", errUnknownExtra},
		{"a second sign", "max_input_vars = 1 = 2", "Line 1:", errExtraWholeNumber},
		{"a comment after the value", "max_input_vars = 1 ; more", "Line 1:", errExtraWholeNumber},
		{"a quoted value", `date.timezone = "UTC"`, "Line 1:", errExtraTimezone},
		{"a variable in the value", "date.timezone = ${TZ}", "Line 1:", errExtraTimezone},
		{"a backslash at the line's end", `default_charset = UTF-8\`, "Line 1:", errExtraCharset},
		{"a lone carriage return between two settings", "max_input_vars = 1\rauto_prepend_file = x", "Line 1:", errExtraWholeNumber},
		{"a name in upper case", "MAX_INPUT_VARS = 1", "Line 1:", errUnknownExtra},
		{"a name with a key", "max_input_vars[x] = 1", "Line 1:", errUnknownExtra},
		{"a pool directive", "php_admin_value[open_basedir] = /", "Line 1:", errUnknownExtra},
		{"a setting the page has a field for", "memory_limit = 1024M", "Line 1:", errUnknownExtra},
	}
	for _, test := range tests {
		settings, err := ParseExtraLines(test.typed)
		if !errors.Is(err, test.want) || !strings.HasPrefix(err.Error(), test.line) || settings != nil {
			t.Errorf("%s: ParseExtraLines(%q) = %v, %v; want %q and %v", test.name, test.typed, settings, err, test.line, test.want)
		}
	}
}

func TestParseExtraLinesCap(t *testing.T) {
	line := "max_input_vars = 1\n"
	if _, err := ParseExtraLines(strings.Repeat(line, MaxExtraSettings+1)); !errors.Is(err, errExtraCount) {
		t.Errorf("ParseExtraLines of %d lines = %v, want %v", MaxExtraSettings+1, err, errExtraCount)
	}
	// Empty lines do not count: twenty-one lines with one setting among them are taken.
	if _, err := ParseExtraLines(strings.Repeat("\n", MaxExtraSettings) + line); err != nil {
		t.Errorf("ParseExtraLines of one setting after %d empty lines = %v, want it taken", MaxExtraSettings, err)
	}
}

// Rule: what the panel shows in a form is what it reads back from it: a stored size and stored
// extra settings come back from the form as they were.
func TestStoredPHPSettingsAreShownAsTheyAreRead(t *testing.T) {
	for _, megabytes := range []int{1, 16, 256, 1024} {
		if read, err := ParseUploadLimit(MegabytesText(megabytes)); err != nil || read != megabytes {
			t.Errorf("MegabytesText(%d) = %q, read back as %d, %v", megabytes, MegabytesText(megabytes), read, err)
		}
	}
	stored := []ExtraSetting{{"session.gc_maxlifetime", "7200"}, {"short_open_tag", "Off"}, {"date.timezone", "Europe/Amsterdam"}}
	const shown = "session.gc_maxlifetime = 7200\nshort_open_tag = Off\ndate.timezone = Europe/Amsterdam"
	if lines := ExtraLines(stored); lines != shown {
		t.Errorf("ExtraLines = %q, want %q", lines, shown)
	}
	if read, err := ParseExtraLines(shown); err != nil || !slices.Equal(read, stored) {
		t.Errorf("the shown lines are read back as %v, %v; want %v", read, err, stored)
	}
	if lines := ExtraLines(nil); lines != "" {
		t.Errorf("no settings are shown as %q, want an empty field", lines)
	}
}

// Rule: only the thirteen names of the plan may stand in an extra line; the page lists them by name.
func TestExtraSettingNamesAreListedByName(t *testing.T) {
	want := []string{
		"date.timezone", "default_charset", "default_socket_timeout", "error_reporting", "max_file_uploads", "max_input_time",
		"max_input_vars", "output_buffering", "session.cookie_httponly", "session.cookie_lifetime", "session.gc_maxlifetime",
		"session.use_strict_mode", "short_open_tag",
	}
	if names := ExtraSettingNames(); !slices.Equal(names, want) {
		t.Errorf("the names are\n%v, want\n%v", names, want)
	}
}

package settings

import (
	"fmt"
	"maps"
	"strconv"
	"time"
)

// Values is every setting as it stood at one moment. It does not change after it was handed out.
type Values struct {
	text map[Key]string
}

// freshInstall is what the settings are before anybody saved one.
func freshInstall() Values {
	text := make(map[Key]string, len(fields))
	for _, field := range fields {
		text[field.key] = field.fallback
	}
	return Values{text: text}
}

// with returns the values with some of them replaced.
func (values Values) with(changed map[Key]string) Values {
	text := maps.Clone(values.text)
	maps.Copy(text, changed)
	return Values{text: text}
}

// Text returns a setting as it is stored and as its form field holds it.
func (values Values) Text(key Key) string {
	return values.text[key]
}

// IsOn says whether a tick is set.
func (values Values) IsOn(key Key) bool {
	return values.text[key] == tickOn
}

// Number returns a number setting. Asking for a setting that is no number is a mistake in the
// program, so it stops the request loudly.
func (values Values) Number(key Key) int {
	number, err := strconv.Atoi(values.text[key])
	if err != nil {
		panic(fmt.Sprintf("settings: %q is not a number setting", key))
	}
	return number
}

// MonitoringSince is when milestone 11's schema step ran; the zero time when it is not stored.
func (values Values) MonitoringSince() time.Time {
	return values.moment(MonitoringSince)
}

// SecurityUpdateSince is when the count at 00:10 first found security updates waiting; the zero
// time while none wait.
func (values Values) SecurityUpdateSince() time.Time {
	return values.moment(SecurityUpdateSince)
}

// moment reads a moment the panel stores by itself; the zero time when it is empty.
func (values Values) moment(key Key) time.Time {
	seconds, err := strconv.ParseInt(values.text[key], 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(seconds, 0)
}

// Hostnames returns the names the panel answers under beside the loopback names: the hostname
// when one is set, and the previous hostname while it is kept.
func (values Values) Hostnames() []string {
	var names []string
	for _, key := range []Key{Hostname, PreviousHostname} {
		if name := values.text[key]; name != "" {
			names = append(names, name)
		}
	}
	return names
}

// ServerNames returns the server's own names: the names the panel answers under, and NS1 and
// NS2 when they are set. Whoever holds the zone above one of them answers for it.
func (values Values) ServerNames() []string {
	names := values.Hostnames()
	for _, key := range []Key{NameServer1, NameServer2} {
		if name := values.text[key]; name != "" {
			names = append(names, name)
		}
	}
	return names
}

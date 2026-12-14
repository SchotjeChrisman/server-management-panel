package carerules

import (
	"strings"
	"testing"
)

// Rule: the services are ten units, each with what it does and its package, the panel's own two
// left out; an action is start, stop or restart.
func TestServices(t *testing.T) {
	if len(Services) != 10 {
		t.Errorf("%d services, want 10", len(Services))
	}
	for _, unit := range []string{"panel-web.service", "panel-root.service", "apache2", "", "ssh.socket", "APACHE2.SERVICE"} {
		if _, isService := ServiceOf(unit); isService {
			t.Errorf("ServiceOf(%q) is a service", unit)
		}
	}
	for _, service := range Services {
		found, isService := ServiceOf(service.Unit)
		if !isService || found != service || !strings.HasSuffix(service.Unit, ".service") || service.Purpose == "" || service.Package == "" {
			t.Errorf("service %+v: found %+v, %v", service, found, isService)
		}
	}
	if service, _ := ServiceOf("exim4.service"); service.Package != "exim4-daemon-heavy" {
		t.Errorf("exim4's package = %q", service.Package)
	}
	for _, action := range []string{"start", "stop", "restart"} {
		if !IsServiceAction(action) {
			t.Errorf("IsServiceAction(%q) = false", action)
		}
	}
	for _, action := range []string{"", "reload", "kill", "mask", "Start", "start;reboot"} {
		if IsServiceAction(action) {
			t.Errorf("IsServiceAction(%q) = true", action)
		}
	}
}

// Rule: the logs are 15 keys, each read from exactly one of a file, a unit or the whole journal
// from a priority; the time choices are 0, 3600 and 86400; the search is 0 to 64 characters on
// one line.
func TestLogs(t *testing.T) {
	if len(Logs) != 15 {
		t.Errorf("%d logs, want 15", len(Logs))
	}
	for _, log := range Logs {
		places := 0
		for _, place := range []string{log.File, log.Unit, log.Priority} {
			if place != "" {
				places++
			}
		}
		found, isLog := LogOf(log.Key)
		if places != 1 || !isLog || found != log || log.Name == "" {
			t.Errorf("log %+v: %d places, found %+v", log, places, found)
		}
		if log.File != "" && !strings.HasPrefix(log.File, "/var/log/") {
			t.Errorf("log %s is read from %s, outside /var/log", log.Key, log.File)
		}
	}
	if log, _ := LogOf("system"); log.Priority != "warning" {
		t.Errorf("the system log = %+v", log)
	}
	for _, key := range []string{"", "site", "../etc/shadow", "/var/log/syslog", "SYSTEM"} {
		if _, isLog := LogOf(key); isLog {
			t.Errorf("LogOf(%q) is a log", key)
		}
	}
	for _, seconds := range []int{0, 3600, 86400} {
		if !IsLogSince(seconds) {
			t.Errorf("IsLogSince(%d) = false", seconds)
		}
	}
	for _, seconds := range []int{-1, 1, 7200, 604800} {
		if IsLogSince(seconds) {
			t.Errorf("IsLogSince(%d) = true", seconds)
		}
	}
	for _, text := range []string{"", "error", "--grep=x", strings.Repeat("a", MaxLogSearchCharacters)} {
		if err := CheckLogSearch(text); err != nil {
			t.Errorf("CheckLogSearch(%q) = %v", text, err)
		}
	}
	for _, text := range []string{"a\nb", "a\x00", strings.Repeat("a", MaxLogSearchCharacters+1)} {
		if err := CheckLogSearch(text); err == nil {
			t.Errorf("CheckLogSearch(%q) taken", text)
		}
	}
}

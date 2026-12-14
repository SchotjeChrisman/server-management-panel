package logparse

import "testing"

// Rule: the "?auto" answer of the status page counts the busy and the idle workers in lines of
// their own; both must be there.
func TestParseServerStatus(t *testing.T) {
	// The lines Apache 2.4.66 answered with ExtendedStatus Off, cut short.
	answer := "localhost\nServerVersion: Apache/2.4.66 (Ubuntu)\nServerMPM: event\nUptime: 4711\n" +
		"BusyWorkers: 1\nIdleWorkers: 49\nScoreboard: _W________\n"
	if got, isAnswer := ParseServerStatus(answer); !isAnswer || got != (WebWorkers{Busy: 1, Idle: 49}) {
		t.Errorf("ParseServerStatus = %+v, %v; want 1 busy, 49 idle", got, isAnswer)
	}
	if got, isAnswer := ParseServerStatus("BusyWorkers: 22\r\nIdleWorkers: 128\r\n"); !isAnswer || got != (WebWorkers{Busy: 22, Idle: 128}) {
		t.Errorf("with CR LF: %+v, %v", got, isAnswer)
	}
	refused := map[string]string{
		"no idle count":   "BusyWorkers: 1\n",
		"no busy count":   "IdleWorkers: 49\n",
		"a sign":          "BusyWorkers: -1\nIdleWorkers: 49\n",
		"a word":          "BusyWorkers: one\nIdleWorkers: 49\n",
		"a page instead":  "<html><body>BusyWorkers 1 IdleWorkers 49</body></html>",
		"nothing at all":  "",
		"too many digits": "BusyWorkers: 1234567890123456789\nIdleWorkers: 49\n",
	}
	for what, answer := range refused {
		if got, isAnswer := ParseServerStatus(answer); isAnswer {
			t.Errorf("%s: taken as %+v", what, got)
		}
	}
}

// Rule: the number is that of a line "MaxRequestWorkers <number>", indented or not; a comment is
// no such line.
func TestParseMaxRequestWorkers(t *testing.T) {
	// mods-available/mpm_event.conf as Ubuntu 26.04 ships it, its comment cut short.
	shipped := "# event MPM\n# MaxRequestWorkers: maximum number of worker threads\n<IfModule mpm_event_module>\n" +
		"\tStartServers\t\t\t 2\n\tMinSpareThreads\t\t 25\n\tMaxSpareThreads\t\t 75\n\tThreadLimit\t\t\t 64\n" +
		"\tThreadsPerChild\t\t 25\n\tMaxRequestWorkers\t  150\n\tMaxConnectionsPerChild   0\n</IfModule>\n"
	if got, isThere := ParseMaxRequestWorkers(shipped); !isThere || got != 150 {
		t.Errorf("ParseMaxRequestWorkers(shipped) = %d, %v; want 150", got, isThere)
	}
	without := map[string]string{
		"no such line":   "<IfModule mpm_event_module>\n\tStartServers 2\n</IfModule>\n",
		"commented out":  "#\tMaxRequestWorkers\t  150\n",
		"no number":      "MaxRequestWorkers\n",
		"not a number":   "MaxRequestWorkers many\n",
		"two numbers":    "MaxRequestWorkers 150 200\n",
		"an empty file":  "",
		"another prefix": "ServerLimitMaxRequestWorkers 150\n",
	}
	for what, file := range without {
		if got, isThere := ParseMaxRequestWorkers(file); isThere {
			t.Errorf("%s: read as %d", what, got)
		}
	}
}

package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"serverpanel/internal/logparse"
)

const testStatusPath = "/0123456789abcdef0123456789abcdef"

// statusListener answers the secret path with "?auto" as Apache's status page does, and every
// other request with 403.
func statusListener(t *testing.T) *httptest.Server {
	t.Helper()
	listener := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != testStatusPath || r.URL.RawQuery != "auto" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		w.Write([]byte("localhost\nServerVersion: Apache/2.4.66 (Ubuntu)\nBusyWorkers: 1\nIdleWorkers: 49\n"))
	}))
	t.Cleanup(listener.Close)
	return listener
}

func pathFileOf(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "web-status-path")
	if err := os.WriteFile(path, []byte(content), 0o640); err != nil {
		t.Fatal(err)
	}
	return path
}

// Rule: the workers come from the path the install step wrote, asked with "?auto".
func TestTheWebServersWorkersAreReadFromItsStatusPage(t *testing.T) {
	t.Parallel()
	listener := statusListener(t)
	reader := newWebWorkersReader(listener.Listener.Addr().String(), pathFileOf(t, testStatusPath+"\n"))
	workers, err := reader.read(context.Background())
	if err != nil || workers != (logparse.WebWorkers{Busy: 1, Idle: 49}) {
		t.Errorf("read = %+v, %v; want 1 busy, 49 idle", workers, err)
	}
}

// Rule: a path file that does not hold "/" and 32 hexadecimal digits is not asked; a page that
// answers otherwise than 200 with the two counts has no workers.
func TestAStatusPageThatCannotBeTrustedHasNoWorkers(t *testing.T) {
	t.Parallel()
	listener := statusListener(t)
	for what, content := range map[string]string{
		"another path":     "/fedcba9876543210fedcba9876543210\n",
		"a path elsewhere": "@evil.example/0123456789abcdef0123456789abcdef\n",
		"a short path":     "/0123\n",
		"capital letters":  "/0123456789ABCDEF0123456789ABCDEF\n",
		"an empty file":    "",
	} {
		reader := newWebWorkersReader(listener.Listener.Addr().String(), pathFileOf(t, content))
		if workers, err := reader.read(context.Background()); err == nil {
			t.Errorf("%s: read %+v", what, workers)
		}
	}
	missing := newWebWorkersReader(listener.Listener.Addr().String(), filepath.Join(t.TempDir(), "missing"))
	if _, err := missing.read(context.Background()); err == nil {
		t.Error("read without the path file")
	}
}

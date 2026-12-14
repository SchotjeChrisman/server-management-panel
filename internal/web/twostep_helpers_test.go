package web

import (
	"context"
	"maps"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/settings"
	"serverpanel/internal/totp"
)

// testClock is the clock the tests of signing in pass to the panel and move by hand.
type testClock struct {
	mutex sync.Mutex
	now   time.Time
}

// newTestClock starts after the moment the populated panel's accounts were made, because a
// session counts only when it began after its account's last change.
func newTestClock() *testClock {
	return &testClock{now: time.Now().Add(time.Hour)}
}

func (clock *testClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *testClock) advance(duration time.Duration) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = clock.now.Add(duration)
}

// nextCode moves the clock on by one step of 30 seconds and returns the code an authenticator
// app with this key shows then: a step that was used is not taken again.
func (clock *testClock) nextCode(key []byte) string {
	clock.advance(30 * time.Second)
	return totp.Code(key, totp.Step(clock.Now()), totp.Digits)
}

// The browsers of these tests, by the User-Agent header they send.
const (
	firefoxOnLinux = "Mozilla/5.0 (X11; Linux x86_64; rv:140.0) Gecko/20100101 Firefox/140.0"
	safariOnIPhone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1"
)

// turnOnTwoStep turns two-step sign-in on for an account as its page does, and returns the key
// of its authenticator app and the recovery codes. It ends the sessions the account had.
func (panel *testPanel) turnOnTwoStep(clock *testClock, username string) (key []byte, recoveryCodes []string) {
	panel.t.Helper()
	ctx := context.Background()
	if err := panel.sessions.StartTwoStep(ctx, username); err != nil {
		panel.t.Fatal(err)
	}
	state, err := panel.sessions.TwoStep(ctx, username)
	if err != nil {
		panel.t.Fatal(err)
	}
	key = state.KeyBeingSetUp
	const noSessionToKeep = ""
	recoveryCodes, err = panel.sessions.TurnOnTwoStep(ctx, username, noSessionToKeep, passwordOf(username), clock.nextCode(key))
	if err != nil {
		panel.t.Fatal(err)
	}
	return key, recoveryCodes
}

func (panel *testPanel) hasTwoStepOn(username string) bool {
	panel.t.Helper()
	state, err := panel.sessions.TwoStep(context.Background(), username)
	if err != nil {
		panel.t.Fatal(err)
	}
	return state.IsOn
}

// setServerSettings saves the server card of Administrator settings as a fresh install has it,
// but for the settings given. The hostname stays the test panel's.
func (panel *testPanel) setServerSettings(changed map[settings.Key]string) {
	panel.t.Helper()
	typed := map[settings.Key]string{
		settings.Hostname:                 panelHostname,
		settings.TimeoutSeconds:           "20",
		settings.SessionTimeoutMinutes:    "60",
		settings.MaxUploadBytes:           "10485760",
		settings.ApacheLogBackups:         "3",
		settings.FailedSignInsBeforeBlock: "10",
		settings.PartitionWarningPercent:  "90",
		settings.PartitionCheckEvery:      settings.EveryDay,
	}
	maps.Copy(typed, changed)
	if err := panel.settings.Save(context.Background(), settings.CardServer, typed); err != nil {
		panel.t.Fatal(err)
	}
}

func credentialsOf(username string) url.Values {
	return url.Values{"username": {username}, "password": {passwordOf(username)}}
}

// wantCookie fails the test unless the answer sets a cookie of this name the way the panel sets
// all of its cookies, and returns it.
func wantCookie(t *testing.T, cookies []*http.Cookie, name string) *http.Cookie {
	t.Helper()
	for _, cookie := range cookies {
		if cookie.Name != name {
			continue
		}
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" {
			t.Errorf("the cookie is %q, want Secure, HttpOnly, SameSite=Lax, Path=/ and no Domain", cookie.String())
		}
		return cookie
	}
	t.Fatalf("the answer sets no cookie named %s", name)
	return nil
}

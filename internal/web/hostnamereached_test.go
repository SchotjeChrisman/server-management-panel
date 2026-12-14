package web

import (
	"net/http"
	"net/url"
	"testing"

	"serverpanel/internal/settings"
)

// The proof that a new hostname reaches the panel is an admin who has signed in under it. With
// two-step sign-in that is the second step, not the password; signing in as another account is
// no sign-in of an admin at all.
func TestNewHostnameIsReachedByTheSecondStepAndNotBySignInAs(t *testing.T) {
	t.Parallel()
	const newName = "new.example.com"
	secondSteps := map[string]func(clock *testClock, key []byte, recoveryCodes []string) (path string, fields url.Values){
		"a code": func(clock *testClock, key []byte, _ []string) (string, url.Values) {
			return "/sign-in/code", url.Values{"code": {clock.nextCode(key)}}
		},
		"a recovery code": func(_ *testClock, _ []byte, recoveryCodes []string) (string, url.Values) {
			return "/sign-in/recovery-code", url.Values{"recovery_code": {recoveryCodes[0]}}
		},
	}
	for name, secondStep := range secondSteps {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			clock := newTestClock()
			panel := newPopulatedPanelAt(t, clock)
			key, recoveryCodes := panel.turnOnTwoStep(clock, "second")
			panel.setServerSettings(map[settings.Key]string{settings.Hostname: newName})
			oldNameAnswers := func() bool {
				return panel.newVisitor().getAs(panelHostname, publicAddress, "/sign-in").Code == http.StatusOK
			}
			underNewName := func(visitor *visitor, path string, fields url.Values, wantPath string) {
				t.Helper()
				request := formRequest(path, fields)
				request.Host = newName
				wantRedirect(t, visitor.send(request), wantPath)
			}

			boss := panel.newVisitor()
			boss.signIn("boss")
			underNewName(boss, "/admin/resellers/hostco/sign-in-as", nil, "/")
			if boss.signedInAs() != "hostco" || !oldNameAnswers() {
				t.Fatal("an admin signing in as a reseller under the new name counted as proof that the name reaches the panel")
			}

			second := panel.newVisitor()
			underNewName(second, "/sign-in", credentialsOf("second"), "/sign-in/code")
			if !oldNameAnswers() {
				t.Fatal("the password of an admin who has not given the second step counted as proof")
			}
			path, fields := secondStep(clock, key, recoveryCodes)
			underNewName(second, path, fields, "/")
			if oldNameAnswers() {
				t.Error("the old name still answers after an admin finished signing in under the new one")
			}
		})
	}
}

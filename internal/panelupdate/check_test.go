package panelupdate

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/releaserules"
)

func TestCheckOffersTheNewestStable(t *testing.T) {
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1), test.release("0.12.0-beta.1", 3000, 1), test.release("0.9.0", 900, 1))
	outcome := test.check()
	if outcome.Kind != Available || outcome.Release.Version.Text != "0.11.0" || outcome.By != "chris" || !outcome.Moment.Equal(test.clock.read()) {
		t.Fatalf("outcome: %+v", outcome)
	}
	test.channel = releaserules.Testing
	if outcome := test.check(); outcome.Kind != Available || outcome.Release.Version.Text != "0.12.0-beta.1" {
		t.Errorf("Testing: %+v", outcome)
	}
}

func TestEveryRequestCarriesTheTwoHeadersAndNothingElse(t *testing.T) {
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1))
	test.check()
	if test.stand.requestCount() != 3 {
		t.Fatalf("%d requests, want the list and the two small files", test.stand.requestCount())
	}
	for _, request := range test.stand.requests {
		if request.Header.Get("User-Agent") != "server-panel" || request.Header.Get("Accept-Encoding") != "" || request.Header.Get("Cookie") != "" || request.Header.Get("Authorization") != "" {
			t.Errorf("%s carried %v", request.URL, request.Header)
		}
		wantAccept := "application/vnd.github+json"
		if strings.Contains(request.URL.Path, "/assets/") {
			wantAccept = "application/octet-stream"
		}
		if request.Header.Get("Accept") != wantAccept || len(request.Header) != 2 {
			t.Errorf("%s carried %v", request.URL, request.Header)
		}
	}
}

func TestNoKeyOrNoRepositoryAsksNothing(t *testing.T) {
	public, private := newTestKey(t)
	for name, test := range map[string]*testService{
		"no key":        newTestServiceWith(t, nil, private, testRepository),
		"no repository": newTestServiceWith(t, public, private, ""),
	} {
		test.stand.set(test.release("0.11.0", 2000, 1))
		want := ErrNoKey
		if name == "no repository" {
			want = ErrNoRepository
		}
		if _, err := test.Check(context.Background(), "chris"); !errors.Is(err, want) {
			t.Errorf("%s: Check: %v", name, err)
		}
		if err := test.Update(context.Background(), "0.11.0", test.watcher("x")); !errors.Is(err, want) {
			t.Errorf("%s: Update: %v", name, err)
		}
		test.automatic = true
		test.Look(context.Background(), test.watcher)
		if test.stand.requestCount() != 0 {
			t.Errorf("%s: %d requests reached GitHub", name, test.stand.requestCount())
		}
	}
}

func TestAListOverTwoPagesIsReadWhole(t *testing.T) {
	test := newTestService(t)
	var releases []testRelease
	for number := 1; number <= 150; number++ {
		releases = append(releases, testRelease{tag: "v0.12.0-alpha." + strconv.Itoa(number)})
	}
	test.stand.set(append(releases, test.release("0.11.0", 2000, 1))...)
	if outcome := test.check(); outcome.Kind != Available || outcome.Release.Version.Text != "0.11.0" {
		t.Errorf("outcome: %+v", outcome)
	}
}

func TestAnEleventhPageIsNotRead(t *testing.T) {
	test := newTestService(t)
	test.stand.perPage = 1
	var releases []testRelease
	for number := 1; number <= 10; number++ {
		releases = append(releases, testRelease{tag: "v0.12.0-alpha." + strconv.Itoa(number)})
	}
	test.stand.set(append(releases, test.release("0.11.0", 2000, 1))...)
	if outcome := test.check(); outcome.Kind != NoRelease {
		t.Errorf("outcome: %+v", outcome)
	}
	if test.stand.requestCount() != 10 {
		t.Errorf("%d pages were read", test.stand.requestCount())
	}
}

func TestANextPageOnAnotherHostIsNotFollowed(t *testing.T) {
	test := newTestService(t)
	test.stand.answer = func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Get("page") != "" {
			t.Error("the next page on another host was asked for")
		}
		w.Header().Set("Link", `<https://example.net/repos/owner/panel/releases?page=2>; rel="next"`)
		w.Write([]byte("[]"))
		return true
	}
	if outcome := test.check(); outcome.Kind != NoRelease || test.stand.requestCount() != 1 {
		t.Errorf("outcome: %+v, %d requests", outcome, test.stand.requestCount())
	}
}

func TestAnswersGitHubShouldNotGive(t *testing.T) {
	big := strings.Repeat(" ", maxPageBytes) + "[]"
	tests := map[string]struct {
		answer func(w http.ResponseWriter, r *http.Request)
		want   string
	}{
		"status 403":      {func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) }, "GitHub Releases could not be reached: status 403."},
		"not a list":      {func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"message":"x"}`)) }, "GitHub Releases could not be reached: the answer was not a list of releases."},
		"over the bound":  {func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(big)) }, "GitHub Releases could not be reached: the answer was too large."},
		"to http://":      {redirectTo("http://example.net/"), "GitHub Releases could not be reached: a redirect was refused."},
		"to 127.0.0.1":    {redirectTo("https://127.0.0.1:1/"), "GitHub Releases could not be reached: an address that is not public was refused."},
		"fourth redirect": {redirectAgain, "GitHub Releases could not be reached: a redirect was refused."},
	}
	for name, each := range tests {
		test := newTestService(t)
		test.stand.answer = func(w http.ResponseWriter, r *http.Request) bool {
			each.answer(w, r)
			return true
		}
		if outcome := test.check(); outcome.Kind != Unreachable || outcome.Reason != each.want {
			t.Errorf("%s: %+v", name, outcome)
		}
	}
}

func redirectTo(address string) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, address, http.StatusFound)
	}
}

// redirectAgain sends every request on to the same path with one more step counted.
func redirectAgain(w http.ResponseWriter, r *http.Request) {
	step, _ := strconv.Atoi(r.URL.Query().Get("step"))
	http.Redirect(w, r, r.URL.Path+"?step="+strconv.Itoa(step+1), http.StatusFound)
}

func TestThreeRedirectsAreFollowed(t *testing.T) {
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1))
	test.stand.answer = func(w http.ResponseWriter, r *http.Request) bool {
		step, _ := strconv.Atoi(r.URL.Query().Get("step"))
		if !strings.Contains(r.URL.Path, "/assets/") || step == 3 {
			return false
		}
		query := r.URL.Query()
		query.Set("step", strconv.Itoa(step+1))
		http.Redirect(w, r, r.URL.Path+"?"+query.Encode(), http.StatusFound)
		return true
	}
	if outcome := test.check(); outcome.Kind != Available {
		t.Errorf("outcome: %+v", outcome)
	}
}

func TestAFileOfAnotherSizeThanListedIsRefused(t *testing.T) {
	test := newTestService(t)
	release := test.release("0.11.0", 2000, 1)
	release.sizes = map[string]int64{releaserules.SumsName: int64(len(release.files[releaserules.SumsName])) + 1}
	test.stand.set(release)
	if outcome := test.check(); outcome.Kind != Unreachable || !strings.Contains(outcome.Reason, "the size the list gives") {
		t.Errorf("outcome: %+v", outcome)
	}
}

func TestASumsFileThatFailsItsChecksIsNotOffered(t *testing.T) {
	test := newTestService(t)
	_, otherKey := newTestKey(t)
	test.stand.set(signedRelease(t, otherKey, "0.11.0", 2000, 1))
	want := "The release 0.11.0 was not offered: its signature does not match the panel's release key."
	if outcome := test.check(); outcome.Kind != Refused || outcome.Reason != want {
		t.Errorf("outcome: %+v", outcome)
	}
}

func TestOutcomesAgainstTheRunningBuild(t *testing.T) {
	tests := []struct {
		name    string
		release func(test *testService) testRelease
		want    Kind
	}{
		{"the same version", func(test *testService) testRelease { return test.release("0.10.0", 1000, 1) }, UpToDate},
		{"an older version", func(test *testService) testRelease { return test.release("0.9.0", 900, 1) }, NewerThanChannel},
		{"built before", func(test *testService) testRelease { return test.release("0.11.0", 999, 1) }, NewerThanChannel},
		{"a higher deploy number", func(test *testService) testRelease { return test.release("0.11.0", 2000, 2) }, NeedsInstallSteps},
	}
	for _, each := range tests {
		test := newTestService(t)
		test.stand.set(each.release(test))
		if outcome := test.check(); outcome.Kind != each.want {
			t.Errorf("%s: %+v", each.name, outcome)
		}
	}
	empty := newTestService(t)
	if outcome := empty.check(); outcome.Kind != NoRelease {
		t.Errorf("no release: %+v", outcome)
	}
}

func TestABuildByHandAsksNothing(t *testing.T) {
	test := newTestService(t)
	test.reach.Own = releaserules.Build{Version: releaserules.DevVersion}
	test.stand.set(test.release("0.11.0", 2000, 1))
	if outcome := test.check(); outcome.Kind != BuiltByHand || test.stand.requestCount() != 0 {
		t.Errorf("outcome: %+v, %d requests", outcome, test.stand.requestCount())
	}
}

func TestACheckWithinAMinuteShowsTheLastOutcomeAgain(t *testing.T) {
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1))
	first := test.check()
	test.stand.set(test.release("0.12.0", 3000, 1))
	test.clock.pass(59 * time.Second)
	if again := test.check(); again.Release.Version.Text != "0.11.0" || !again.Moment.Equal(first.Moment) || test.stand.requestCount() != 3 {
		t.Errorf("within the minute: %+v, %d requests", again, test.stand.requestCount())
	}
	test.clock.pass(time.Second)
	if later := test.check(); later.Release.Version.Text != "0.12.0" {
		t.Errorf("after the minute: %+v", later)
	}
}

func TestAChannelChangeForgetsTheOutcome(t *testing.T) {
	test := newTestService(t)
	test.stand.set(test.release("0.11.0", 2000, 1))
	test.check()
	test.channel = releaserules.Testing
	if outcome := test.LastCheck(); outcome.Kind != NotChecked {
		t.Errorf("after the change: %+v", outcome)
	}
	test.channel = releaserules.Stable
	test.ForgetCheck()
	if outcome := test.LastCheck(); outcome.Kind != NotChecked {
		t.Errorf("after the change back: %+v", outcome)
	}
}

func TestAReleaseThatNeedsItsInstallStepsIsToldOncePerRelease(t *testing.T) {
	test := newTestService(t)
	test.automatic = true
	test.stand.set(test.release("0.12.0", 2000, 2))
	test.check()
	test.clock.pass(time.Minute)
	test.check()
	messages := test.messages()
	want := "0.12.0 needs its install steps run by hand: read its README. https://github.com/owner/panel/releases/tag/v0.12.0"
	if len(messages) != 1 || messages[0].text != want {
		t.Fatalf("messages: %+v", messages)
	}
	test.stand.set(test.release("0.13.0", 3000, 2))
	test.clock.pass(time.Minute)
	test.check()
	if len(test.messages()) != 2 {
		t.Errorf("messages: %+v", test.messages())
	}
	quiet := newTestService(t)
	quiet.stand.set(quiet.release("0.12.0", 2000, 2))
	quiet.check()
	if len(quiet.messages()) != 0 {
		t.Errorf("a message without the automatic tick: %+v", quiet.messages())
	}
}

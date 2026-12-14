package certificates

import (
	"slices"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

const hostname = "web-01.example.net"

// hostnameFacts are the facts of a pair for the hostname that ends in so many days.
func hostnameFacts(fingerprint string, isSelfSigned bool, endsIn time.Duration) rootapi.CertificateFacts {
	return rootapi.CertificateFacts{
		Fingerprint: fingerprint, IssuedBy: "Test Authority", Names: []string{hostname},
		ValidFromUnix: now.Add(-time.Hour).Unix(), ValidUntilUnix: now.Add(endsIn).Unix(), IsSelfSigned: isSelfSigned,
	}
}

var (
	selfSigned  = hostnameFacts("self-signed", true, 365*24*time.Hour)
	notDueYet   = hostnameFacts("not due", false, 31*24*time.Hour)
	dueInAMonth = hostnameFacts("due", false, 30*24*time.Hour)
)

// hostnameFixture is the fixture whose hostname points at the server, with the two pairs noted
// as the root service kept them, and Let's Encrypt answering each request with a new pair.
func hostnameFixture(t *testing.T, server, panel rootapi.CertificateFacts) *fixture {
	t.Helper()
	fixture := newFixture(t, hostname)
	fixture.domains.pointingHere = []string{hostname}
	fixture.notePairs(server, panel)
	fixture.rootService.serverFacts = map[string]rootapi.CertificateFacts{
		rootapi.PairServer: hostnameFacts("new server", false, 90*24*time.Hour),
		rootapi.PairPanel:  hostnameFacts("new panel", false, 90*24*time.Hour),
	}
	return fixture
}

func (fixture *fixture) notePairs(server, panel rootapi.CertificateFacts) {
	fixture.t.Helper()
	for row, facts := range map[string]rootapi.CertificateFacts{serversPairRow: server, panelsPairRow: panel} {
		if err := fixture.service.noteServerPair(ctx, row, facts); err != nil {
			fixture.t.Fatal(err)
		}
	}
}

func (fixture *fixture) serverCertificate() ServerCertificate {
	fixture.t.Helper()
	certificate, err := fixture.service.ServerCertificate(ctx)
	if err != nil {
		fixture.t.Fatal(err)
	}
	return certificate
}

// dueTry returns the try the panel makes by itself, failing the test when there is none.
func (fixture *fixture) dueTry() ServerTry {
	fixture.t.Helper()
	try, isDue, err := fixture.service.DueServerTry(ctx)
	if err != nil || !isDue {
		fixture.t.Fatalf("no try is due: %v", err)
	}
	return try
}

func (fixture *fixture) wantNoTryDue() {
	fixture.t.Helper()
	if try, isDue, err := fixture.service.DueServerTry(ctx); err != nil || isDue {
		fixture.t.Errorf("a try of %v is due (%v), want none", try.pairs, err)
	}
}

// Rule: a try asks for each pair that is due, the server's first, and never for one that is
// not; a pair is due while it does not cover the hostname, signed itself, or is within 30 days
// of its end. The entry is "Renew" when a pair from Let's Encrypt is replaced, else "Request".
func TestATryAsksForThePairsThatAreDue(t *testing.T) {
	tests := []struct {
		about         string
		server, panel rootapi.CertificateFacts
		wantAsked     []string
		wantWhat      string
	}{
		{"both self-signed", selfSigned, selfSigned,
			[]string{"request_server_certificate web-01.example.net server", "request_server_certificate web-01.example.net panel", "reload_web_server"},
			"Request certificate for web-01.example.net"},
		{"the panel's within 30 days", notDueYet, dueInAMonth,
			[]string{"request_server_certificate web-01.example.net panel", "reload_web_server"}, "Renew certificate for web-01.example.net"},
		{"the server's for another name", withNames(hostnameFacts("old", false, 90*24*time.Hour), "old.example.net"), notDueYet,
			[]string{"request_server_certificate web-01.example.net server", "reload_web_server"}, "Renew certificate for web-01.example.net"},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			fixture := hostnameFixture(t, test.server, test.panel)
			told := &watcher{}

			try := fixture.dueTry()
			err := fixture.service.RequestServerCertificate(ctx, told, try, false)

			if err != nil {
				t.Fatal(err)
			}
			if try.What() != test.wantWhat {
				t.Errorf("the entry is %q, want %q", try.What(), test.wantWhat)
			}
			fixture.wantAsked(test.wantAsked...)
			if told.steps[0] != checkHostnamePhrase || told.steps[len(told.steps)-1] != reloadPhrase {
				t.Errorf("the steps are %q", told.steps)
			}
			certificate := fixture.serverCertificate()
			for row, pair := range map[string]ServerPair{serversPairRow: certificate.Server, panelsPairRow: certificate.Panel} {
				wasAsked := slices.Contains(test.wantAsked, "request_server_certificate web-01.example.net "+row)
				if isNew := pair.Facts.Fingerprint == "new "+row; isNew != wasAsked {
					t.Errorf("the %s pair is noted as %q", row, pair.Facts.Fingerprint)
				}
				if wasAsked != pair.Try.Moment.Equal(now) || pair.Try.HasFailed {
					t.Errorf("the %s pair's try is noted as %+v", row, pair.Try)
				}
			}
			if wantReads := 1; slices.Contains(test.wantAsked, "request_server_certificate web-01.example.net panel") != (fixture.panelReads == wantReads) {
				t.Errorf("panel-web read its pair %d times", fixture.panelReads)
			}
			if tries := fixture.countedTries(); !slices.Equal(tries, []string{"  false"}) {
				t.Errorf("counted %q, want one try of the panel's for the server", tries)
			}
		})
	}
	fixture := hostnameFixture(t, notDueYet, notDueYet)
	fixture.wantNoTryDue()
}

func withNames(facts rootapi.CertificateFacts, names ...string) rootapi.CertificateFacts {
	facts.Names = names
	return facts
}

// Rule: the panel makes no try by itself while no hostname is set, while the hostname does not
// point at this server, and for a pair it tried in the last 24 hours; a person's try is not held
// back by the 24 hours.
func TestThePanelTriesOnlyWhenTheHostnamePointsHereAndOnceADay(t *testing.T) {
	newFixture(t, "").wantNoTryDue()

	notPointing := hostnameFixture(t, selfSigned, selfSigned)
	notPointing.domains.pointingHere = nil
	notPointing.wantNoTryDue()

	tried := hostnameFixture(t, selfSigned, selfSigned)
	if err := tried.service.noteServerTry(ctx, serversPairRow, Try{Moment: now.Add(-23 * time.Hour), HasFailed: true}); err != nil {
		t.Fatal(err)
	}
	if try := tried.dueTry(); !slices.Equal(try.pairs, []string{panelsPairRow}) {
		t.Errorf("the try asks for %q, want the panel's pair alone", try.pairs)
	}
	if try, err := tried.service.ServerTryNow(ctx); err != nil || len(try.pairs) != 2 {
		t.Errorf("a person's try asks for %q (%v), want both pairs", try.pairs, err)
	}
	if err := tried.service.noteServerTry(ctx, serversPairRow, Try{Moment: now.Add(-24 * time.Hour), HasFailed: true}); err != nil {
		t.Fatal(err)
	}
	if try := tried.dueTry(); len(try.pairs) != 2 {
		t.Errorf("after 24 hours the try asks for %q, want both pairs", try.pairs)
	}
}

// Rule: when the request of the server's pair fails, the panel's is not asked, the server's
// stays as stored, its row notes the failed try with certbot's lines, and the next person's try
// asks for both again.
func TestAFailedRequestLeavesThePairAsItWas(t *testing.T) {
	fixture := hostnameFixture(t, selfSigned, selfSigned)
	fixture.rootService.failures[rootapi.RequestServerCertificate] = &rootapi.RefusedError{Reason: rootapi.CodeFailed}
	told := &watcher{}

	err := fixture.service.RequestServerCertificate(ctx, told, fixture.dueTry(), false)

	wantFieldError(t, err, "", "Let's Encrypt did not issue the certificate.")
	fixture.wantAsked("request_server_certificate web-01.example.net server")
	certificate := fixture.serverCertificate()
	if certificate.Server.Facts.Fingerprint != "self-signed" || !certificate.Server.Try.HasFailed ||
		!slices.Equal(certificate.Server.Try.Output, []string{"checked the request", "the reason of request_server_certificate"}) {
		t.Errorf("the server's pair is noted as %+v", certificate.Server)
	}
	if !certificate.LastTry().HasFailed || !certificate.Panel.Try.Moment.IsZero() || !told.hasFailed {
		t.Errorf("the panel's pair is noted as %+v and the job failed %v", certificate.Panel, told.hasFailed)
	}
	if tries := fixture.countedTries(); len(tries) != 1 {
		t.Errorf("counted %q, want the failed try", tries)
	}
}

// Rule: a request the root service answers too_many, or exists, sent nothing: it is not noted,
// does not count, and the next look takes it up again. One answered unreachable is noted, so the
// panel asks once a day, and does not count for the brake.
func TestARequestThatSentNothingIsNoTry(t *testing.T) {
	tests := []struct {
		code       string
		want       string
		isNoted    bool
		wantCounts int
	}{
		{rootapi.CodeTooMany, "Let's Encrypt was asked too often from this server in the last hour. Try again later.", false, 0},
		{rootapi.CodeExists, "The certificate is from Let's Encrypt and not due for renewal yet.", false, 0},
		{rootapi.CodeUnreachable, "Let's Encrypt is not set up on this server.", true, 0},
	}
	for _, test := range tests {
		t.Run(test.code, func(t *testing.T) {
			fixture := hostnameFixture(t, selfSigned, selfSigned)
			fixture.rootService.failures[rootapi.RequestServerCertificate] = &rootapi.RefusedError{Reason: test.code}

			err := fixture.service.RequestServerCertificate(ctx, nil, fixture.dueTry(), true)

			wantFieldError(t, err, "", test.want)
			if isNoted := !fixture.serverCertificate().Server.Try.Moment.IsZero(); isNoted != test.isNoted {
				t.Errorf("the try is noted: %v", isNoted)
			}
			if tries := fixture.countedTries(); len(tries) != test.wantCounts {
				t.Errorf("counted %q", tries)
			}
		})
	}
}

// Rule: "Request a certificate now" is refused while no hostname is set, while the hostname does
// not point at this server, while neither pair is due, and at the 6th try a person started for
// the server within 7 days; tries for a domain do not count for it.
func TestRequestNowIsRefusedWithItsReason(t *testing.T) {
	_, err := newFixture(t, "").service.ServerTryNow(ctx)
	wantFieldError(t, err, "", "Set the server's hostname first.")

	notPointing := hostnameFixture(t, selfSigned, selfSigned)
	notPointing.domains.pointingHere = nil
	_, err = notPointing.service.ServerTryNow(ctx)
	wantFieldError(t, err, "", "web-01.example.net does not point at this server.")

	_, err = hostnameFixture(t, notDueYet, notDueYet).service.ServerTryNow(ctx)
	wantFieldError(t, err, "", "The certificate is from Let's Encrypt and not due for renewal yet.")

	braked := hostnameFixture(t, selfSigned, selfSigned)
	braked.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES (?, ?, ?, 1)", sallyDomain, sally, now.Unix())
	braked.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES ('', '', ?, 0)", now.Unix())
	for day := range 4 {
		braked.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES ('', '', ?, 1)", now.Add(-time.Duration(day+1)*24*time.Hour).Unix())
	}
	if _, err := braked.service.ServerTryNow(ctx); err != nil {
		t.Fatalf("the 5th try was refused: %v", err)
	}
	if err := braked.service.RequestServerCertificate(ctx, nil, braked.dueTry(), true); err != nil {
		t.Fatal(err)
	}
	braked.notePairs(selfSigned, selfSigned)

	_, err = braked.service.ServerTryNow(ctx)

	wantFieldError(t, err, "", "Let's Encrypt was asked 5 times for web-01.example.net in the last 7 days. Try again on 15 December 2026.")
}

// Rule: a pair keep_server_certificate makes anew forgets the last try, so that the try after the
// save of a new hostname is not held back by the 24 hours of one for the old name.
func TestAPairMadeAnewForgetsTheLastTry(t *testing.T) {
	fixture := hostnameFixture(t, selfSigned, selfSigned)
	for _, row := range []string{serversPairRow, panelsPairRow} {
		if err := fixture.service.noteServerTry(ctx, row, Try{Moment: now.Add(-time.Hour), HasFailed: true}); err != nil {
			t.Fatal(err)
		}
	}
	fixture.wantNoTryDue()
	fixture.rootService.keptPairs = rootapi.ServerCertificates{
		Server: rootapi.KeptPair{Facts: selfSigned, IsNew: true}, Panel: rootapi.KeptPair{Facts: selfSigned},
	}

	if err := fixture.service.KeepServerCertificate(ctx, nil); err != nil {
		t.Fatal(err)
	}

	certificate := fixture.serverCertificate()
	if !certificate.Server.Try.Moment.IsZero() || certificate.Server.Try.HasFailed || !certificate.Panel.Try.HasFailed {
		t.Errorf("the tries are %+v and %+v, want the server's forgotten alone", certificate.Server.Try, certificate.Panel.Try)
	}
	if try := fixture.dueTry(); !slices.Equal(try.pairs, []string{serversPairRow}) {
		t.Errorf("the try asks for %q", try.pairs)
	}
}

// Rule: when no answer came, the pairs are looked at once: a new pair from Let's Encrypt counts as
// issued, and the old pair still there as not.
func TestARequestWithoutAnswerIsJudgedByThePairs(t *testing.T) {
	for _, isStored := range []bool{true, false} {
		fixture := hostnameFixture(t, notDueYet, selfSigned)
		fixture.rootService.failures[rootapi.RequestServerCertificate] = noAnswer
		fixture.rootService.keptPairs = rootapi.ServerCertificates{Server: rootapi.KeptPair{Facts: notDueYet}, Panel: rootapi.KeptPair{Facts: selfSigned}}
		if isStored {
			fixture.rootService.keptPairs.Panel.Facts = hostnameFacts("stored", false, 90*24*time.Hour)
		}

		err := fixture.service.RequestServerCertificate(ctx, nil, fixture.dueTry(), false)

		panel := fixture.serverCertificate().Panel
		if isStored && (err != nil || panel.Facts.Fingerprint != "stored" || panel.Try.HasFailed || fixture.panelReads != 1) {
			t.Errorf("with the pair stored: %v, the panel's pair is noted as %+v, read %d times", err, panel, fixture.panelReads)
		}
		if !isStored && (err == nil || !panel.Try.HasFailed) {
			t.Errorf("without the pair stored: %v, the panel's pair is noted as %+v", err, panel)
		}
	}
}

// Rule: presses of "Request a certificate now" that all passed ServerTryNow cannot get past the
// brake of 5 in 7 days: with 4 tries noted, one of two runs.
func TestRequestNowPressedTwiceAtOnceRunsOnce(t *testing.T) {
	fixture := hostnameFixture(t, selfSigned, selfSigned)
	for day := range 4 {
		fixture.exec("INSERT INTO certificate_tries (domain, username, tried, by_person) VALUES ('', '', ?, 1)", now.Add(-time.Duration(day+1)*24*time.Hour).Unix())
	}
	first, err := fixture.service.ServerTryNow(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.service.ServerTryNow(ctx)
	if err != nil {
		t.Fatal(err)
	}

	if err := fixture.service.RequestServerCertificate(ctx, nil, first, true); err != nil {
		t.Fatal(err)
	}
	err = fixture.service.RequestServerCertificate(ctx, nil, second, true)

	wantFieldError(t, err, "", "Let's Encrypt was asked 5 times for web-01.example.net in the last 7 days. Try again on 15 December 2026.")
	if tries := fixture.countedTries(); len(tries) != 5 {
		t.Errorf("counted %q", tries)
	}
}

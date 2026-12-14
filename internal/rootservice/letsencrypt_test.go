package rootservice

import (
	"bufio"
	"bytes"
	"crypto"
	"crypto/x509"
	"encoding/json/v2"
	"encoding/pem"
	"errors"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

var (
	startCertbotCommand = []string{"/usr/bin/systemctl", "start", "server-panel-acme.service"}
	// certbotUnitStateCommand asks whether certbot's unit still runs, before its folder is touched.
	certbotUnitStateCommand = []string{"/usr/bin/systemctl", "is-active", "server-panel-acme.service"}
)

// certbotMachine is a server on a machine after the certificates' install step, on which alice's
// domain has its site with a subdomain and a pointer that is an alias, and bob's domain has its
// own. Its systemctl stands in for certbot: it reads the request certbot is handed and does what
// certbot is set to.
type certbotMachine struct {
	t      *testing.T
	server *Server
	system *fakeSystem
	logged *bytes.Buffer
	// job asks the operations that do not start certbot, as the web part's other requests do.
	job       *job
	authority testAuthority
	// certbot is what the stand-in does with the request it is handed; issue at first.
	certbot func(request *x509.CertificateRequest) error
}

func newCertbotMachine(t *testing.T) *certbotMachine {
	t.Helper()
	system := twoAccounts()
	server, logged := newTestServer(t, system)
	machine := &certbotMachine{t: t, server: server, system: system, logged: logged, job: server.newJob(), authority: newTestAuthority(t, "Test Authority")}
	machine.certbot = machine.issue
	site := aliceSite()
	site.Subdomains = []string{"blog"}
	site.Pointers = []rootapi.Pointer{{Name: "example.net", Alias: true}}
	ask(t, machine.job, rootapi.WriteSite, site)
	ask(t, machine.job, rootapi.WriteSite, rootapi.SiteFields{Username: bob, Domain: bobDomain, Address: address, Certificate: rootapi.CertificateServer})
	for _, file := range []string{certbotProgram, certbotSettings, certbotUnitFile} {
		writeFile(t, machine.job.path(file), "")
	}
	if err := os.MkdirAll(machine.job.path(certbotFolder+"/"+certbotAnswers), 0o770); err != nil {
		t.Fatal(err)
	}
	system.groupsSet = nil
	system.answerCommand = func(command Command) ([]byte, error) {
		if !slices.Equal(append([]string{command.Program}, command.Arguments...), startCertbotCommand) {
			return nil, nil
		}
		if command.Timeout != 200*time.Second {
			t.Errorf("certbot's unit was given %s, want 200 seconds", command.Timeout)
		}
		return nil, machine.certbot(machine.handedRequest())
	}
	return machine
}

// handedRequest is the request in certbot's folder.
func (machine *certbotMachine) handedRequest() *x509.CertificateRequest {
	machine.t.Helper()
	block, _ := pem.Decode([]byte(readFile(machine.t, machine.job.path(certbotRequestFile))))
	request, err := x509.ParseCertificateRequest(block.Bytes)
	if err != nil {
		machine.t.Fatal(err)
	}
	return request
}

// issue is what certbot does when Let's Encrypt issues: the certificate for the request's key and
// names with the authority's certificate behind it, and the lines it writes.
func (machine *certbotMachine) issue(request *x509.CertificateRequest) error {
	certificate := machine.authority.sign(machine.t, request.PublicKey, request.DNSNames...)
	machine.answer(certificatePEM(certificate) + certificatePEM(machine.authority.certificate.Raw))
	machine.writeOutput("Account registered.\nSuccessfully received certificate.\n")
	return nil
}

func (machine *certbotMachine) answer(text string) {
	writeFile(machine.t, machine.answerPath(), text)
}

func (machine *certbotMachine) answerPath() string {
	return machine.job.path(certbotFolder + "/" + certbotAnswerFile)
}

func (machine *certbotMachine) writeOutput(text string) {
	writeFile(machine.t, machine.job.path(certbotFolder+"/"+certbotOutputFile), text)
}

// request asks request_certificate as the web part does, through the certbot lock.
func (machine *certbotMachine) request(fields rootapi.RequestCertificateFields) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateWithCertbot(requestFor(machine.t, rootapi.RequestCertificate, fields), certbotOperations[rootapi.RequestCertificate])
}

func aliceRequest(names ...string) rootapi.RequestCertificateFields {
	return rootapi.RequestCertificateFields{Username: alice, Domain: aliceDomain, Names: names}
}

func wantRefusal(t *testing.T, answer rootapi.Answer, code string) {
	t.Helper()
	if answer.OK || answer.Error != code {
		t.Errorf("answered %+v, want the code %q", answer, code)
	}
}

func (machine *certbotMachine) wantNoPairStored() {
	machine.t.Helper()
	if isThere, _ := exists(machine.job.path(sitePairFile(aliceDomain))); isThere {
		machine.t.Error("a pair was stored")
	}
}

// Rule: request_certificate hands certbot a request for a new key and the names, without a
// subject, as root's file with the group panel-acme and mode 0640, set before its rename; starts
// certbot's unit with 200 seconds; and stores what certbot got as the domain's pair with that
// key, answering its facts with certbot's lines in the output.
func TestRequestCertificateStoresWhatCertbotGot(t *testing.T) {
	machine := newCertbotMachine(t)

	answer := machine.request(aliceRequest(aliceDomain, "www."+aliceDomain, "blog."+aliceDomain))

	if !answer.OK {
		t.Fatalf("answered %+v", answer)
	}
	var facts rootapi.CertificateFacts
	if err := json.Unmarshal(answer.Result, &facts); err != nil {
		t.Fatal(err)
	}
	pair := loadedPair(t, machine.job, sitePairFile(aliceDomain))
	handed := machine.handedRequest()
	want := []string{aliceDomain, "www." + aliceDomain, "blog." + aliceDomain}
	if !slices.Equal(handed.DNSNames, want) || handed.Subject.String() != "" {
		t.Errorf("certbot was handed a request for %q with the subject %q", handed.DNSNames, handed.Subject)
	}
	if !publicKeyOf(pair).Equal(handed.PublicKey) || len(pair.Certificate) != 2 || facts.Fingerprint != fingerprintOf(pair.Leaf) {
		t.Errorf("the stored pair is not certbot's certificate for the request's key with its CA certificate: %+v", facts)
	}
	wantOutput := []string{"wrote " + certbotRequestFile, "requesting certificate for example.org, www.example.org, blog.example.org",
		"Account registered.", "Successfully received certificate."}
	if !slices.Equal(answer.Output[:4], wantOutput) {
		t.Errorf("the output is %q, want it to begin with %q", answer.Output, wantOutput)
	}
	if mode := modeOf(t, machine.job.path(certbotRequestFile)).Perm(); mode != 0o640 {
		t.Errorf("the request has mode %v, want 0640", mode)
	}
	if !slices.Contains(machine.system.groupsSet, machine.job.path(certbotRequestFile+newFileSuffix)+" panel-acme") {
		t.Errorf("the groups set are %q, want panel-acme on the request before its rename", machine.system.groupsSet)
	}
	if commands, want := machine.system.commandsRun(), [][]string{certbotUnitStateCommand, startCertbotCommand}; !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want certbot's unit looked at and started once", commands)
	}
}

// Rule: request_certificate refuses every field that breaks its rule, another account's domain,
// a name the domain's site file does not answer on, and a server where Let's Encrypt is not
// installed; it then starts nothing and touches nothing.
func TestRequestCertificateRefusesAndTouchesNothing(t *testing.T) {
	tooMany := []string{aliceDomain}
	for number := range rootapi.MaxRequestedNames {
		tooMany = append(tooMany, strings.Repeat("a", number+1)+"."+aliceDomain)
	}
	tests := []struct {
		about  string
		fields rootapi.RequestCertificateFields
		code   string
	}{
		{"bob's domain", rootapi.RequestCertificateFields{Username: alice, Domain: bobDomain, Names: []string{bobDomain}}, rootapi.CodeInvalid},
		{"a user who is no account", rootapi.RequestCertificateFields{Username: "root", Domain: aliceDomain, Names: []string{aliceDomain}}, rootapi.CodeInvalid},
		{"no name", aliceRequest(), rootapi.CodeInvalid},
		{"101 names", aliceRequest(tooMany...), rootapi.CodeInvalid},
		{"the domain not first", aliceRequest("www."+aliceDomain, aliceDomain), rootapi.CodeInvalid},
		{"a name twice", aliceRequest(aliceDomain, "www."+aliceDomain, "www."+aliceDomain), rootapi.CodeInvalid},
		{"a name in capitals", aliceRequest(aliceDomain, "WWW."+aliceDomain), rootapi.CodeInvalid},
		{"a name not on the site file", aliceRequest(aliceDomain, "shop."+aliceDomain), rootapi.CodeInvalid},
		{"a name of bob's", aliceRequest(aliceDomain, bobDomain), rootapi.CodeInvalid},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newCertbotMachine(t)
			filesBefore := filesOf(t, machine.job)

			wantRefusal(t, machine.request(test.fields), test.code)

			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
	for _, missing := range []string{certbotProgram, certbotSettings, certbotUnitFile, certbotFolder} {
		t.Run("without "+missing, func(t *testing.T) {
			machine := newCertbotMachine(t)
			if err := os.RemoveAll(machine.job.path(missing)); err != nil {
				t.Fatal(err)
			}
			filesBefore := filesOf(t, machine.job)

			wantRefusal(t, machine.request(aliceRequest(aliceDomain)), rootapi.CodeUnreachable)

			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
}

// Rule: what certbot hands back is stored only as a regular file of at most 65536 bytes that fits
// the request's key and names; a failed run stores nothing and answers certbot's last lines; the
// open of a named pipe does not wait; and what was in the folder of answers before the run is
// gone when certbot starts.
func TestRequestCertificateTakesOnlyAnAnswerThatFits(t *testing.T) {
	tests := []struct {
		about   string
		certbot func(machine *certbotMachine, request *x509.CertificateRequest) error
		reason  string
	}{
		{"a failed run", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			machine.writeOutput("Some challenges have failed.\nexample.org: no valid A records found\n")
			return exitedWith(1)
		}, "certbot got no certificate"},
		{"another key", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			machine.answer(certificatePEM(machine.authority.sign(machine.t, mustNewKey(machine.t).Public(), request.DNSNames...)))
			return nil
		}, "not for the key of the request"},
		{"other names", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			machine.answer(certificatePEM(machine.authority.sign(machine.t, request.PublicKey, aliceDomain, "shop."+aliceDomain)))
			return nil
		}, "exactly the names"},
		{"nothing", func(machine *certbotMachine, request *x509.CertificateRequest) error { return nil }, "no such file"},
		{"a file over the size", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			machine.answer(strings.Repeat(" ", 65537))
			return nil
		}, "larger than 65536 bytes"},
		{"a directory", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			return os.Mkdir(machine.answerPath(), 0o700)
		}, "no regular file"},
		{"a named pipe", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			return syscall.Mkfifo(machine.answerPath(), 0o600)
		}, "no regular file"},
		{"a link out of the folder", func(machine *certbotMachine, request *x509.CertificateRequest) error {
			return os.Symlink(machine.job.path(serverPairFile), machine.answerPath())
		}, "escapes"},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newCertbotMachine(t)
			writeFile(t, machine.answerPath()+".old", "left by an earlier run")
			keepFor(t, machine.job, serverHostname)
			machine.certbot = func(request *x509.CertificateRequest) error {
				if isThere, _ := exists(machine.answerPath() + ".old"); isThere {
					t.Error("the folder of answers was not emptied before certbot started")
				}
				return test.certbot(machine, request)
			}

			answer := machine.request(aliceRequest(aliceDomain, "www."+aliceDomain))

			wantRefusal(t, answer, rootapi.CodeFailed)
			if last := answer.Output[len(answer.Output)-1]; !strings.Contains(last, test.reason) {
				t.Errorf("the reason is %q, want one that says %q", last, test.reason)
			}
			machine.wantNoPairStored()
			if read := machine.server.operateOneAtATime(requestFor(t, rootapi.ReadCertificate, rootapi.DomainFields{Username: alice, Domain: aliceDomain})); !read.OK {
				t.Errorf("the next operation was answered %+v", read)
			}
		})
	}
	machine := newCertbotMachine(t)
	machine.certbot = func(request *x509.CertificateRequest) error { return tests[0].certbot(machine, request) }
	if output := machine.request(aliceRequest(aliceDomain)).Output; !slices.Contains(output, "example.org: no valid A records found") {
		t.Errorf("the output of a failed run is %q, want certbot's lines in it", output)
	}
}

// Rule: before it stores, request_certificate looks at the record and the site file again: a
// name that left the site file while certbot ran stores nothing. The other operations are served
// while certbot runs.
func TestRequestCertificateLooksAgainBeforeItStores(t *testing.T) {
	machine := newCertbotMachine(t)
	machine.certbot = func(request *x509.CertificateRequest) error {
		withoutPointer := aliceSite()
		withoutPointer.Subdomains = []string{"blog"}
		if answer := machine.server.operateOneAtATime(requestFor(t, rootapi.WriteSite, withoutPointer)); !answer.OK {
			t.Errorf("write_site was answered %+v while certbot ran", answer)
		}
		return machine.issue(request)
	}

	answer := machine.request(aliceRequest(aliceDomain, "example.net"))

	wantRefusal(t, answer, rootapi.CodeFailed)
	if last := answer.Output[len(answer.Output)-1]; !strings.Contains(last, "changed while certbot ran") {
		t.Errorf("the reason is %q", last)
	}
	machine.wantNoPairStored()
}

// Rule: the 61st start of certbot for a site within an hour answers too_many and starts nothing;
// a start counts only once certbot was handed its request.
func TestRequestCertificateStartsCertbotSixtyTimesAnHour(t *testing.T) {
	machine := newCertbotMachine(t)
	wantRefusal(t, machine.request(aliceRequest(aliceDomain, "shop."+aliceDomain)), rootapi.CodeInvalid)
	for range 59 {
		machine.server.siteCertbotStarts.note(time.Now())
	}
	if answer := machine.request(aliceRequest(aliceDomain)); !answer.OK {
		t.Fatalf("the 60th start was answered %+v", answer)
	}
	filesBefore := filesOf(t, machine.job)
	machine.system.commands, machine.system.groupsSet = nil, nil

	wantRefusal(t, machine.request(aliceRequest(aliceDomain)), rootapi.CodeTooMany)

	checkNothingWasDone(t, machine.job, filesBefore)
	if !machine.server.siteCertbotStarts.hasRoom(time.Now().Add(time.Hour)) {
		t.Error("the starts of an hour ago still count")
	}
}

// Rule: a second request waits for certbot's run of the first, while other operations are
// served, and leaves the first's request and answer alone while it waits.
func TestASecondRequestWaitsForCertbotsRun(t *testing.T) {
	machine := newCertbotMachine(t)
	running, release := make(chan struct{}), make(chan struct{})
	first := true
	machine.certbot = func(request *x509.CertificateRequest) error {
		if !first {
			return machine.issue(request)
		}
		first = false
		machine.answer(certificatePEM(machine.authority.sign(t, request.PublicKey, request.DNSNames...)))
		close(running)
		<-release
		return nil
	}
	firstAnswer, secondAnswer := make(chan rootapi.Answer), make(chan rootapi.Answer)
	go func() { firstAnswer <- machine.request(aliceRequest(aliceDomain)) }()
	<-running
	requestOfFirst, answerOfFirst := readFile(t, machine.job.path(certbotRequestFile)), readFile(t, machine.answerPath())
	go func() { secondAnswer <- machine.request(aliceRequest(aliceDomain, "www."+aliceDomain)) }()

	read := machine.server.operateOneAtATime(requestFor(t, rootapi.ReadCertificate, rootapi.DomainFields{Username: alice, Domain: aliceDomain}))
	time.Sleep(50 * time.Millisecond)

	if !read.OK {
		t.Errorf("read_certificate was answered %+v while certbot ran", read)
	}
	if readFile(t, machine.job.path(certbotRequestFile)) != requestOfFirst || readFile(t, machine.answerPath()) != answerOfFirst {
		t.Error("the waiting request touched the first one's request or answer")
	}
	close(release)
	for _, answers := range []chan rootapi.Answer{firstAnswer, secondAnswer} {
		if answer := <-answers; !answer.OK {
			t.Errorf("answered %+v", answer)
		}
	}
	if names := loadedPair(t, machine.job, sitePairFile(aliceDomain)).Leaf.DNSNames; len(names) != 2 {
		t.Errorf("the pair stored last is for %q, want the second request's names", names)
	}
}

// Rule: a request that finds certbot's unit still running, a run that the root service started
// before it was restarted, waits until the unit has ended and leaves that run's request alone
// meanwhile.
func TestARequestWaitsForARunOfCertbotItDidNotStart(t *testing.T) {
	machine := newCertbotMachine(t)
	const requestBeforeTheRestart = "the request of the run before the restart"
	writeFile(t, machine.job.path(certbotRequestFile), requestBeforeTheRestart)
	runBeforeEnds := time.Now().Add(300 * time.Millisecond)
	certbot := machine.system.answerCommand
	machine.system.answerCommand = func(command Command) ([]byte, error) {
		if !slices.Equal(append([]string{command.Program}, command.Arguments...), certbotUnitStateCommand) {
			if time.Now().Before(runBeforeEnds) {
				t.Error("the request of the run before was replaced and certbot started while that run still ran")
			}
			return certbot(command)
		}
		if readFile(t, machine.job.path(certbotRequestFile)) != requestBeforeTheRestart {
			t.Error("the request of the run before was replaced while certbot's unit still ran")
		}
		if time.Now().Before(runBeforeEnds) {
			return []byte("activating\n"), errors.New("exit status 3")
		}
		return []byte("inactive\n"), errors.New("exit status 3")
	}

	answer := machine.request(aliceRequest(aliceDomain))

	if !answer.OK {
		t.Errorf("answered %+v", answer)
	}
	if !publicKeyOf(loadedPair(t, machine.job, sitePairFile(aliceDomain))).Equal(machine.handedRequest().PublicKey) {
		t.Error("the request did not go on with a request of its own after the run before had ended")
	}
}

// Rule: keep_server_certificate, which panel-web sends first when it starts, is answered only
// once a run of certbot under way has stored its pair, so that panel-web reads that pair after it
// also when the panel-web that asked for the run is gone.
func TestKeepServerCertificateWaitsForCertbotsRun(t *testing.T) {
	machine := newCertbotMachine(t)
	machine.system.callerUid = webUid
	running, release := make(chan struct{}), make(chan struct{})
	machine.certbot = func(request *x509.CertificateRequest) error {
		close(running)
		<-release
		return machine.issue(request)
	}
	requested := make(chan rootapi.Answer)
	go func() { requested <- machine.request(aliceRequest(aliceDomain)) }()
	<-running
	client, serverSide := connect(t)
	if _, err := client.Write([]byte(`{"operation":"keep_server_certificate","fields":{"hostname":"` + serverHostname + `"}}` + "\n")); err != nil {
		t.Fatal(err)
	}
	handled := make(chan struct{})
	go func() {
		machine.server.handle(serverSide)
		close(handled)
	}()

	select {
	case <-handled:
		t.Fatal("keep_server_certificate was answered while certbot ran")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	<-handled
	if answer := <-requested; !answer.OK {
		t.Errorf("request_certificate answered %+v", answer)
	}
	if line, _ := bufio.NewReader(client).ReadString('\n'); !strings.HasPrefix(line, `{"ok":true`) {
		t.Errorf("keep_server_certificate answered %s", line)
	}
	if !publicKeyOf(loadedPair(t, machine.job, sitePairFile(aliceDomain))).Equal(machine.handedRequest().PublicKey) {
		t.Error("keep_server_certificate was answered before the run stored its pair")
	}
}

// Rule: no answer, no output and no log line of request_certificate holds a private key or any
// part of one, for requests that pass and requests that fail.
func TestRequestCertificateAnswersNoKey(t *testing.T) {
	machine := newCertbotMachine(t)
	var answers []string
	for _, fields := range []rootapi.RequestCertificateFields{aliceRequest(aliceDomain), aliceRequest(aliceDomain, "shop."+aliceDomain)} {
		answers = append(answers, string(mustMarshal(t, machine.request(fields))))
	}
	machine.certbot = func(request *x509.CertificateRequest) error { return errors.New("certbot ended badly") }
	answers = append(answers, string(mustMarshal(t, machine.request(aliceRequest(aliceDomain)))))

	stored := loadedPair(t, machine.job, sitePairFile(aliceDomain))
	key := keyLine(t, stored.PrivateKey.(crypto.Signer))
	for _, text := range append(answers, machine.logged.String()) {
		if strings.Contains(text, "PRIVATE KEY") || strings.Contains(text, key) {
			t.Errorf("%q holds a key", text)
		}
	}
}

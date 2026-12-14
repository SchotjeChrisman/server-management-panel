package rootservice

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// newServerCertbotMachine is a certbot machine after the install steps of the mail server and of
// the certificates, whose two pairs for the hostname are self-signed.
func newServerCertbotMachine(t *testing.T) *certbotMachine {
	t.Helper()
	machine := newCertbotMachine(t)
	for _, folder := range []string{mailFolder + "/tls", ftpCertificateFolder} {
		if err := os.MkdirAll(machine.job.path(folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	keepFor(t, machine.job, serverHostname)
	machine.system.commands, machine.system.groupsSet = nil, nil
	return machine
}

// requestServer asks request_server_certificate as the web part does, through the certbot lock.
func (machine *certbotMachine) requestServer(fields rootapi.RequestServerCertificateFields) rootapi.Answer {
	machine.t.Helper()
	return machine.server.operateWithCertbot(requestFor(machine.t, rootapi.RequestServerCertificate, fields), certbotOperations[rootapi.RequestServerCertificate])
}

func hostnameRequest(pair string) rootapi.RequestServerCertificateFields {
	return rootapi.RequestServerCertificateFields{Hostname: serverHostname, Pair: pair}
}

// Rule: request_server_certificate hands certbot a request for the hostname alone and a new key,
// stores what certbot got as the pair it names, and hands that pair to its own services only: the
// server's pair to the mail servers and ProFTPD, the panel's pair to panel-web. The other pair
// stays as it was, and the answer holds the facts of the stored pair.
func TestRequestServerCertificateStoresAndHandsOverThePairItNames(t *testing.T) {
	tests := []struct {
		pair                string
		file, otherFile     string
		wantCopied          []string
		wantNotCopied       string
		wantReloadsAfterRun [][]string
	}{
		{rootapi.PairServer, serverPairFile, panelPairFile, []string{mailKeyFile, ftpPairFile}, panelCopyFile,
			[][]string{mailServersTryReloadCommand, ftpServerTryReloadCommand}},
		{rootapi.PairPanel, panelPairFile, serverPairFile, []string{panelCopyFile}, mailKeyFile, nil},
	}
	for _, test := range tests {
		t.Run(test.pair, func(t *testing.T) {
			machine := newServerCertbotMachine(t)
			otherBefore := readFile(t, machine.job.path(test.otherFile))
			notCopiedBefore := readFile(t, machine.job.path(test.wantNotCopied))

			answer := machine.requestServer(hostnameRequest(test.pair))

			if !answer.OK {
				t.Fatalf("answered %+v", answer)
			}
			handed := machine.handedRequest()
			if !slices.Equal(handed.DNSNames, []string{serverHostname}) || handed.Subject.String() != "" {
				t.Errorf("certbot was handed a request for %q with the subject %q", handed.DNSNames, handed.Subject)
			}
			pair := loadedPair(t, machine.job, test.file)
			var facts rootapi.CertificateFacts
			if err := json.Unmarshal(answer.Result, &facts); err != nil {
				t.Fatal(err)
			}
			if !publicKeyOf(pair).Equal(handed.PublicKey) || facts.Fingerprint != fingerprintOf(pair.Leaf) || facts.IsSelfSigned || facts.AuthorityCount != 1 {
				t.Errorf("the stored pair is not certbot's certificate for the request's key: %+v", facts)
			}
			for _, copied := range test.wantCopied {
				if copy := loadedPairOrKey(t, machine, copied); !copy.Equal(handed.PublicKey) {
					t.Errorf("%s does not hold the new key", copied)
				}
			}
			if readFile(t, machine.job.path(test.otherFile)) != otherBefore || readFile(t, machine.job.path(test.wantNotCopied)) != notCopiedBefore {
				t.Error("the other pair or its copies changed")
			}
			wantCommands := append([][]string{certbotUnitStateCommand, startCertbotCommand}, test.wantReloadsAfterRun...)
			if commands := machine.system.commandsRun(); !slices.EqualFunc(commands, wantCommands, slices.Equal) {
				t.Errorf("ran %q, want %q", commands, wantCommands)
			}
		})
	}
}

// loadedPairOrKey returns the public key of a copy: a pair file, or the mail servers' key file.
func loadedPairOrKey(t *testing.T, machine *certbotMachine, file string) *ecdsa.PublicKey {
	t.Helper()
	if file == mailKeyFile {
		pair, err := tls.LoadX509KeyPair(machine.job.path(mailCertificateFile), machine.job.path(mailKeyFile))
		if err != nil {
			t.Fatal(err)
		}
		return publicKeyOf(pair)
	}
	return publicKeyOf(loadedPair(t, machine.job, file))
}

// Rule: request_server_certificate refuses a pair it does not know, a hostname that breaks the
// hostname rule or that a site file answers on, a pair that is not due (exists), and a server
// where Let's Encrypt is not installed (unreachable); it then starts nothing and touches nothing.
func TestRequestServerCertificateRefusesAndTouchesNothing(t *testing.T) {
	tests := []struct {
		about  string
		fields rootapi.RequestServerCertificateFields
		code   string
	}{
		{"no such pair", rootapi.RequestServerCertificateFields{Hostname: serverHostname, Pair: "mail"}, rootapi.CodeInvalid},
		{"no hostname", rootapi.RequestServerCertificateFields{Pair: rootapi.PairServer}, rootapi.CodeInvalid},
		{"a hostname in capitals", rootapi.RequestServerCertificateFields{Hostname: "Server.example.net", Pair: rootapi.PairServer}, rootapi.CodeInvalid},
		{"a domain's name", rootapi.RequestServerCertificateFields{Hostname: aliceDomain, Pair: rootapi.PairServer}, rootapi.CodeInvalid},
		{"a pointer's name", rootapi.RequestServerCertificateFields{Hostname: "www.example.net", Pair: rootapi.PairPanel}, rootapi.CodeInvalid},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newServerCertbotMachine(t)
			filesBefore := filesOf(t, machine.job)

			wantRefusal(t, machine.requestServer(test.fields), test.code)

			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
	t.Run("not installed", func(t *testing.T) {
		machine := newServerCertbotMachine(t)
		if err := os.Remove(machine.job.path(certbotProgram)); err != nil {
			t.Fatal(err)
		}
		filesBefore := filesOf(t, machine.job)

		wantRefusal(t, machine.requestServer(hostnameRequest(rootapi.PairServer)), rootapi.CodeUnreachable)

		checkNothingWasDone(t, machine.job, filesBefore)
	})
}

// Rule: a pair is due while it does not cover the hostname, signed itself, or is within 30 days
// of its end; for a pair that is not due request_server_certificate answers exists.
func TestRequestServerCertificateAsksOnlyForAPairThatIsDue(t *testing.T) {
	now := time.Now()
	tests := []struct {
		about     string
		pairFile  func(t *testing.T) []byte
		isDueWant bool
	}{
		{"self-signed", func(t *testing.T) []byte { return selfSignedPairFile(t, serverHostname, now) }, true},
		{"for another name", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, "old.example.net", now.Add(-time.Hour), now.Add(90*24*time.Hour))
			return pairFile
		}, true},
		{"30 days from its end", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, serverHostname, now.Add(-60*24*time.Hour), now.Add(30*24*time.Hour))
			return pairFile
		}, true},
		{"31 days from its end", func(t *testing.T) []byte {
			pairFile, _ := authoritySignedPairFile(t, serverHostname, now.Add(-59*24*time.Hour), now.Add(31*24*time.Hour))
			return pairFile
		}, false},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			machine := newServerCertbotMachine(t)
			if err := machine.job.storeFile(panelPairFile, test.pairFile(t)); err != nil {
				t.Fatal(err)
			}
			machine.system.groupsSet = nil
			filesBefore := filesOf(t, machine.job)

			answer := machine.requestServer(hostnameRequest(rootapi.PairPanel))

			if test.isDueWant {
				if !answer.OK {
					t.Errorf("answered %+v, want the pair asked for", answer)
				}
				return
			}
			wantRefusal(t, answer, rootapi.CodeExists)
			checkNothingWasDone(t, machine.job, filesBefore)
		})
	}
}

// Rule: certbot is started at most 6 times an hour for the hostname, counted apart from the
// sites' 60: the 7th answers too_many while a site's start still passes, and the sites' 61st
// answers too_many while the hostname's still passes.
func TestTheHostnamesStartsAreCountedApart(t *testing.T) {
	machine := newServerCertbotMachine(t)
	for range 5 {
		machine.server.hostnameCertbotStarts.note(time.Now())
	}
	if answer := machine.requestServer(hostnameRequest(rootapi.PairServer)); !answer.OK {
		t.Fatalf("the hostname's 6th start was answered %+v", answer)
	}

	wantRefusal(t, machine.requestServer(hostnameRequest(rootapi.PairPanel)), rootapi.CodeTooMany)
	if answer := machine.request(aliceRequest(aliceDomain)); !answer.OK {
		t.Errorf("a site's start was answered %+v after the hostname's 7th", answer)
	}

	other := newServerCertbotMachine(t)
	for range 60 {
		other.server.siteCertbotStarts.note(time.Now())
	}
	wantRefusal(t, other.request(aliceRequest(aliceDomain)), rootapi.CodeTooMany)
	if answer := other.requestServer(hostnameRequest(rootapi.PairServer)); !answer.OK {
		t.Errorf("the hostname's start was answered %+v after the sites' 61st", answer)
	}
}

// Rule: what certbot hands back for the hostname is stored only when it fits the request: a
// certificate for another name stores nothing and leaves the pair and its copies as they were.
func TestRequestServerCertificateTakesOnlyAnAnswerThatFits(t *testing.T) {
	machine := newServerCertbotMachine(t)
	machine.certbot = func(request *x509.CertificateRequest) error {
		machine.answer(certificatePEM(machine.authority.sign(t, request.PublicKey, "other.example.net")))
		return nil
	}
	before := readFile(t, machine.job.path(serverPairFile))
	mailBefore := readFile(t, machine.job.path(mailKeyFile))

	answer := machine.requestServer(hostnameRequest(rootapi.PairServer))

	wantRefusal(t, answer, rootapi.CodeFailed)
	if readFile(t, machine.job.path(serverPairFile)) != before || readFile(t, machine.job.path(mailKeyFile)) != mailBefore {
		t.Error("the server's pair or its copy changed")
	}
}

// Rule: no answer, no output and no log line of request_server_certificate holds a private key or
// any part of one, for requests that pass and requests that fail.
func TestRequestServerCertificateAnswersNoKey(t *testing.T) {
	machine := newServerCertbotMachine(t)
	var answers []string
	for _, fields := range []rootapi.RequestServerCertificateFields{hostnameRequest(rootapi.PairServer), hostnameRequest(rootapi.PairServer), hostnameRequest("mail")} {
		answers = append(answers, string(mustMarshal(t, machine.requestServer(fields))))
	}
	stored := loadedPair(t, machine.job, serverPairFile)
	key := keyLine(t, stored.PrivateKey.(crypto.Signer))
	for _, text := range append(answers, machine.logged.String()) {
		if strings.Contains(text, "PRIVATE KEY") || strings.Contains(text, key) {
			t.Errorf("%q holds a key", text)
		}
	}
}

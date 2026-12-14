package tlscert

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/tls"
	"crypto/x509"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
)

const day = 24 * time.Hour

// testClock is the clock the tests pass in and move by hand.
type testClock struct {
	mutex sync.Mutex
	now   time.Time
}

func (clock *testClock) Now() time.Time {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	return clock.now
}

func (clock *testClock) set(now time.Time) {
	clock.mutex.Lock()
	defer clock.mutex.Unlock()
	clock.now = now
}

var start = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

func newTestClock() *testClock {
	return &testClock{now: start}
}

func open(t *testing.T, folder string, clock *testClock, hostnames ...string) *Certificates {
	t.Helper()
	certificates, err := Open(folder, hostnames, clock.Now)
	if err != nil {
		t.Fatal(err)
	}
	return certificates
}

// selfSignedOf returns the certificate a connection that asks for no name gets.
func selfSignedOf(t *testing.T, certificates *Certificates) *x509.Certificate {
	t.Helper()
	chosen, err := certificates.Choose(&tls.ClientHelloInfo{})
	if err != nil || chosen == nil {
		t.Fatalf("no certificate for a connection: %v", err)
	}
	return chosen.Leaf
}

func modeOf(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Mode().Perm()
}

func TestOpenMakesTheSelfSignedPair(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "tls")
	certificates := open(t, folder, newTestClock(), "panel.example.com", "old.example.com")
	leaf := selfSignedOf(t, certificates)

	if mode := modeOf(t, folder); mode != 0o700 {
		t.Errorf("the folder has mode %o, want 700", mode)
	}
	for _, file := range []string{selfSignedCertificateFile, selfSignedKeyFile} {
		if mode := modeOf(t, filepath.Join(folder, file)); mode != 0o600 {
			t.Errorf("%s has mode %o, want 600", file, mode)
		}
	}

	key, isECDSA := leaf.PublicKey.(*ecdsa.PublicKey)
	if !isECDSA || key.Curve != elliptic.P256() {
		t.Errorf("the key is %T, want ECDSA on P-256", leaf.PublicKey)
	}
	if !leaf.NotBefore.Equal(start.Add(-time.Hour)) || !leaf.NotAfter.Equal(start.Add(-time.Hour).Add(365*day)) {
		t.Errorf("valid from %s to %s, want from one hour before %s for 365 days", leaf.NotBefore, leaf.NotAfter, start)
	}
	if bits := leaf.SerialNumber.BitLen(); bits < 64 || bits > 128 {
		t.Errorf("the serial has %d bits, want a random one of 128", bits)
	}
	if want := []string{"localhost", "old.example.com", "panel.example.com"}; !slices.Equal(leaf.DNSNames, want) {
		t.Errorf("for the names %v, want %v", leaf.DNSNames, want)
	}
	for _, name := range []string{"panel.example.com", "old.example.com", "localhost", "127.0.0.1", "::1"} {
		if err := leaf.VerifyHostname(name); err != nil {
			t.Errorf("not for %s: %v", name, err)
		}
	}
	if len(leaf.IPAddresses) != 2 {
		t.Errorf("for the addresses %v, want the two loopback ones only", leaf.IPAddresses)
	}
	if !slices.Equal(leaf.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) || leaf.IsCA {
		t.Errorf("for the uses %v (a CA: %v), want server authentication only", leaf.ExtKeyUsage, leaf.IsCA)
	}
}

func TestSelfSignedPairIsKeptOrMadeAgain(t *testing.T) {
	end := start.Add(-time.Hour).Add(365 * day)
	writeGarbage := func(file string) func(t *testing.T, folder string) {
		return func(t *testing.T, folder string) {
			if err := os.WriteFile(filepath.Join(folder, file), []byte("not a certificate"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	tests := []struct {
		name      string
		before    func(t *testing.T, folder string)
		moment    time.Time
		hostnames []string
		wantKept  bool
	}{
		{"the same names, a day later", nil, start.Add(day), []string{"panel.example.com"}, true},
		{"31 days before its end", nil, end.Add(-31 * day), []string{"panel.example.com"}, true},
		{"30 days before its end", nil, end.Add(-30 * day), []string{"panel.example.com"}, false},
		{"after its end", nil, end.Add(day), []string{"panel.example.com"}, false},
		{"another hostname", nil, start.Add(day), []string{"other.example.com"}, false},
		{"a previous hostname beside it", nil, start.Add(day), []string{"panel.example.com", "old.example.com"}, false},
		{"no hostname any more", nil, start.Add(day), nil, false},
		{"the certificate file is missing", func(t *testing.T, folder string) {
			if err := os.Remove(filepath.Join(folder, selfSignedCertificateFile)); err != nil {
				t.Fatal(err)
			}
		}, start.Add(day), []string{"panel.example.com"}, false},
		{"the certificate file cannot be read", writeGarbage(selfSignedCertificateFile), start.Add(day), []string{"panel.example.com"}, false},
		{"the key file cannot be read", writeGarbage(selfSignedKeyFile), start.Add(day), []string{"panel.example.com"}, false},
	}
	for _, test := range tests {
		folder := t.TempDir()
		clock := newTestClock()
		first := selfSignedOf(t, open(t, folder, clock, "panel.example.com"))
		if test.before != nil {
			test.before(t, folder)
		}
		clock.set(test.moment)

		afterRestart := selfSignedOf(t, open(t, folder, clock, test.hostnames...))
		if isKept := afterRestart.SerialNumber.Cmp(first.SerialNumber) == 0; isKept != test.wantKept {
			t.Errorf("%s: at the start the pair was kept: %v, want %v", test.name, isKept, test.wantKept)
		}
		if want := selfSignedNames(test.hostnames); !slices.Equal(afterRestart.DNSNames, want) {
			t.Errorf("%s: for the names %v, want %v", test.name, afterRestart.DNSNames, want)
		}
		if afterRestart.NotAfter.Sub(test.moment) <= 30*day {
			t.Errorf("%s: the pair in use ends at %s, within 30 days of %s", test.name, afterRestart.NotAfter, test.moment)
		}
		for _, file := range []string{selfSignedCertificateFile, selfSignedKeyFile} {
			if mode := modeOf(t, filepath.Join(folder, file)); mode != 0o600 {
				t.Errorf("%s: %s has mode %o, want 600", test.name, file, mode)
			}
		}
		// What is in use is what the files hold: the next start reads the same pair.
		again := selfSignedOf(t, open(t, folder, clock, test.hostnames...))
		if again.SerialNumber.Cmp(afterRestart.SerialNumber) != 0 {
			t.Errorf("%s: the next start made the pair once more", test.name)
		}
	}
}

func TestKeepSelfSignedWhileThePanelRuns(t *testing.T) {
	clock := newTestClock()
	certificates := open(t, t.TempDir(), clock, "panel.example.com")
	first := selfSignedOf(t, certificates)
	keep := func(hostnames ...string) *x509.Certificate {
		t.Helper()
		if err := certificates.KeepSelfSigned(hostnames); err != nil {
			t.Fatal(err)
		}
		return selfSignedOf(t, certificates)
	}

	if kept := keep("panel.example.com"); kept.SerialNumber.Cmp(first.SerialNumber) != 0 {
		t.Error("the daily look made a pair again that was still good")
	}
	renamed := keep("new.example.com", "panel.example.com")
	if renamed.SerialNumber.Cmp(first.SerialNumber) == 0 || renamed.VerifyHostname("new.example.com") != nil {
		t.Error("a saved hostname did not make the pair again for the new name")
	}
	clock.set(renamed.NotAfter.Add(-29 * day))
	renewed := keep("new.example.com", "panel.example.com")
	if renewed.SerialNumber.Cmp(renamed.SerialNumber) == 0 || !renewed.NotAfter.After(renamed.NotAfter) {
		t.Error("the daily look did not make the pair again within 30 days of its end")
	}
}

// putOwnerPair writes a pair as the server's owner would, for one name, made at the moment given.
func putOwnerPair(t *testing.T, folder, name string, madeAt time.Time) {
	t.Helper()
	certificatePEM, keyPEM, err := NewPair([]string{name}, nil, madeAt)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ownerCertificateFile), certificatePEM, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, ownerKeyFile), keyPEM, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestWhichCertificateAConnectionGets(t *testing.T) {
	folder := t.TempDir()
	clock := newTestClock()
	// The owner's certificate is valid from an hour before start for 365 days.
	putOwnerPair(t, folder, "panel.example.com", start)
	ownerEnd := start.Add(-time.Hour).Add(365 * day)
	certificates := open(t, folder, clock, "panel.example.com")
	if err := certificates.OwnerLoadError(); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		nameAsked string
		moment    time.Time
		wantOwner bool
	}{
		{"in date, its name", "panel.example.com", start, true},
		{"in date, its name in upper case", "PANEL.example.com", start, true},
		{"its last second", "panel.example.com", ownerEnd, true},
		{"run out", "panel.example.com", ownerEnd.Add(time.Second), false},
		{"not valid yet", "panel.example.com", start.Add(-2 * time.Hour), false},
		{"a name it does not cover", "other.example.com", start, false},
		{"a name below its name", "www.panel.example.com", start, false},
		{"localhost", "localhost", start, false},
		{"no name", "", start, false},
	}
	for _, test := range tests {
		clock.set(test.moment)
		chosen, err := certificates.Choose(&tls.ClientHelloInfo{ServerName: test.nameAsked})
		if err != nil || chosen == nil {
			t.Fatalf("%s: no certificate: %v", test.name, err)
		}
		isOwner := !slices.Contains(chosen.Leaf.DNSNames, loopbackName)
		if isOwner != test.wantOwner {
			t.Errorf("%s: the owner's certificate answered: %v, want %v", test.name, isOwner, test.wantOwner)
		}
	}

	clock.set(ownerEnd)
	if _, ranOut := certificates.OwnerRanOut(); ranOut {
		t.Error("the owner's certificate is said to have run out in its last second")
	}
	clock.set(ownerEnd.Add(time.Second))
	if end, ranOut := certificates.OwnerRanOut(); !ranOut || !end.Equal(ownerEnd) {
		t.Errorf("after its end: run out %v at %s, want true at %s", ranOut, end, ownerEnd)
	}
}

func TestOwnerPairThatDoesNotLoad(t *testing.T) {
	clock := newTestClock()

	withoutPair := open(t, t.TempDir(), clock)
	if err := withoutPair.OwnerLoadError(); err != nil {
		t.Errorf("no pair of the owner at all: %v, want no error", err)
	}
	if _, ranOut := withoutPair.OwnerRanOut(); ranOut {
		t.Error("a pair that is not there is said to have run out")
	}

	breakages := map[string]func(t *testing.T, folder string){
		"the key is missing": func(t *testing.T, folder string) {
			if err := os.Remove(filepath.Join(folder, ownerKeyFile)); err != nil {
				t.Fatal(err)
			}
		},
		"the certificate is missing": func(t *testing.T, folder string) {
			if err := os.Remove(filepath.Join(folder, ownerCertificateFile)); err != nil {
				t.Fatal(err)
			}
		},
		"the certificate is no certificate": func(t *testing.T, folder string) {
			if err := os.WriteFile(filepath.Join(folder, ownerCertificateFile), []byte("not a certificate"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"the key is of another certificate": func(t *testing.T, folder string) {
			_, otherKey, err := NewPair([]string{"panel.example.com"}, nil, start)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(folder, ownerKeyFile), otherKey, 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, breakIt := range breakages {
		folder := t.TempDir()
		putOwnerPair(t, folder, "panel.example.com", start)
		breakIt(t, folder)
		certificates := open(t, folder, clock, "panel.example.com")
		if certificates.OwnerLoadError() == nil {
			t.Errorf("%s: no reason is given for the log", name)
		}
		chosen, err := certificates.Choose(&tls.ClientHelloInfo{ServerName: "panel.example.com"})
		if err != nil || chosen == nil || !slices.Contains(chosen.Leaf.DNSNames, loopbackName) {
			t.Errorf("%s: the self-signed certificate does not answer", name)
		}
	}
}

func TestSelfSignedPairIsReplacedWhileConnectionsAreMade(t *testing.T) {
	certificates := open(t, t.TempDir(), newTestClock(), "panel.example.com")
	listener, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: certificates.Choose})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer connection.Close()
				connection.(*tls.Conn).Handshake()
			}()
		}
	}()

	const connectionsPerClient = 20
	var clients sync.WaitGroup
	for range 4 {
		clients.Go(func() {
			for range connectionsPerClient {
				// The certificate is self-signed, so the test checks it by hand below.
				connection, err := tls.Dial("tcp", listener.Addr().String(), &tls.Config{InsecureSkipVerify: true})
				if err != nil {
					t.Errorf("a connection while the pair was replaced: %v", err)
					return
				}
				leaf := connection.ConnectionState().PeerCertificates[0]
				connection.Close()
				if err := leaf.VerifyHostname(loopbackName); err != nil {
					t.Errorf("a connection got a certificate that is not the panel's: %v", err)
				}
			}
		})
	}
	for round := range connectionsPerClient {
		hostnames := []string{"panel.example.com", "other.example.com"}[:1+round%2]
		if err := certificates.KeepSelfSigned(hostnames); err != nil {
			t.Error(err)
		}
	}
	clients.Wait()
}

func TestSelfSignedNames(t *testing.T) {
	tests := []struct {
		hostnames []string
		want      []string
	}{
		{nil, []string{"localhost"}},
		{[]string{"panel.example.com"}, []string{"localhost", "panel.example.com"}},
		{[]string{"panel.example.com", "a.example.com"}, []string{"a.example.com", "localhost", "panel.example.com"}},
		{[]string{"panel.example.com", "panel.example.com"}, []string{"localhost", "panel.example.com"}},
	}
	for _, test := range tests {
		if got := selfSignedNames(test.hostnames); !slices.Equal(got, test.want) {
			t.Errorf("selfSignedNames(%v) = %v, want %v", test.hostnames, got, test.want)
		}
	}
	// The addresses are what a browser on the server itself, or through a tunnel, asks for.
	if !loopbackAddresses[0].Equal(net.ParseIP("127.0.0.1")) || !loopbackAddresses[1].Equal(net.ParseIP("::1")) {
		t.Errorf("the loopback addresses are %v", loopbackAddresses)
	}
}

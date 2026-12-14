package rootservice

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"serverpanel/internal/backupfile"
	"serverpanel/internal/rootapi"
)

func sealingKey(fill byte) []byte {
	return bytes.Repeat([]byte{fill}, backupKeyBytes)
}

func aliceSecrets() sealedSecrets {
	return sealedSecrets{
		Username:     alice,
		FTP:          map[string]string{"shop@alice.example.org": "$6$salt$hash"},
		Databases:    map[string]string{"alice_shop": "*" + string(bytes.Repeat([]byte("A"), 40))},
		Certificates: map[string]sealedCertificate{"alice.example.org": {Pair: []byte("-----BEGIN PRIVATE KEY-----")}},
	}
}

// Rule: a sealed part opens again with the same key for the same username, and with nothing
// else: another username, another key, one changed byte, a cut end, an empty part and one over
// the cap are refused alike.
func TestASealedPartOpensOnlyWithItsKeyForItsAccount(t *testing.T) {
	key := sealingKey(1)
	sealed, err := seal(key, aliceSecrets())
	if err != nil {
		t.Fatal(err)
	}
	opened, err := openSealed(key, alice, sealed)
	if err != nil || opened.FTP["shop@alice.example.org"] != "$6$salt$hash" || string(opened.Certificates["alice.example.org"].Pair) != "-----BEGIN PRIVATE KEY-----" {
		t.Fatalf("opened %+v, %v", opened, err)
	}
	changed := bytes.Clone(sealed)
	changed[len(changed)/2] ^= 1
	for _, test := range []struct {
		about    string
		key      []byte
		username string
		sealed   []byte
	}{
		{"another username", key, "bob", sealed},
		{"another key", sealingKey(2), alice, sealed},
		{"one changed byte", key, alice, changed},
		{"a cut end", key, alice, sealed[:len(sealed)-1]},
		{"an empty part", key, alice, nil},
		{"a part over the cap", key, alice, make([]byte, backupfile.MaxSealedBytes+1)},
	} {
		if _, err := openSealed(test.key, test.username, test.sealed); !errors.Is(err, errSealedNotOpened) {
			t.Errorf("%s: %v, want it not opened", test.about, err)
		}
	}
}

// Rule: the inner username must be the account's too, so a part sealed under a forged associated
// data cannot be passed off.
func TestASealedPartWithAnotherInnerUsernameIsRefused(t *testing.T) {
	key := sealingKey(1)
	secrets := aliceSecrets()
	secrets.Username = "bob"
	sealer, err := sealerOf(key)
	if err != nil {
		t.Fatal(err)
	}
	text := mustMarshal(t, secrets)
	sealed := sealer.Seal(nil, nil, text, associatedData(alice))
	if _, err := openSealed(key, alice, sealed); !errors.Is(err, errSealedNotOpened) {
		t.Errorf("a part for bob under alice's data opened: %v", err)
	}
}

// Rule: nothing to seal is no sealed part; a nonce in front makes two seals of one text differ.
func TestNothingToSealIsNoSealedPart(t *testing.T) {
	sealed, err := seal(sealingKey(1), sealedSecrets{Username: alice, FTP: map[string]string{}})
	if err != nil || sealed != nil {
		t.Errorf("sealed %d bytes, %v; want none", len(sealed), err)
	}
	first, _ := seal(sealingKey(1), aliceSecrets())
	second, _ := seal(sealingKey(1), aliceSecrets())
	if bytes.Equal(first, second) {
		t.Error("two seals of the same secrets are the same bytes")
	}
}

// Rule: secrets that would seal to more than a sealed part holds are refused, not cut.
func TestSecretsOverTheCapAreNotSealed(t *testing.T) {
	secrets := sealedSecrets{Username: alice, FTP: map[string]string{alice: strings.Repeat("a", backupfile.MaxSealedBytes)}}
	if sealed, err := seal(sealingKey(1), secrets); !errors.Is(err, errSealedTooLarge) {
		t.Errorf("sealed %d bytes, %v; want errSealedTooLarge", len(sealed), err)
	}
}

// Rule: the key file is made, 32 bytes of mode 0600, with its mark, only when both are missing;
// it is read as it is afterwards. A key that is gone while the mark is there is refused with the
// plan's sentence and never made again; a key of the wrong length is refused.
func TestTheKeyFileIsMadeOnceAndNeverAgainWithoutAWord(t *testing.T) {
	job := newJob(t, twoAccounts())
	if err := os.MkdirAll(job.path("/etc/server-panel"), 0o755); err != nil {
		t.Fatal(err)
	}
	key, err := job.keyForSealing()
	if err != nil || len(key) != backupKeyBytes {
		t.Fatalf("made a key of %d bytes: %v", len(key), err)
	}
	info, err := os.Stat(job.path(backupKeyFile))
	if err != nil || info.Mode().Perm() != backupKeyMode {
		t.Fatalf("the key file: %v, %v", info, err)
	}
	if isMarked, _ := exists(job.path(backupKeyMark)); !isMarked {
		t.Error("the mark was not written with the key")
	}
	again, err := job.keyForSealing()
	if err != nil || !bytes.Equal(again, key) {
		t.Errorf("the second backup got another key: %v", err)
	}

	if err := os.Remove(job.path(backupKeyFile)); err != nil {
		t.Fatal(err)
	}
	_, err = job.keyForSealing()
	var coded *codedError
	if !errors.As(err, &coded) || coded.code != rootapi.CodeKeyGone {
		t.Fatalf("a key gone with its mark there answered %v, want key_gone", err)
	}
	if want := "The key file /etc/server-panel/backup-secrets.key is gone. Put the copy back. To go on with a new key remove /etc/server-panel/backup-secrets.made; passwords and certificate keys in earlier backups can then never be read again."; coded.reason.Error() != want {
		t.Errorf("the output line is %q", coded.reason.Error())
	}
	if isThere, _ := exists(job.path(backupKeyFile)); isThere {
		t.Error("a key was made again although the mark is there")
	}

	writeFile(t, job.path(backupKeyFile), "short")
	if _, err := job.keyForSealing(); !errors.Is(err, errBackupKeyNotAsMade) {
		t.Errorf("a key of 5 bytes answered %v", err)
	}
}

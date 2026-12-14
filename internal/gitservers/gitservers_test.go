package gitservers

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
)

var ctx = context.Background()

// Host key lines ssh-keygen made.
const (
	ed25519Key = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIDGb/4+0Phn+F+29BtteVvl4hveALr6VEBYeKloQyaC1"
	ecdsaKey   = "ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTYAAAAIbmlzdHAyNTYAAABBBBceU6m78qUlQMuWk76ikK2LG3lywCwOjFjg5YbpXhVrydzKSOwuPcYmaTn9qfMK9aP1++ZjEJBBcik9VQQ2Zlw="
)

// standIn stands in for the root service: it keeps the git hosts known_hosts was last written
// with.
type standIn struct {
	lock      sync.Mutex
	written   []rootapi.GitHost
	writes    int
	failWrite error
}

func (fake *standIn) WriteGitHosts(ctx context.Context, fields rootapi.GitHostsFields) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.writes++
	if fake.failWrite != nil {
		return nil, fake.failWrite
	}
	fake.written = fields.Hosts
	return nil, nil
}

func newService(t *testing.T) (*Service, *standIn) {
	t.Helper()
	database, err := accounts.OpenDatabase(filepath.Join(t.TempDir(), "panel.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := accounts.NewStore(ctx, database); err != nil {
		t.Fatal(err)
	}
	if err := accounts.UpgradeSchemaTo(ctx, database, accounts.SchemaVersion, Schema); err != nil {
		t.Fatal(err)
	}
	rootService := &standIn{}
	now := func() time.Time { return time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC) }
	return New(database, rootService, now), rootService
}

func mustAdd(t *testing.T, service *Service, host, port, keys string) Server {
	t.Helper()
	if err := service.Add(ctx, host, port, keys); err != nil {
		t.Fatal(err)
	}
	servers, err := service.All(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return servers[len(servers)-1]
}

func wantFieldError(t *testing.T, err error, field string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != field {
		t.Errorf("got %v, want a refusal at %q", err, field)
	}
}

// Rule: an add writes known_hosts with every server, then stores the row; an empty port is 22.
func TestAddWritesKnownHostsWithEveryServer(t *testing.T) {
	service, rootService := newService(t)
	mustAdd(t, service, "github.com", "", ed25519Key+"\r\n"+ecdsaKey+"\r\n")

	server := mustAdd(t, service, "git.example.net", "2222", ed25519Key)

	if server.Place != (deployrules.Place{Host: "git.example.net", Port: 2222}) {
		t.Errorf("stored %+v", server.Place)
	}
	want := []rootapi.GitHost{
		{Host: "github.com", Port: 22, Keys: []string{ed25519Key, ecdsaKey}},
		{Host: "git.example.net", Port: 2222, Keys: []string{ed25519Key}},
	}
	if len(rootService.written) != 2 || rootService.written[0].Port != 22 || !slices.Equal(rootService.written[0].Keys, want[0].Keys) || rootService.written[1].Host != want[1].Host {
		t.Errorf("known_hosts was written with %+v, want %+v", rootService.written, want)
	}
	if isAdded, err := service.IsAdded(ctx, deployrules.Place{Host: "github.com", Port: 22}); err != nil || !isAdded {
		t.Errorf("github.com:22 is added %t, %v", isAdded, err)
	}
	if isAdded, _ := service.IsAdded(ctx, deployrules.Place{Host: "github.com", Port: 2222}); isAdded {
		t.Error("github.com:2222 counts as added")
	}
}

// Rule: the host, the port and the key lines are checked by their rules, a server is there once,
// and a refused add writes nothing.
func TestAddRefusals(t *testing.T) {
	tests := []struct {
		about, host, port, keys, field string
	}{
		{"an address as host", "192.0.2.1", "", ed25519Key, FieldHost},
		{"a host in capitals", "GitHub.com", "", ed25519Key, FieldHost},
		{"port 0", "github.com", "0", ed25519Key, FieldPort},
		{"port 65536", "github.com", "65536", ed25519Key, FieldPort},
		{"no key", "github.com", "", "\n", FieldKeys},
		{"the host in front of the key", "github.com", "", "github.com " + ed25519Key, FieldKeys},
		{"a key twice", "github.com", "", ed25519Key + "\n" + ed25519Key, FieldKeys},
		{"a server twice", "github.com", "22", ecdsaKey, FieldHost},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			service, rootService := newService(t)
			mustAdd(t, service, "github.com", "", ed25519Key)
			writes := rootService.writes

			wantFieldError(t, service.Add(ctx, test.host, test.port, test.keys), test.field)
			if rootService.writes != writes {
				t.Error("known_hosts was written")
			}
		})
	}
}

// Rule: at most 100 git servers.
func TestAddRefusesTheHundredAndFirst(t *testing.T) {
	service, _ := newService(t)
	for port := 1; port <= deployrules.MaxGitServers; port++ {
		mustAdd(t, service, "github.com", strconv.Itoa(port), ed25519Key)
	}

	wantFieldError(t, service.Add(ctx, "gitlab.com", "", ed25519Key), "")
}

// Rule: an edit changes the key lines and nothing else: host, port and number stay.
func TestEditChangesTheKeyLinesAndNothingElse(t *testing.T) {
	service, rootService := newService(t)
	before := mustAdd(t, service, "git.example.net", "2222", ed25519Key)

	if err := service.EditKeys(ctx, before.Number, ecdsaKey); err != nil {
		t.Fatal(err)
	}

	after, err := service.Numbered(ctx, strconv.FormatInt(before.Number, 10))
	if err != nil {
		t.Fatal(err)
	}
	if after.Number != before.Number || after.Place != before.Place || len(after.Keys) != 1 || after.Keys[0].Line() != ecdsaKey {
		t.Errorf("after the edit %+v, want %+v with the ECDSA key", after, before)
	}
	if !slices.Equal(rootService.written[0].Keys, []string{ecdsaKey}) {
		t.Errorf("known_hosts was written with %+v", rootService.written)
	}
	if err := service.EditKeys(ctx, before.Number+1, ecdsaKey); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("an edit of a server that is not there: %v", err)
	}
}

// Rule: a server that sites deploy from is not deleted; a number that is no server refuses the
// whole delete; the others go and known_hosts is written without them.
func TestDelete(t *testing.T) {
	service, rootService := newService(t)
	used := mustAdd(t, service, "github.com", "", ed25519Key)
	unused := mustAdd(t, service, "git.example.net", "", ed25519Key)
	uses := map[deployrules.Place]int{used.Place: 2}

	err := service.Delete(ctx, []string{strconv.FormatInt(unused.Number, 10), strconv.FormatInt(used.Number, 10)}, uses)
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Message != "2 sites deploy from this server." {
		t.Errorf("deleting a used server: %v", err)
	}
	if err := service.Delete(ctx, []string{strconv.FormatInt(unused.Number, 10), "99"}, uses); !errors.Is(err, accounts.ErrNotAllowed) {
		t.Errorf("deleting a server that is not there: %v", err)
	}
	if servers, _ := service.All(ctx); len(servers) != 2 {
		t.Fatalf("a refused delete removed rows: %+v", servers)
	}

	if err := service.Delete(ctx, []string{strconv.FormatInt(unused.Number, 10)}, uses); err != nil {
		t.Fatal(err)
	}
	if servers, _ := service.All(ctx); len(servers) != 1 || servers[0].Number != used.Number {
		t.Errorf("after the delete %+v", servers)
	}
	if len(rootService.written) != 1 || rootService.written[0].Host != "github.com" {
		t.Errorf("known_hosts was written with %+v", rootService.written)
	}
}

// Rule: a known_hosts the root service did not write leaves the rows as they were.
func TestAFailedWriteStoresNothing(t *testing.T) {
	service, rootService := newService(t)
	rootService.failWrite = &rootapi.RefusedError{Reason: rootapi.CodeFailed}

	err := service.Add(ctx, "github.com", "", ed25519Key)

	var failed *sites.FailedError
	if !errors.As(err, &failed) {
		t.Errorf("got %v, want a failure of the server", err)
	}
	if servers, _ := service.All(ctx); len(servers) != 0 {
		t.Errorf("stored %+v", servers)
	}
}

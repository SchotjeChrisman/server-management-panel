package web

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/activity"
	"serverpanel/internal/carerules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
)

// fakeSSHRoot stands in for the root service's SSH operations: it reports server, keeps the
// names of the operations it was asked for, and answers every write with failWrite when set.
type fakeSSHRoot struct {
	lock      sync.Mutex
	server    rootapi.SSHServer
	readError error
	failWrite error
	asked     []string
}

func newFakeSSHRoot() *fakeSSHRoot {
	return &fakeSSHRoot{server: rootapi.SSHServer{Ports: []int{22}, PasswordAuthentication: "yes"}}
}

func (fake *fakeSSHRoot) ReadSSH(context.Context) (rootapi.SSHServer, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return fake.server, fake.readError
}

func (fake *fakeSSHRoot) write(operation string) ([]string, error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.asked = append(fake.asked, operation)
	if fake.failWrite != nil {
		return []string{"ssh-keygen: not a public key file"}, fake.failWrite
	}
	return nil, nil
}

func (fake *fakeSSHRoot) WriteSSHServer(_ context.Context, fields rootapi.SSHServerFields) ([]string, error) {
	return fake.write("write_ssh_server " + fields.PasswordLogins)
}

func (fake *fakeSSHRoot) WriteRootKeys(context.Context, rootapi.RootKeysFields) ([]string, error) {
	return fake.write("write_root_keys")
}

func (fake *fakeSSHRoot) WriteAccountSSH(_ context.Context, fields rootapi.AccountSSHFields) ([]string, error) {
	return fake.write("write_account_ssh " + fields.Username)
}

func (fake *fakeSSHRoot) LockSystemUser(_ context.Context, fields rootapi.LockSystemUserFields) ([]string, error) {
	return fake.write("lock_system_user " + fields.Username)
}

func (fake *fakeSSHRoot) failWith(err error) {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	fake.failWrite = err
}

// writes returns the operations asked for that write something.
func (fake *fakeSSHRoot) writes() []string {
	fake.lock.Lock()
	defer fake.lock.Unlock()
	return slices.Clone(fake.asked)
}

// testKeyLine is the public key line of a throwaway Ed25519 key made from one byte.
func testKeyLine(seed byte) string {
	public := ed25519.NewKeyFromSeed(slices.Repeat([]byte{seed}, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	var wire []byte
	for _, field := range [][]byte{[]byte("ssh-ed25519"), public} {
		wire = binary.BigEndian.AppendUint32(wire, uint32(len(field)))
		wire = append(wire, field...)
	}
	return "ssh-ed25519 " + base64.StdEncoding.EncodeToString(wire) + " chris@laptop"
}

func addKeyFields(name, line, login, password string) url.Values {
	return url.Values{"name": {name}, "key": {line}, "login": {login}, "current_password": {password}}
}

const (
	addKeyDialogOpen  = `id="ssh-keys-dialog" open data-modal`
	questionOpen      = `id="password-logins-question" open data-modal`
	passwordLoginsOff = "Password logins over SSH are off"
)

// Rule: 030 has the switch as sshd -T reports it, Add key, and the keys, the panel's with a menu
// and root's own without one and with where they are kept; the admin home leads to it.
func TestTheSSHKeysPage(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	own, err := carerules.ParseKeyLine(testKeyLine(7))
	if err != nil {
		t.Fatal(err)
	}
	panel.sshRoot.server = rootapi.SSHServer{
		Ports: []int{22}, PasswordAuthentication: "no",
		RootKeys: []rootapi.RootKey{{SSHKey: rootapi.SSHKey{Type: own.Type, Key: own.Base64()}, Fingerprint: own.Fingerprint(), Comment: "old laptop", File: "/root/.ssh/authorized_keys"}},
	}
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/ssh-keys/add", addKeyFields("Chris, laptop", testKeyLine(1), "root", passwordOf("boss"))), "/admin/ssh-keys?notice=key-added")

	answer := boss.get("/admin/ssh-keys")
	wantStatus(t, answer, http.StatusOK)
	page := answer.Body.String()
	digest := strings.TrimPrefix(own.Fingerprint(), "SHA256:")
	wantAll(t, page,
		passwordLoginsOff, "Only keys can log in: the ones below, and those of system users the panel does not manage.", `name="off" checked`,
		`href="/admin/ssh-keys/add"`, `data-label="Name">Chris, laptop</td>`, `data-label="Logs in as">root</td>`,
		`data-label="Added">`+dateText(time.Now())+"</td>", `data-label="Name">old laptop</td>`,
		`data-label="Fingerprint">SHA256:`+digest[:4]+"..."+digest[len(digest)-4:]+" (ed25519)</td>",
		"Keys without a menu are in root&#39;s own files",
	)
	if menus := strings.Count(page, `popovertarget="row-menu-key-`); menus != 1 {
		t.Errorf("%d keys have a menu, want the panel's one", menus)
	}
	wantNone(t, page, addKeyDialogOpen, questionOpen)
	wantAll(t, boss.get("/admin").Body.String(), sidebarLink("/admin/ssh-keys", "SSH keys"))
}

// Rule: Add key asks for the current password and checks the key; one that works writes root's
// file, is a row and an Activity entry.
func TestAddAnSSHKey(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	dialog := boss.get("/admin/ssh-keys/add").Body.String()
	wantAll(t, dialog, addKeyDialogOpen, "Add key", "Public key", "Logs in as", `<option value="root" selected>root</option>`,
		`<option value="boss">boss</option>`, `name="current_password"`)
	wantNone(t, dialog, `<option value="alice">`)

	answer := boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", testKeyLine(1), "root", ""))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), addKeyDialogOpen, "This is not your current password.")

	answer = boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", `command="x" `+testKeyLine(1), "root", passwordOf("boss")))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), addKeyDialogOpen, "Paste one public key line")

	answer = boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", testKeyLine(1), "alice", passwordOf("boss")))
	wantStatus(t, answer, statusRefusedForm)
	wantAll(t, answer.Body.String(), "Choose root or an account with shell access.")
	if writes := panel.sshRoot.writes(); len(writes) != 0 {
		t.Fatalf("refused keys asked the root service for %q", writes)
	}

	wantRedirect(t, boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", testKeyLine(1), "root", passwordOf("boss"))), "/admin/ssh-keys?notice=key-added")
	if writes := panel.sshRoot.writes(); !slices.Equal(writes, []string{"write_root_keys"}) {
		t.Errorf("the key asked the root service for %q", writes)
	}
	wantAll(t, boss.get("/admin/ssh-keys?notice=key-added").Body.String(), "Key added", `data-label="Name">Laptop</td>`)
	wantLogged(t, panel, "the key", did("Add the SSH key Laptop for root", activity.ForServer, "boss"))
}

// Rule: a key file the root service does not take stores nothing and shows the dialog again with
// why; its words go to the Activity entry.
func TestAnSSHKeyThatIsNotTakenChangesNothing(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	panel.sshRoot.failWith(&rootapi.RefusedError{Reason: rootapi.CodeFailed})

	answer := boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", testKeyLine(1), "boss", passwordOf("boss")))
	wantStatus(t, answer, http.StatusInternalServerError)
	wantAll(t, answer.Body.String(), addKeyDialogOpen, "The SSH server&#39;s files did not take the change. Nothing was changed.")
	entry := panel.newestEntry()
	if entry.What != "Add the SSH key Laptop for boss" || entry.Result != activity.Failed {
		t.Fatalf("the newest entry is %q, %s", entry.What, entry.Result)
	}
	wantAll(t, boss.get(entryPath(entry)).Body.String(), "not a public key file")
	panel.sshRoot.failWith(nil)
	wantNone(t, boss.get("/admin/ssh-keys").Body.String(), `data-label="Name">Laptop</td>`)
}

// Rule: a delete takes the key by its number, and one that names no key refuses the request.
func TestDeleteAnSSHKey(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")
	wantRedirect(t, boss.post("/admin/ssh-keys/add", addKeyFields("Laptop", testKeyLine(1), "root", passwordOf("boss"))), "/admin/ssh-keys?notice=key-added")

	wantStatus(t, boss.post("/admin/ssh-keys/delete", url.Values{"ticked": {"2"}}), statusOfLevelGuard)
	wantRedirect(t, boss.post("/admin/ssh-keys/delete", url.Values{"ticked": {"1"}}), "/admin/ssh-keys?notice=key-deleted")
	wantNone(t, boss.get("/admin/ssh-keys").Body.String(), `data-label="Name">Laptop</td>`)
	wantLogged(t, panel, "the delete",
		did("Add the SSH key Laptop for root", activity.ForServer, "boss"), did("Delete the SSH key Laptop for root", activity.ForServer, "boss"))
}

// Rule: the switch asks first, naming the consequence; its answer writes the SSH server's file and
// stores the setting.
func TestThePasswordLoginsSwitch(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	boss := panel.visitorAs("boss")

	answer := boss.post("/admin/ssh-keys/password-logins", url.Values{"off": {"on"}})
	wantStatus(t, answer, http.StatusOK)
	wantAll(t, answer.Body.String(), questionOpen, "Turn password logins off?", "Then only keys can log in over SSH",
		`<input type="hidden" name="confirmed" value="yes">`, `<input type="hidden" name="off" value="on">`, "Turn off")
	if writes := panel.sshRoot.writes(); len(writes) != 0 {
		t.Fatalf("the question asked the root service for %q", writes)
	}

	confirmed := url.Values{"off": {"on"}, "confirmed": {"yes"}}
	wantRedirect(t, boss.post("/admin/ssh-keys/password-logins", confirmed), "/admin/ssh-keys?notice=password-logins-saved")
	if writes := panel.sshRoot.writes(); !slices.Equal(writes, []string{"write_ssh_server off"}) {
		t.Errorf("the switch asked the root service for %q", writes)
	}
	if word := panel.settings.Current().Text(settings.SSHPasswordLogins); word != rootapi.PasswordLoginsOff {
		t.Errorf("the setting is %q, want off", word)
	}

	answer = boss.post("/admin/ssh-keys/password-logins", url.Values{})
	wantAll(t, answer.Body.String(), "Turn password logins on?", "Turn on")
	wantNone(t, answer.Body.String(), `name="off" value="on">`)
	wantLogged(t, panel, "the switch", did("Turn password logins over SSH off", activity.ForServer, "boss"))
}

// Rule: without an SSH server the page says so and has no form.
func TestSSHKeysWithoutAnSSHServer(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	panel.sshRoot.readError = &rootapi.RefusedError{Reason: rootapi.CodeUnreachable}
	page := panel.visitorAs("boss").get("/admin/ssh-keys").Body.String()
	wantAll(t, page, "There is no SSH server on this server.")
	wantNone(t, page, `action="/admin/ssh-keys/password-logins"`, `href="/admin/ssh-keys/add"`)
}

// Rule: only an admin changes the SSH keys and the switch.
func TestOnlyAdminsChangeSSHKeys(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	for _, session := range []string{"hostco", "alice"} {
		visitor := panel.visitorAs(session)
		for path, fields := range map[string]url.Values{
			"/admin/ssh-keys/add":             addKeyFields("Laptop", testKeyLine(1), "root", passwordOf(session)),
			"/admin/ssh-keys/delete":          {"ticked": {"1"}},
			"/admin/ssh-keys/password-logins": {"off": {"on"}, "confirmed": {"yes"}},
		} {
			wantStatus(t, visitor.post(path, fields), statusOfLevelGuard)
		}
	}
	if writes := panel.sshRoot.writes(); len(writes) != 0 {
		t.Errorf("the root service was asked for %q", writes)
	}
}

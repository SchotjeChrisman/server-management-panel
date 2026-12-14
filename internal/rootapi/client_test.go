package rootapi

import (
	"bufio"
	"context"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// startRootService listens on a socket in a temporary folder and gives every caller the same answer line.
// The lines it received come out of the returned channel.
func startRootService(t *testing.T, answerLine string) (socketPath string, received chan string) {
	t.Helper()
	socketPath = filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	received = make(chan string, 1)
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(conn).ReadString('\n')
			received <- line
			conn.Write([]byte(answerLine))
			conn.Close()
		}
	}()
	return socketPath, received
}

func TestClientSendsOneRequestLine(t *testing.T) {
	ctx := context.Background()
	inDomain := DomainFields{Username: "alice1", Domain: "example.org"}
	subdomain := SubdomainFields{Username: "alice1", Domain: "example.org", Label: "blog"}
	page := ErrorPageFields{Username: "alice1", Domain: "example.org", Code: 404}
	const inDomainJSON = `{"username":"alice1","domain":"example.org"}`
	const subdomainJSON = `{"username":"alice1","domain":"example.org","label":"blog"}`
	const pageJSON = `{"username":"alice1","domain":"example.org","code":404}`
	databaseUser := DatabaseUserFields{Username: "alice1", Database: "alice1_shop", User: "alice1_anna", Password: "correct-horse"}
	const databaseUserJSON = `{"username":"alice1","database":"alice1_shop","user":"alice1_anna","password":"correct-horse"}`
	subject := SubjectFields{
		Username: "alice1", Domain: "example.org", Country: "NL", State: "Noord-Holland", City: "Amsterdam",
		Company: "Example BV", Division: "", CommonName: "www.example.org", Email: "anna@example.net",
	}
	const subjectJSON = `{"username":"alice1","domain":"example.org","country":"NL","state":"Noord-Holland","city":"Amsterdam",` +
		`"company":"Example BV","division":"","common_name":"www.example.org","email":"anna@example.net"}`
	storage := StorageFields{Storage: 2, Host: "storage.example.net", Port: 23, User: "u123456", Folder: "backups", Keys: []string{"ssh-ed25519 AAAA"}}
	// storageJSON is the storage's members, without the brace that closes them.
	const storageJSON = `{"storage":2,"host":"storage.example.net","port":23,"user":"u123456","folder":"backups","keys":["ssh-ed25519 AAAA"]`
	changing := func(call func(Client) ([]string, error)) func(Client) error {
		return func(client Client) error {
			_, err := call(client)
			return err
		}
	}
	reading := func(call func(Client) (any, error)) func(Client) error {
		return func(client Client) error {
			_, err := call(client)
			return err
		}
	}
	tests := []struct {
		operation  Operation
		call       func(Client) error
		wantFields string
	}{
		{CreateUser, func(client Client) error { return client.CreateUser(ctx, "alice1") }, `{"username":"alice1"}`},
		{DeleteUser, func(client Client) error { return client.DeleteUser(ctx, "alice1") }, `{"username":"alice1"}`},
		{MakeSiteFolders, changing(func(client Client) ([]string, error) { return client.MakeSiteFolders(ctx, inDomain) }), inDomainJSON},
		{RemoveSiteFolders, changing(func(client Client) ([]string, error) { return client.RemoveSiteFolders(ctx, inDomain) }), inDomainJSON},
		{MakeSubdomainFolder, changing(func(client Client) ([]string, error) { return client.MakeSubdomainFolder(ctx, subdomain) }), subdomainJSON},
		{RemoveSubdomainFolder, changing(func(client Client) ([]string, error) { return client.RemoveSubdomainFolder(ctx, subdomain) }), subdomainJSON},
		{
			WritePHPPool,
			changing(func(client Client) ([]string, error) {
				return client.WritePHPPool(ctx, PHPPoolFields{
					Username: "alice1", Domain: "example.org", MemoryMB: 256, UploadMB: 64, RunSeconds: 60, OPcache: true,
					Extra: []ExtraSetting{{Name: "max_input_vars", Value: "5000"}},
				})
			}),
			`{"username":"alice1","domain":"example.org","memory_mb":256,"upload_mb":64,"run_seconds":60,"opcache":true,"show_errors":false,` +
				`"extra":[{"name":"max_input_vars","value":"5000"}]}`,
		},
		{ReloadPHP, changing(func(client Client) ([]string, error) { return client.ReloadPHP(ctx) }), `{}`},
		{
			WriteSite,
			changing(func(client Client) ([]string, error) {
				return client.WriteSite(ctx, SiteFields{
					Username: "alice1", Domain: "example.org", Address: "203.0.113.10", CGI: true,
					Subdomains: []string{"blog"},
					Pointers:   []Pointer{{Name: "example.net", Alias: true}},
					Redirects:  []Redirect{{Path: "/old/*", Destination: "https://elsewhere.example/$1", Code: 301}},
					MimeTypes:  []MimeType{{Type: "text/plain", Extensions: []string{"log"}}},
					Handlers:   []Handler{{Handler: "cgi-script", Extensions: []string{"cgi", "pl"}}},
					Protected:  []ProtectedFolder{{Number: 2, Path: "members", Prompt: "Members"}},
					SSL:        true, Certificate: CertificateOwn, HTTPSRedirect: 301,
				})
			}),
			`{"username":"alice1","domain":"example.org","address":"203.0.113.10","suspended":false,"cgi":true,"subdomains":["blog"],` +
				`"pointers":[{"name":"example.net","alias":true}],` +
				`"redirects":[{"path":"/old/*","destination":"https://elsewhere.example/$1","code":301}],` +
				`"mime_types":[{"type":"text/plain","extensions":["log"]}],` +
				`"handlers":[{"handler":"cgi-script","extensions":["cgi","pl"]}],` +
				`"protected":[{"number":2,"path":"members","prompt":"Members"}],"ssl":true,"certificate":"own","https_redirect":301}`,
		},
		{RemoveSite, changing(func(client Client) ([]string, error) { return client.RemoveSite(ctx, inDomain) }), inDomainJSON},
		{
			WriteDefaultSites,
			changing(func(client Client) ([]string, error) {
				return client.WriteDefaultSites(ctx, DefaultSitesFields{Addresses: []string{"203.0.113.10"}})
			}),
			`{"addresses":["203.0.113.10"]}`,
		},
		{ReloadWebServer, changing(func(client Client) ([]string, error) { return client.ReloadWebServer(ctx) }), `{}`},
		{
			SetDirectoryUser,
			changing(func(client Client) ([]string, error) {
				return client.SetDirectoryUser(ctx, DirectoryUserFields{Username: "alice1", Domain: "example.org", Number: 2, Name: "anna", Password: "correct horse"})
			}),
			`{"username":"alice1","domain":"example.org","number":2,"name":"anna","password":"correct horse"}`,
		},
		{
			RemoveDirectoryUsers,
			changing(func(client Client) ([]string, error) {
				return client.RemoveDirectoryUsers(ctx, DirectoryUsersFields{Username: "alice1", Domain: "example.org", Number: 2, Names: []string{"anna"}})
			}),
			`{"username":"alice1","domain":"example.org","number":2,"names":["anna"]}`,
		},
		{
			WriteErrorPage,
			changing(func(client Client) ([]string, error) {
				return client.WriteErrorPage(ctx, ErrorPageTextFields{Username: "alice1", Domain: "example.org", Code: 404, Text: "Not here.\n"})
			}),
			`{"username":"alice1","domain":"example.org","code":404,"text":"Not here.\n"}`,
		},
		{RemoveErrorPage, changing(func(client Client) ([]string, error) { return client.RemoveErrorPage(ctx, page) }), pageJSON},
		{
			WriteLogRotation,
			changing(func(client Client) ([]string, error) { return client.WriteLogRotation(ctx, LogRotationFields{Keep: 3}) }),
			`{"keep":3}`,
		},
		{
			WriteZones,
			changing(func(client Client) ([]string, error) {
				return client.WriteZones(ctx, ZonesFields{
					Username: "alice1", Domain: "example.org", Pointers: []string{"example.net"}, Serial: 1765400000,
					Records: []ZoneRecord{{Name: "", Type: "MX", Value: "mail.example.org", Priority: 10}},
				})
			}),
			`{"username":"alice1","domain":"example.org","pointers":["example.net"],"serial":1765400000,` +
				`"records":[{"name":"","type":"MX","value":"mail.example.org","priority":10}]}`,
		},
		{RemoveZones, changing(func(client Client) ([]string, error) { return client.RemoveZones(ctx, inDomain) }), inDomainJSON},
		{ReloadNameServer, changing(func(client Client) ([]string, error) { return client.ReloadNameServer(ctx) }), `{}`},
		{
			SetFTPAccount,
			changing(func(client Client) ([]string, error) {
				return client.SetFTPAccount(ctx, FTPAccountFields{
					Username: "alice1", Access: "user", Domain: "example.org", Local: "anna", Password: "correct-horse", Locked: true,
				})
			}),
			`{"username":"alice1","access":"user","domain":"example.org","local":"anna","password":"correct-horse","locked":true}`,
		},
		{
			RemoveFTPAccounts,
			changing(func(client Client) ([]string, error) {
				return client.RemoveFTPAccounts(ctx, FTPAccountsFields{Username: "alice1", Domain: "example.org", Locals: []string{"anna"}})
			}),
			`{"username":"alice1","domain":"example.org","locals":["anna"]}`,
		},
		{RemoveAllFTP, changing(func(client Client) ([]string, error) { return client.RemoveAllFTP(ctx, inDomain) }), inDomainJSON},
		{
			LockFTP,
			changing(func(client Client) ([]string, error) {
				return client.LockFTP(ctx, LockFTPFields{Username: "alice1", Locked: true})
			}),
			`{"username":"alice1","locked":true}`,
		},
		{
			EndAccountProcesses,
			changing(func(client Client) ([]string, error) {
				return client.EndAccountProcesses(ctx, UserFields{Username: "alice1"})
			}),
			`{"username":"alice1"}`,
		},
		{
			WriteFTPServer,
			changing(func(client Client) ([]string, error) {
				return client.WriteFTPServer(ctx, FTPServerFields{
					StallSeconds: 600, AnonymousUploadBytes: 10485760,
					Anonymous: []AnonymousFTP{{Username: "alice1", Domain: "example.org", Address: "203.0.113.10", Upload: true}},
				})
			}),
			`{"stall_seconds":600,"anonymous_upload_bytes":10485760,` +
				`"anonymous":[{"username":"alice1","domain":"example.org","address":"203.0.113.10","upload":true}]}`,
		},
		{
			CreateDatabase,
			changing(func(client Client) ([]string, error) { return client.CreateDatabase(ctx, databaseUser) }),
			databaseUserJSON,
		},
		{
			CreateDatabaseUser,
			changing(func(client Client) ([]string, error) { return client.CreateDatabaseUser(ctx, databaseUser) }),
			databaseUserJSON,
		},
		{
			SetDatabasePassword,
			changing(func(client Client) ([]string, error) {
				return client.SetDatabasePassword(ctx, DatabasePasswordFields{Username: "alice1", User: "alice1_anna", Password: "correct-horse"})
			}),
			`{"username":"alice1","user":"alice1_anna","password":"correct-horse"}`,
		},
		{
			RemoveDatabaseUsers,
			changing(func(client Client) ([]string, error) {
				return client.RemoveDatabaseUsers(ctx, DatabaseUsersFields{Username: "alice1", Users: []string{"alice1_anna"}})
			}),
			`{"username":"alice1","users":["alice1_anna"]}`,
		},
		{
			RemoveDatabase,
			changing(func(client Client) ([]string, error) {
				return client.RemoveDatabase(ctx, RemoveDatabaseFields{Username: "alice1", Database: "alice1_shop", Users: []string{"alice1_anna"}})
			}),
			`{"username":"alice1","database":"alice1_shop","users":["alice1_anna"]}`,
		},
		{
			LockDatabaseUsers,
			changing(func(client Client) ([]string, error) {
				return client.LockDatabaseUsers(ctx, LockDatabaseUsersFields{Username: "alice1", Locked: true})
			}),
			`{"username":"alice1","locked":true}`,
		},
		{
			ReadDatabases,
			func(client Client) error {
				_, err := client.ReadDatabases(ctx, DatabasesFields{Username: "alice1", Databases: []string{"alice1_shop"}})
				return err
			},
			`{"username":"alice1","databases":["alice1_shop"]}`,
		},
		{
			CheckDatabaseLeftovers,
			changing(func(client Client) ([]string, error) {
				return client.CheckDatabaseLeftovers(ctx, DatabaseLeftoversFields{Username: "alice1", Databases: []string{"alice1_shop"}, Users: []string{"alice1_anna"}})
			}),
			`{"username":"alice1","databases":["alice1_shop"],"users":["alice1_anna"]}`,
		},
		{
			WriteMailServer,
			changing(func(client Client) ([]string, error) {
				return client.WriteMailServer(ctx, MailServerFields{Hostname: "server.example.net"})
			}),
			`{"hostname":"server.example.net"}`,
		},
		{
			MakeSelfSignedCertificate,
			func(client Client) error { _, _, err := client.MakeSelfSignedCertificate(ctx, subject); return err },
			subjectJSON,
		},
		{
			MakeCertificateRequest,
			func(client Client) error { _, _, err := client.MakeCertificateRequest(ctx, subject); return err },
			subjectJSON,
		},
		{
			StoreCertificate,
			func(client Client) error {
				_, _, err := client.StoreCertificate(ctx, CertificateTextFields{Username: "alice1", Domain: "example.org", Text: "pasted"})
				return err
			},
			`{"username":"alice1","domain":"example.org","text":"pasted"}`,
		},
		{
			StoreCACertificates,
			func(client Client) error {
				_, _, err := client.StoreCACertificates(ctx, CertificateTextFields{Username: "alice1", Domain: "example.org", Text: ""})
				return err
			},
			`{"username":"alice1","domain":"example.org","text":""}`,
		},
		{
			RemoveCertificate,
			changing(func(client Client) ([]string, error) {
				return client.RemoveCertificate(ctx, RemoveCertificateFields{Username: "alice1", Domain: "example.org", WithRequest: true})
			}),
			`{"username":"alice1","domain":"example.org","with_request":true}`,
		},
		{ReadCertificate, func(client Client) error { _, err := client.ReadCertificate(ctx, inDomain); return err }, inDomainJSON},
		{
			RequestCertificate,
			func(client Client) error {
				_, _, err := client.RequestCertificate(ctx, RequestCertificateFields{Username: "alice1", Domain: "example.org", Names: []string{"example.org"}})
				return err
			},
			`{"username":"alice1","domain":"example.org","names":["example.org"]}`,
		},
		{
			RequestServerCertificate,
			func(client Client) error {
				_, _, err := client.RequestServerCertificate(ctx, RequestServerCertificateFields{Hostname: "web-01.example.net", Pair: PairPanel})
				return err
			},
			`{"hostname":"web-01.example.net","pair":"panel"}`,
		},
		{
			WriteCrontab,
			changing(func(client Client) ([]string, error) {
				return client.WriteCrontab(ctx, CrontabFields{Username: "alice1", Jobs: []CronJob{
					{Minute: "*/5", Hour: "*", Day: "*", Month: "*", Weekday: "*", Command: "date +%F"},
				}})
			}),
			`{"username":"alice1","jobs":[{"minute":"*/5","hour":"*","day":"*","month":"*","weekday":"*","command":"date +%F"}]}`,
		},
		{
			RemoveCrontab,
			changing(func(client Client) ([]string, error) {
				return client.RemoveCrontab(ctx, UserFields{Username: "alice1"})
			}),
			`{"username":"alice1"}`,
		},
		{
			WriteMailDomain,
			changing(func(client Client) ([]string, error) {
				return client.WriteMailDomain(ctx, MailDomainFields{
					Username: "alice1", Domain: "example.org", Address: "203.0.113.10", Pointers: []string{"example.net"}, Local: true,
					Mailboxes: []Mailbox{{Name: "info", SizeMB: 100}}, Forwarders: []Forwarder{{Name: "team", Destination: ":blackhole:"}},
					Autoresponders: []Autoresponder{{Name: "info", CC: ""}}, Vacations: []Vacation{{Name: "info", Start: 1765400000, End: 1766000000}},
					CatchAll: ":blackhole:", BlockedAddresses: []string{"spam@spam.example"}, BlockedDomains: []string{"spam.example"},
					BlockedWords: []string{"pills"}, MaxKB: 10240, Adult: true,
				})
			}),
			`{"username":"alice1","domain":"example.org","address":"203.0.113.10","pointers":["example.net"],"suspended":false,"local":true,` +
				`"mailboxes":[{"name":"info","size_mb":100}],"forwarders":[{"name":"team","destination":":blackhole:"}],` +
				`"autoresponders":[{"name":"info","cc":""}],"vacations":[{"name":"info","start":1765400000,"end":1766000000}],` +
				`"catch_all":":blackhole:","blocked_addresses":["spam@spam.example"],"blocked_domains":["spam.example"],` +
				`"blocked_words":["pills"],"max_kb":10240,"adult":true}`,
		},
		{
			SetMailText,
			changing(func(client Client) ([]string, error) {
				return client.SetMailText(ctx, MailTextFields{Username: "alice1", Domain: "example.org", Kind: MailTextVacation, Name: "info", Text: "Away."})
			}),
			`{"username":"alice1","domain":"example.org","kind":"vacation","name":"info","text":"Away."}`,
		},
		{
			SetMailPassword,
			changing(func(client Client) ([]string, error) {
				return client.SetMailPassword(ctx, MailPasswordFields{Username: "alice1", Mailbox: "info@example.org", Password: "correct-horse-battery"})
			}),
			`{"username":"alice1","mailbox":"info@example.org","password":"correct-horse-battery"}`,
		},
		{
			LockMainMailbox,
			changing(func(client Client) ([]string, error) {
				return client.LockMainMailbox(ctx, LockMainMailboxFields{Username: "alice1", Locked: true})
			}),
			`{"username":"alice1","locked":true}`,
		},
		{
			RemoveMailFolders,
			changing(func(client Client) ([]string, error) {
				return client.RemoveMailFolders(ctx, MailFoldersFields{Username: "alice1", Domain: "example.org", Names: []string{"old"}})
			}),
			`{"username":"alice1","domain":"example.org","names":["old"]}`,
		},
		{RemoveMailDomain, changing(func(client Client) ([]string, error) { return client.RemoveMailDomain(ctx, inDomain) }), inDomainJSON},
		{
			SendMail,
			changing(func(client Client) ([]string, error) {
				return client.SendMail(ctx, MailMessageFields{To: "anna@example.net", Subject: "Hello", Text: "Some text."})
			}),
			`{"to":"anna@example.net","subject":"Hello","text":"Some text."}`,
		},
		{ReadMailUsage, func(client Client) error { _, err := client.ReadMailUsage(ctx, inDomain); return err }, inDomainJSON},
		{
			KeepServerCertificate,
			func(client Client) error {
				_, _, err := client.KeepServerCertificate(ctx, ServerCertificateFields{Hostname: "server.example.net"})
				return err
			},
			`{"hostname":"server.example.net"}`,
		},
		{ReadErrorPages, func(client Client) error { _, err := client.ReadErrorPages(ctx, inDomain); return err }, inDomainJSON},
		{ReadErrorPage, func(client Client) error { _, err := client.ReadErrorPage(ctx, page); return err }, pageJSON},
		{
			ListFolders,
			func(client Client) error {
				_, err := client.ListFolders(ctx, FolderFields{Username: "alice1", Domain: "example.org", Path: "members"})
				return err
			},
			`{"username":"alice1","domain":"example.org","path":"members"}`,
		},
		{
			MakeStorageKey,
			func(client Client) error {
				_, _, err := client.MakeStorageKey(ctx, StorageKeyFields{Storage: 2, Replace: true})
				return err
			},
			`{"storage":2,"replace":true}`,
		},
		{
			RemoveStorageKey,
			changing(func(client Client) ([]string, error) {
				return client.RemoveStorageKey(ctx, StorageNumberFields{Storage: 2})
			}),
			`{"storage":2}`,
		},
		{
			CheckStorage,
			changing(func(client Client) ([]string, error) { return client.CheckStorage(ctx, storage) }),
			storageJSON + "}",
		},
		{
			SendBackup,
			changing(func(client Client) ([]string, error) {
				return client.SendBackup(ctx, SendBackupFields{StorageFields: storage, Run: "20261212-030000", Username: "alice1"})
			}),
			storageJSON + `,"run":"20261212-030000","username":"alice1"}`,
		},
		{
			RemoveStored,
			changing(func(client Client) ([]string, error) {
				return client.RemoveStored(ctx, RemoveStoredFields{StorageFields: storage, Files: []StoredFile{{Run: "20261212-030000", Username: "alice1"}}})
			}),
			storageJSON + `,"files":[{"run":"20261212-030000","username":"alice1"}]}`,
		},
		{
			RemoveRun,
			changing(func(client Client) ([]string, error) { return client.RemoveRun(ctx, RunFields{Run: "20261212-030000"}) }),
			`{"run":"20261212-030000"}`,
		},
		{
			WriteFirewall,
			changing(func(client Client) ([]string, error) {
				return client.WriteFirewall(ctx, FirewallFields{
					Enabled: true, PanelPort: 2222,
					Rules:   []FirewallRule{{Ports: "80, 443", Protocol: "tcp", Source: ""}},
					Blocked: []BlockedAddress{{Address: "203.0.113.9", Seconds: 3600}},
				})
			}),
			`{"enabled":true,"panel_port":2222,"rules":[{"ports":"80, 443","protocol":"tcp","source":""}],"blocked":[{"address":"203.0.113.9","seconds":3600}]}`,
		},
		{ReadFTPSignInFailures, reading(func(client Client) (any, error) {
			return client.ReadFTPSignInFailures(ctx, FTPSignInFailuresFields{Since: 1796956946})
		}), `{"since":1796956946}`},
		{ReadUpdates, reading(func(client Client) (any, error) { return client.ReadUpdates(ctx) }), `{}`},
		{RefreshUpdates, changing(func(client Client) ([]string, error) { return client.RefreshUpdates(ctx) }), `{}`},
		{InstallUpdates, changing(func(client Client) ([]string, error) { return client.InstallUpdates(ctx) }), `{}`},
		{WriteAutomaticUpdates, changing(func(client Client) ([]string, error) {
			return client.WriteAutomaticUpdates(ctx, AutomaticUpdatesFields{Install: true, Restart: false})
		}), `{"install":true,"restart":false}`},
		{RestartServer, changing(func(client Client) ([]string, error) { return client.RestartServer(ctx) }), `{}`},
		{ReadSSH, reading(func(client Client) (any, error) { return client.ReadSSH(ctx) }), `{}`},
		{WriteSSHServer, changing(func(client Client) ([]string, error) {
			return client.WriteSSHServer(ctx, SSHServerFields{PasswordLogins: PasswordLoginsOff})
		}), `{"password_logins":"off"}`},
		{WriteRootKeys, changing(func(client Client) ([]string, error) {
			return client.WriteRootKeys(ctx, RootKeysFields{Keys: []SSHKey{{Type: "ssh-ed25519", Key: "AAAA"}}})
		}), `{"keys":[{"type":"ssh-ed25519","key":"AAAA"}]}`},
		{WriteAccountSSH, changing(func(client Client) ([]string, error) {
			return client.WriteAccountSSH(ctx, AccountSSHFields{Username: "alice1", ShellAccess: true, Keys: []SSHKey{}})
		}), `{"username":"alice1","shell_access":true,"keys":[]}`},
		{LockSystemUser, changing(func(client Client) ([]string, error) {
			return client.LockSystemUser(ctx, LockSystemUserFields{Username: "alice1", Locked: true})
		}), `{"username":"alice1","locked":true}`},
		{ReadServices, reading(func(client Client) (any, error) { return client.ReadServices(ctx) }), `{}`},
		{ControlService, changing(func(client Client) ([]string, error) {
			return client.ControlService(ctx, ServiceFields{Unit: "apache2.service", Action: "restart"})
		}), `{"unit":"apache2.service","action":"restart"}`},
		{ReadRootVersion, reading(func(client Client) (any, error) { return client.ReadRootVersion(ctx) }), `{}`},
		{ReadLog, reading(func(client Client) (any, error) {
			return client.ReadLog(ctx, LogFields{Log: "mail", Since: 3600, Contains: "rejected"})
		}), `{"log":"mail","since":3600,"contains":"rejected"}`},
		{CountDiskUsage, reading(func(client Client) (any, error) { return client.CountDiskUsage(ctx, UserFields{Username: "alice1"}) }), `{"username":"alice1"}`},
		{ReadFileSystems, reading(func(client Client) (any, error) { return client.ReadFileSystems(ctx) }), `{}`},
		{StagePanelUpdate, changing(func(client Client) ([]string, error) {
			return client.StagePanelUpdate(ctx, StagePanelUpdateFields{Version: "0.11.0", Entry: 42})
		}), `{"version":"0.11.0","entry":42}`},
		{ReadPanelUpdate, reading(func(client Client) (any, error) {
			return client.ReadPanelUpdate(ctx, ReadPanelUpdateFields{Version: "0.10.0"})
		}), `{"version":"0.10.0"}`},
	}
	for _, test := range tests {
		t.Run(string(test.operation), func(t *testing.T) {
			socketPath, received := startRootService(t, `{"ok":true,"result":{}}`+"\n")
			if err := test.call(Client{SocketPath: socketPath}); err != nil {
				t.Errorf("got error %v, want none", err)
			}
			wantLine := `{"operation":"` + string(test.operation) + `","fields":` + test.wantFields + "}\n"
			if line := <-received; line != wantLine {
				t.Errorf("sent %q, want %q", line, wantLine)
			}
		})
	}
}

func TestClientReturnsTheResultOfAChangeWithItsOutput(t *testing.T) {
	done, _ := startRootService(t, `{"ok":true,"output":["made a self-signed certificate for server.example.net"],"result":{"server":{"facts":{"fingerprint":"ab"},"is_new":true},"panel":{"facts":{"fingerprint":"cd"},"is_new":false}}}`+"\n")
	kept, output, err := Client{SocketPath: done}.KeepServerCertificate(context.Background(), ServerCertificateFields{})
	if err != nil || kept.Server.Facts.Fingerprint != "ab" || !kept.Server.IsNew || kept.Panel.Facts.Fingerprint != "cd" || kept.Panel.IsNew {
		t.Errorf("got %+v, %v", kept, err)
	}
	if !slices.Equal(output, []string{"made a self-signed certificate for server.example.net"}) {
		t.Errorf("got the output %q", output)
	}

	failed, _ := startRootService(t, `{"ok":false,"error":"failed","output":["permission denied"]}`+"\n")
	_, output, err = Client{SocketPath: failed}.KeepServerCertificate(context.Background(), ServerCertificateFields{})
	if !isRefusal(err) || !slices.Equal(output, []string{"permission denied"}) {
		t.Errorf("a refusal: got %q, %v", output, err)
	}
}

func TestClientReturnsTheOutputAlsoBesideARefusal(t *testing.T) {
	done, _ := startRootService(t, `{"ok":true,"output":["wrote /etc/apache2/sites-available/panel-example.org.conf"]}`+"\n")
	output, err := Client{SocketPath: done}.WriteSite(context.Background(), SiteFields{})
	if err != nil || !slices.Equal(output, []string{"wrote /etc/apache2/sites-available/panel-example.org.conf"}) {
		t.Errorf("a change that was done: output %q, %v", output, err)
	}

	failed, _ := startRootService(t, `{"ok":false,"error":"the web server did not accept its configuration","output":["Syntax error on line 3","exit status 1"]}`+"\n")
	output, err = Client{SocketPath: failed}.ReloadWebServer(context.Background())
	if !isRefusal(err) || err.Error() != "the web server did not accept its configuration" {
		t.Errorf("a failed test: got error %v, want the refusal", err)
	}
	if !slices.Equal(output, []string{"Syntax error on line 3", "exit status 1"}) {
		t.Errorf("a failed test: output %q, want the words of the test", output)
	}
}

func TestClientReturnsTheResultOfAnOperationThatReads(t *testing.T) {
	ctx := context.Background()
	inDomain := DomainFields{Username: "alice1", Domain: "example.org"}

	withPages, _ := startRootService(t, `{"ok":true,"result":{"codes":[401,404]}}`+"\n")
	pages, err := Client{SocketPath: withPages}.ReadErrorPages(ctx, inDomain)
	if err != nil || !slices.Equal(pages.Codes, []int{401, 404}) {
		t.Errorf("ReadErrorPages = %+v, %v", pages, err)
	}

	withPage, _ := startRootService(t, `{"ok":true,"result":{"exists":true,"is_editable":true,"text":"<h1>Not here</h1>\n"}}`+"\n")
	page, err := Client{SocketPath: withPage}.ReadErrorPage(ctx, ErrorPageFields{Username: "alice1", Domain: "example.org", Code: 404})
	if want := (ErrorPage{Exists: true, IsEditable: true, Text: "<h1>Not here</h1>\n"}); err != nil || page != want {
		t.Errorf("ReadErrorPage = %+v, %v; want %+v", page, err, want)
	}

	withFolders, _ := startRootService(t, `{"ok":true,"result":{"exists":true,"folders":[{"name":"beta","mode":493,"modified_unix":1796200000}],"unprotectable":2,"is_cut":true}}`+"\n")
	list, err := Client{SocketPath: withFolders}.ListFolders(ctx, FolderFields{Username: "alice1", Domain: "example.org"})
	wantFolder := Folder{Name: "beta", Mode: 0o755, ModifiedUnix: 1796200000}
	if err != nil || !list.Exists || len(list.Folders) != 1 || list.Folders[0] != wantFolder || list.Unprotectable != 2 || !list.IsCut {
		t.Errorf("ListFolders = %+v, %v", list, err)
	}

	refused, _ := startRootService(t, `{"ok":false,"error":"the system has no user of that name"}`+"\n")
	if _, err := (Client{SocketPath: refused}).ReadErrorPages(ctx, inDomain); !isRefusal(err) {
		t.Errorf("a refused read: got error %v, want the refusal", err)
	}

	withoutResult, _ := startRootService(t, `{"ok":true}`+"\n")
	if _, err := (Client{SocketPath: withoutResult}).ReadErrorPages(ctx, inDomain); err == nil || isRefusal(err) {
		t.Errorf("an answer without its result: got error %v, want one that is no refusal", err)
	}
}

func TestClientReadsNoAnswerLongerThanTheLimit(t *testing.T) {
	fits := `{"ok":true,"output":["` + strings.Repeat("x", MaxAnswerBytes-len(`{"ok":true,"output":[""]}`)-1) + `"]}` + "\n"
	socketPath, _ := startRootService(t, fits)
	if _, err := (Client{SocketPath: socketPath}).ReloadPHP(context.Background()); err != nil {
		t.Errorf("an answer of exactly %d bytes: got error %v, want none", len(fits), err)
	}

	tooLong := `{"ok":true,"output":["` + strings.Repeat("x", MaxAnswerBytes) + `"]}` + "\n"
	socketPath, _ = startRootService(t, tooLong)
	if _, err := (Client{SocketPath: socketPath}).ReloadPHP(context.Background()); err == nil || isRefusal(err) {
		t.Errorf("an answer of %d bytes: got error %v, want one that is no refusal", len(tooLong), err)
	}
}

func TestClientReturnsTheRootServicesErrorText(t *testing.T) {
	socketPath, _ := startRootService(t, `{"ok":false,"error":"the system already has a user of that name"}`+"\n")
	err := Client{SocketPath: socketPath}.CreateUser(context.Background(), "alice1")
	if err == nil || err.Error() != "the system already has a user of that name" {
		t.Errorf("got error %v, want the root service's text", err)
	}
	if !isRefusal(err) {
		t.Errorf("error %#v is not marked as a refusal by the root service", err)
	}
}

// Rule: a refusal of delete_user names what still holds the username in its error, for the log,
// and tells a package that does not import rootapi whether the database server may still hold
// something under the name (exists, unreachable) or the refusal is another one.
func TestClientDeleteUserRefusals(t *testing.T) {
	for _, test := range []struct {
		answer                 string
		wantError              string
		isHeldByDatabaseServer bool
	}{
		{`{"ok":false,"error":"exists","output":["the database server still holds the database \"alice1_x\""]}`, `exists: the database server still holds the database "alice1_x"`, true},
		{`{"ok":false,"error":"unreachable","output":["ERROR 2002 (HY000): Can't connect"]}`, "unreachable: ERROR 2002 (HY000): Can't connect", true},
		{`{"ok":false,"error":"that system user was not made by the panel"}`, "that system user was not made by the panel", false},
	} {
		socketPath, _ := startRootService(t, test.answer+"\n")
		err := Client{SocketPath: socketPath}.DeleteUser(context.Background(), "alice1")
		if !isRefusal(err) || err.Error() != test.wantError {
			t.Errorf("DeleteUser answered %v, want the refusal %q", err, test.wantError)
		}
		var held interface{ DatabaseServerMayHold() bool }
		if isHeld := errors.As(err, &held) && held.DatabaseServerMayHold(); isHeld != test.isHeldByDatabaseServer {
			t.Errorf("DeleteUser answered %v, held by the database server %t, want %t", err, isHeld, test.isHeldByDatabaseServer)
		}
	}
}

// isRefusal looks for a refusal the way a package that does not import rootapi does.
func isRefusal(err error) bool {
	var refused interface{ RootServiceRefused() bool }
	return errors.As(err, &refused) && refused.RootServiceRefused()
}

// Only an answer of the root service is a refusal: the account service shows a refusal next to the
// username field, and an unreachable root service is not something to fix in a form.
func TestClientErrorsThatAreNotRefusals(t *testing.T) {
	notJSON, _ := startRootService(t, "")
	answering, _ := startRootService(t, `{"ok":true}`+"\n")
	tests := []struct {
		name     string
		client   Client
		username string
	}{
		{"no root service", Client{SocketPath: filepath.Join(t.TempDir(), "missing.sock")}, "alice1"},
		{"an answer that is not JSON", Client{SocketPath: notJSON}, "alice1"},
		{"a name the client itself turns down", Client{SocketPath: answering}, "root"},
	}
	for _, test := range tests {
		err := test.client.CreateUser(context.Background(), test.username)
		if err == nil {
			t.Errorf("%s: no error", test.name)
		}
		if isRefusal(err) {
			t.Errorf("%s: error %v is marked as a refusal by the root service", test.name, err)
		}
	}
}

// A root service that refuses the caller does not read the request before it answers and closes.
func TestClientReturnsARefusalSentWithoutReadingTheRequest(t *testing.T) {
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		conn.Write([]byte(`{"ok":false,"error":"caller not allowed"}` + "\n"))
		conn.Close()
	}()

	err = Client{SocketPath: socketPath}.CreateUser(context.Background(), "alice1")
	if err == nil || err.Error() != "caller not allowed" {
		t.Errorf("got error %v, want the root service's text", err)
	}
}

func TestClientChecksTheNameBeforeConnecting(t *testing.T) {
	socketPath, received := startRootService(t, `{"ok":true}`+"\n")
	client := Client{SocketPath: socketPath}
	for _, name := range []string{"root", "Alice", "abc", "alice1\n"} {
		if err := client.CreateUser(context.Background(), name); err == nil {
			t.Errorf("CreateUser(%q) = nil, want an error", name)
		}
		if err := client.DeleteUser(context.Background(), name); err == nil {
			t.Errorf("DeleteUser(%q) = nil, want an error", name)
		}
	}
	if len(received) != 0 {
		t.Errorf("the root service got a request for an invalid name: %q", <-received)
	}
}

func TestClientFailsWithoutARootService(t *testing.T) {
	client := Client{SocketPath: filepath.Join(t.TempDir(), "missing.sock")}
	if err := client.CreateUser(context.Background(), "alice1"); err == nil {
		t.Error("got no error, want one")
	}
}

func TestClientFailsOnAnAnswerThatIsNotJSON(t *testing.T) {
	socketPath, _ := startRootService(t, "")
	if err := (Client{SocketPath: socketPath}).CreateUser(context.Background(), "alice1"); err == nil {
		t.Error("got no error, want one")
	}
}

func TestClientStopsWhenTheContextEnds(t *testing.T) {
	// This root service accepts the connection and then never answers.
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	ctx, cancel := context.WithCancel(context.Background())
	failed := make(chan error)
	go func() { failed <- Client{SocketPath: socketPath}.CreateUser(ctx, "alice1") }()
	conn, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	cancel()
	if err := <-failed; !errors.Is(err, context.Canceled) {
		t.Errorf("got error %v, want %v", err, context.Canceled)
	}
}

// The client gives up by itself: its caller's context may have no end of its own.
func TestClientWaitsNoLongerThanTheAnswerWait(t *testing.T) {
	// This root service accepts the connection and then never answers.
	socketPath := filepath.Join(t.TempDir(), "root.sock")
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	client := Client{SocketPath: socketPath, answerWait: 50 * time.Millisecond}
	started := time.Now()
	_, err = client.ReloadWebServer(context.Background())
	if !errors.Is(err, context.DeadlineExceeded) || isRefusal(err) {
		t.Errorf("got error %v, want %v", err, context.DeadlineExceeded)
	}
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("gave up after %s, want it soon after the wait", waited)
	}
	if (Client{}).wait() != 90*time.Second {
		t.Errorf("a client waits %s for an answer, want 90 seconds", (Client{}).wait())
	}
	if wait := (Client{}).waitingForCertbot().wait(); wait != 230*time.Second {
		t.Errorf("a client waits %s for an operation that starts certbot, want 230 seconds", wait)
	}
	if wait := (Client{}).waitingForDeploy().wait(); wait != 930*time.Second {
		t.Errorf("a client waits %s for deploy, want 930 seconds", wait)
	}
	if wait := (Client{}).waitingForTransfer().wait(); wait != 21670*time.Second {
		t.Errorf("a client waits %s for a transfer, want 21670 seconds", wait)
	}
}

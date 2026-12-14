package rootservice

import (
	"encoding/json/jsontext"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/rootapi"
)

// aliceWithAHome returns a machine on which alice's home folder is there and belongs to her:
// to whoever runs the tests.
func aliceWithAHome(t *testing.T) (*job, *fakeSystem, string) {
	t.Helper()
	skipBelowAccountUids(t)
	system := twoAccounts()
	system.accounts = map[string]Account{alice: {Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: "/home/" + alice}}
	job := newJob(t, system)
	home := job.path("/home/" + alice)
	if err := os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	return job, system, home
}

func mkdir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func TestMakeSiteFoldersOpensTheHomeForTheWebServerAndHandsOverTheWork(t *testing.T) {
	job, system, home := aliceWithAHome(t)

	ask(t, job, rootapi.MakeSiteFolders, rootapi.DomainFields{Username: alice, Domain: aliceDomain})

	if want := []string{home + " www-data"}; !slices.Equal(system.groupsSet, want) {
		t.Errorf("set the groups %q, want %q", system.groupsSet, want)
	}
	if info, err := os.Stat(home); err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("the home folder has mode %v (%v), want 0750", info.Mode().Perm(), err)
	}
	wantTask := AccountTask{Uid: uint32(os.Getuid()), Home: home, Operation: rootapi.MakeSiteFolders, Domain: aliceDomain}
	if tasks := system.tasksGiven(); len(tasks) != 1 || !reflect.DeepEqual(tasks[0], wantTask) {
		t.Errorf("gave the account work %+v, want only %+v", tasks, wantTask)
	}
}

func TestMakeSiteFoldersLeavesAHomeAloneThatIsNotTheAccountsFolder(t *testing.T) {
	tests := []struct {
		about   string
		prepare func(t *testing.T, system *fakeSystem, home string)
	}{
		{"a home folder that belongs to someone else", func(t *testing.T, system *fakeSystem, home string) {
			system.accounts[alice] = Account{Uid: uint32(os.Getuid()) + 1, Gid: uint32(os.Getgid()), Home: "/home/" + alice}
		}},
		{"a link where the home folder should be", func(t *testing.T, system *fakeSystem, home string) {
			elsewhere := t.TempDir()
			if err := os.Remove(home); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(elsewhere, home); err != nil {
				t.Fatal(err)
			}
		}},
		{"a file where the home folder should be", func(t *testing.T, system *fakeSystem, home string) {
			if err := os.Remove(home); err != nil {
				t.Fatal(err)
			}
			writeFile(t, home, "")
		}},
		{"no home folder", func(t *testing.T, system *fakeSystem, home string) {
			if err := os.Remove(home); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, test := range tests {
		t.Run(test.about, func(t *testing.T) {
			job, system, home := aliceWithAHome(t)
			test.prepare(t, system, home)
			filesBefore := filesOf(t, job)

			refused(t, job, rootapi.MakeSiteFolders, rootapi.DomainFields{Username: alice, Domain: aliceDomain})
			checkNothingWasDone(t, job, filesBefore)
			if info, err := os.Lstat(home); err == nil && info.Mode().Perm() == 0o750 {
				t.Error("the mode of what stands at the home folder was changed")
			}
		})
	}
}

func TestHomeOperationsHandTheCheckedTaskToTheAccountWork(t *testing.T) {
	inDomain := rootapi.DomainFields{Username: alice, Domain: aliceDomain}
	subdomain := rootapi.SubdomainFields{Username: alice, Domain: aliceDomain, Label: "blog"}
	page := rootapi.ErrorPageFields{Username: alice, Domain: aliceDomain, Code: 404}
	tests := []struct {
		operation rootapi.Operation
		fields    any
		wantTask  AccountTask
	}{
		{rootapi.RemoveSiteFolders, inDomain, AccountTask{Operation: rootapi.RemoveSiteFolders, Domain: aliceDomain}},
		{rootapi.MakeSubdomainFolder, subdomain, AccountTask{Operation: rootapi.MakeSubdomainFolder, Domain: aliceDomain, Label: "blog"}},
		{rootapi.RemoveSubdomainFolder, subdomain, AccountTask{Operation: rootapi.RemoveSubdomainFolder, Domain: aliceDomain, Label: "blog"}},
		{rootapi.ReadErrorPages, inDomain, AccountTask{Operation: rootapi.ReadErrorPages, Domain: aliceDomain}},
		{rootapi.ReadErrorPage, page, AccountTask{Operation: rootapi.ReadErrorPage, Domain: aliceDomain, Code: 404}},
		{
			rootapi.WriteErrorPage,
			rootapi.ErrorPageTextFields{Username: alice, Domain: aliceDomain, Code: 404, Text: "Not here.\n"},
			AccountTask{Operation: rootapi.WriteErrorPage, Domain: aliceDomain, Code: 404, Text: "Not here.\n"},
		},
		{rootapi.RemoveErrorPage, page, AccountTask{Operation: rootapi.RemoveErrorPage, Domain: aliceDomain, Code: 404}},
		{
			rootapi.ListFolders,
			rootapi.FolderFields{Username: alice, Domain: aliceDomain, Path: "members/area"},
			AccountTask{Operation: rootapi.ListFolders, Domain: aliceDomain, Path: "members/area"},
		},
	}
	for _, test := range tests {
		t.Run(string(test.operation), func(t *testing.T) {
			system := twoAccounts()
			system.workResult = jsontext.Value(`{"what":"the copy answered"}`)
			job := newJob(t, system)
			filesBefore := filesOf(t, job)

			result := ask(t, job, test.operation, test.fields)

			test.wantTask.Uid = uidOfFakeAccounts
			test.wantTask.Home = job.path("/home/" + alice)
			if tasks := system.tasksGiven(); len(tasks) != 1 || !reflect.DeepEqual(tasks[0], test.wantTask) {
				t.Errorf("gave the account work %+v, want only %+v", tasks, test.wantTask)
			}
			isReading := strings.HasPrefix(string(test.operation), "read_") || test.operation == rootapi.ListFolders
			if isReading != (result != nil) {
				t.Errorf("answered the result %s; an operation that reads has one and no other", result)
			}
			// All of it happens in the home folder, as the account: the root service itself
			// touches nothing and runs no program.
			checkNothingButTheTaskWasDone(t, job, filesBefore)
		})
	}
}

func checkNothingButTheTaskWasDone(t *testing.T, job *job, filesBefore map[string]string) {
	t.Helper()
	system := job.system.(*fakeSystem)
	system.tasks = nil
	checkNothingWasDone(t, job, filesBefore)
}

func TestTheErrorOfTheAccountWorkIsTheOperationsError(t *testing.T) {
	system := twoAccounts()
	system.doWork = func(AccountTask) (jsontext.Value, error) {
		return nil, os.ErrPermission
	}
	err := refused(t, newJob(t, system), rootapi.MakeSubdomainFolder, rootapi.SubdomainFields{Username: alice, Domain: aliceDomain, Label: "blog"})
	if err != os.ErrPermission {
		t.Errorf("got error %v, want the one of the account work", err)
	}
}

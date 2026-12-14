package rootservice

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"syscall"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// blocksOf is what the files take on the disk, as count_disk_usage counts them.
func blocksOf(t *testing.T, paths ...string) int64 {
	t.Helper()
	var bytes int64
	for _, path := range paths {
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		bytes += info.Sys().(*syscall.Stat_t).Blocks * blockBytes
	}
	return bytes
}

// aliceHome makes a home with a site, a domain's mail, the main mailbox, a link out of the home,
// a file with two names, the second one walked last, and a folder that breaks the domain rule.
func aliceHome(t *testing.T, job *job) string {
	t.Helper()
	home := job.path(homeFolders + alice)
	files := map[string]int{
		"domains/example.org/public_html/index.php": 9000,
		"domains/example.org/mail/info/new/1":       20000,
		"Maildir/cur/1":                             5000,
		"domains/Not_A_Domain/file":                 3000,
		"notes.txt":                                 100,
	}
	for name, size := range files {
		writeFile(t, filepath.Join(home, name), string(make([]byte, size)))
	}
	writeFile(t, job.path("/var/outside"), string(make([]byte, 100000)))
	if err := os.Symlink(job.path("/var/outside"), filepath.Join(home, "domains/example.org/public_html/outside")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(home, "domains/example.org/mail/info/new/1"), filepath.Join(home, "zz-second-name")); err != nil {
		t.Fatal(err)
	}
	return home
}

func diskJob(t *testing.T) *job {
	t.Helper()
	system := aliceInThePanelsGroup()
	system.accounts = map[string]Account{alice: {Uid: uint32(os.Getuid()), Gid: uint32(os.Getgid()), Home: homeFolders + alice}}
	return newJob(t, system)
}

func TestCountHomeCountsEveryBlockOnceAndFollowsNoLink(t *testing.T) {
	job := diskJob(t)
	home := aliceHome(t, job)
	var every []string
	filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if path != filepath.Join(home, "zz-second-name") {
			every = append(every, path)
		}
		return nil
	})

	usage, err := countHome(home, maxDiskWalkEntries, time.Now().Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}

	example := filepath.Join(home, "domains/example.org")
	want := rootapi.DiskUsage{
		HomeBytes: blocksOf(t, every...),
		MailBytes: blocksOf(t, filepath.Join(home, "Maildir"), filepath.Join(home, "Maildir/cur"), filepath.Join(home, "Maildir/cur/1"),
			filepath.Join(example, "mail"), filepath.Join(example, "mail/info"), filepath.Join(example, "mail/info/new"), filepath.Join(example, "mail/info/new/1")),
		Domains: []rootapi.DomainUsage{{Domain: "example.org", Bytes: blocksOf(t, example, filepath.Join(example, "public_html"),
			filepath.Join(example, "public_html/index.php"), filepath.Join(example, "public_html/outside"),
			filepath.Join(example, "mail"), filepath.Join(example, "mail/info"), filepath.Join(example, "mail/info/new"), filepath.Join(example, "mail/info/new/1"))}},
	}
	if !reflect.DeepEqual(usage, want) {
		t.Errorf("counted %+v, want %+v", usage, want)
	}
	if usage.HomeBytes >= blocksOf(t, job.path("/var/outside")) {
		t.Errorf("counted %d bytes, which holds the file the link leads to", usage.HomeBytes)
	}
}

func TestCountHomeIsPartialPastItsBounds(t *testing.T) {
	job := diskJob(t)
	home := aliceHome(t, job)

	if usage, _ := countHome(home, 3, time.Now().Add(time.Minute)); !usage.IsPartial {
		t.Error("counted past the entry cap without being partial")
	}
	if usage, _ := countHome(home, maxDiskWalkEntries, time.Now()); !usage.IsPartial || usage.HomeBytes != 0 {
		t.Errorf("counted %+v past the deadline, want nothing and partial", usage)
	}
	if os.Geteuid() == 0 {
		t.Skip("root reads every folder")
	}
	locked := filepath.Join(home, "domains/example.org/mail")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if usage, _ := countHome(home, maxDiskWalkEntries, time.Now().Add(time.Minute)); !usage.IsPartial {
		t.Error("counted past a folder it could not read without being partial")
	}
}

// countDiskUsage asks a server on the job's machine for alice's count.
func countDiskUsage(t *testing.T, job *job) rootapi.Answer {
	t.Helper()
	server, _ := newTestServer(t, job.system)
	server.fileRoot = job.fileRoot
	return server.operateBeside(userRequest(t, rootapi.CountDiskUsage, alice), besideOperations[rootapi.CountDiskUsage])
}

func TestCountDiskUsageAnswersTheCount(t *testing.T) {
	job := diskJob(t)
	aliceHome(t, job)

	answer := countDiskUsage(t, job)

	wantAnswerOK(t, answer)
	var usage rootapi.DiskUsage
	if err := json.Unmarshal(answer.Result, &usage); err != nil {
		t.Fatal(err)
	}
	if usage.HomeBytes == 0 || len(usage.Domains) != 1 {
		t.Errorf("answered %+v", usage)
	}
}

func TestCountDiskUsageRefusesAHomeThatIsNotTheAccounts(t *testing.T) {
	tests := map[string]func(t *testing.T, job *job){
		"no home": func(*testing.T, *job) {},
		"a link in place of the home": func(t *testing.T, job *job) {
			if err := os.MkdirAll(job.path("/srv/elsewhere"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(job.path("/home"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(job.path("/srv/elsewhere"), job.path(homeFolders+alice)); err != nil {
				t.Fatal(err)
			}
		},
		"a file in place of the home": func(t *testing.T, job *job) { writeFile(t, job.path(homeFolders+alice), "") },
	}
	for about, prepare := range tests {
		t.Run(about, func(t *testing.T) {
			job := diskJob(t)
			prepare(t, job)
			wantRefusal(t, countDiskUsage(t, job), rootapi.CodeInvalid)
		})
	}
	job := diskJob(t)
	job.system.(*fakeSystem).accounts[alice] = Account{Uid: uint32(os.Getuid()) + 1, Gid: 1, Home: homeFolders + alice}
	aliceHome(t, job)
	wantRefusal(t, countDiskUsage(t, job), rootapi.CodeInvalid)
}

func TestReadFileSystemsAnswersTheDisksAndTheRoot(t *testing.T) {
	system := &fakeSystem{commandOutput: "Filesystem     Type         1B-blocks        Used    Available   Inodes   IUsed Mounted on\n" +
		"/dev/sda1      ext4      41000000000 12000000000  27000000000  2621440  180000 /\n" +
		"tmpfs          tmpfs       800000000     1000000    799000000   195312     900 /run\n" +
		"/dev/sdb1      xfs      100000000000  1000000000 99000000000 48828096    1200 /srv/data\n" +
		"overlay        overlay   41000000000 12000000000  27000000000  2621440  180000 /\n"}
	job := newJob(t, system)

	var systems rootapi.FileSystems
	if err := json.Unmarshal(ask(t, job, rootapi.ReadFileSystems, rootapi.NoFields{}), &systems); err != nil {
		t.Fatal(err)
	}

	mountPoints := []string{}
	for _, row := range systems.Rows {
		mountPoints = append(mountPoints, row.Source+" "+row.MountPoint)
	}
	if want := []string{"/dev/sda1 /", "/dev/sdb1 /srv/data", "overlay /"}; !slices.Equal(mountPoints, want) {
		t.Errorf("answered %q, want %q", mountPoints, want)
	}
	if systems.Rows[0].SizeBytes != 41000000000 || systems.Rows[0].UsedBytes != 12000000000 || systems.Rows[0].AvailableBytes != 27000000000 ||
		systems.Rows[0].Inodes != 2621440 || systems.Rows[0].InodesUsed != 180000 {
		t.Errorf("read %+v", systems.Rows[0])
	}
	want := []string{"/usr/bin/df", "--local", "--block-size=1", "--output=source,fstype,size,used,avail,itotal,iused,target"}
	if commands := system.commandsRun(); !slices.Equal(commands[0], want) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

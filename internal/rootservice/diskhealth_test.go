package rootservice

import (
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

func smartUnitCommand(name string) []string {
	return []string{systemctlProgram, "start", "server-panel-smart@" + name + ".service"}
}

// diskJob is a machine with smartmontools and the block devices of the names.
func diskHealthJob(t *testing.T, names ...string) (*job, *fakeSystem) {
	t.Helper()
	system := twoAccounts()
	job := newJob(t, system)
	writeFile(t, job.path(smartctlProgram), "")
	for _, name := range names {
		if err := os.MkdirAll(job.path(blockDevicesFolder+"/"+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return job, system
}

func readDiskHealthAnswer(t *testing.T, job *job) rootapi.Answer {
	t.Helper()
	server, _ := newTestServer(t, job.system)
	server.fileRoot = job.fileRoot
	return server.operateBeside(requestFor(t, rootapi.ReadDiskHealth, rootapi.NoFields{}), besideOperations[rootapi.ReadDiskHealth])
}

func readDiskHealthOf(t *testing.T, job *job) rootapi.DiskHealth {
	t.Helper()
	answer := readDiskHealthAnswer(t, job)
	wantAnswerOK(t, answer)
	var health rootapi.DiskHealth
	if err := json.Unmarshal(answer.Result, &health); err != nil {
		t.Fatal(err)
	}
	return health
}

func TestReadDiskHealthAnswersWhatEachDiskSays(t *testing.T) {
	job, system := diskHealthJob(t, "sda", "nvme0n1", "sdb", "loop0", "dm-0", "sr0", "sdaaa", "nvme100n1")
	writeFile(t, job.path(smartFolder+"/sda.json"), `{"model_name":"Disk\u0007`+strings.Repeat("M", 200)+`","user_capacity":{"bytes":1000204886016},
"smart_status":{"passed":true},"temperature":{"current":34},"power_on_time":{"hours":19000},
"ata_smart_attributes":{"table":[{"id":5,"raw":{"value":3}}]}}`)
	writeFile(t, job.path(smartFolder+"/nvme0n1.json"), `{"model_name":"X","smart_status":{"passed":false},"nvme_smart_health_information_log":{"media_errors":7}}`)
	writeFile(t, job.path(smartFolder+"/sdb.json"), `{"model_name":"No word","smartctl":{"exit_status":2}}`)

	health := readDiskHealthOf(t, job)

	if len(health.Disks) != 2 {
		t.Fatalf("answered %+v, want sda and nvme0n1", health)
	}
	nvme, sda := health.Disks[0], health.Disks[1]
	if nvme.Name != "nvme0n1" || nvme.IsGood || *nvme.BadSectors != 7 || nvme.SizeBytes != nil {
		t.Errorf("answered %+v for nvme0n1", nvme)
	}
	if sda.Name != "sda" || !sda.IsGood || sda.Model != "Disk?"+strings.Repeat("M", rootapi.MaxDiskModelBytes-5) || *sda.SizeBytes != 1000204886016 ||
		*sda.TemperatureC != 34 || *sda.PoweredOnHour != 19000 || *sda.BadSectors != 3 {
		t.Errorf("answered %+v for sda", sda)
	}
	want := [][]string{smartUnitCommand("nvme0n1"), smartUnitCommand("sda"), smartUnitCommand("sdb")}
	if commands := system.commandsRun(); !slices.EqualFunc(commands, want, slices.Equal) {
		t.Errorf("ran %q, want %q", commands, want)
	}
}

func TestReadDiskHealthReadsAt16Disks(t *testing.T) {
	var names []string
	for letter := 'a'; letter < 'a'+17; letter++ {
		names = append(names, "sd"+string(letter))
	}
	job, system := diskHealthJob(t, names...)
	for _, name := range names {
		writeFile(t, job.path(smartFolder+"/"+name+".json"), `{"smart_status":{"passed":true}}`)
	}

	health := readDiskHealthOf(t, job)

	if len(health.Disks) != monitorrules.MaxDisks || len(system.commandsRun()) != monitorrules.MaxDisks || health.Disks[15].Name != "sdp" {
		t.Errorf("answered %d disks after %d units", len(health.Disks), len(system.commandsRun()))
	}
}

// Rule: a report is read only as a regular file reached without a link, and only when its unit
// ran; anything else leaves the disk out.
func TestReadDiskHealthLeavesOutADiskWithoutAReport(t *testing.T) {
	job, system := diskHealthJob(t, "sda", "sdb", "sdc")
	writeFile(t, job.path("/root/secret.json"), `{"smart_status":{"passed":true}}`)
	writeFile(t, job.path(smartFolder+"/sdb.json"), `{"smart_status":{"passed":true}}`)
	if err := os.Symlink(job.path("/root/secret.json"), job.path(smartFolder+"/sda.json")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, job.path(smartFolder+"/sdc.json"), `{"smart_status":{"passed":true},"x":"`+strings.Repeat("x", maxSmartReportSize)+`"}`)
	system.commandErrs = []error{nil, exitedWith(1)}

	if health := readDiskHealthOf(t, job); len(health.Disks) != 0 {
		t.Errorf("answered %+v, want no disk", health)
	}
}

func TestReadDiskHealthWithoutSmartmontoolsIsUnreachable(t *testing.T) {
	system := twoAccounts()
	job := newJob(t, system)
	if answer := readDiskHealthAnswer(t, job); answer.Error != rootapi.CodeUnreachable || len(system.commandsRun()) != 0 {
		t.Errorf("answered %+v and ran %q", answer, system.commandsRun())
	}
}

func TestDiskNameRule(t *testing.T) {
	for _, name := range []string{"sda", "sdzz", "nvme0n1", "nvme99n99"} {
		if !diskName.MatchString(name) {
			t.Errorf("%s was refused", name)
		}
	}
	for _, name := range []string{"sd", "sdA", "sdaaa", "nvme0", "nvme100n1", "nvme0n1p1", "sda1", "loop0", "../sda", "sda\n"} {
		if diskName.MatchString(name) {
			t.Errorf("%q was taken", fmt.Sprint(name))
		}
	}
}

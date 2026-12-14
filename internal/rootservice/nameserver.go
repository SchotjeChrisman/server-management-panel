package rootservice

import (
	"cmp"
	"errors"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// nameServer tests with named-checkconf -z, which reads the whole configuration and loads every
// zone the way the name server would. The unit's own reload runs rndc reload, which reports
// success also when the name server refused a changed zone and kept serving the old one, so the
// test is what carries the weight. systemctl and not rndc reloads it: the root service has no
// network, and rndc talks to the name server over 127.0.0.1.
var nameServer = reloadedService{
	keptFiles:      (*job).keptZoneFiles,
	test:           Command{Program: "/usr/bin/named-checkconf", Arguments: []string{"-z", "/etc/bind/named.conf"}},
	unit:           "named.service",
	errNotAccepted: errors.New("the name server did not accept its configuration; every file was put back"),
	afterDropping:  (*job).removeEmptyZoneFolders,

	isPutBackAfterFailedReload: true,
}

// reloadNameServer writes the list of zones anew from the zone folders as they are, then tests
// the configuration and reloads the name server.
func (job *job) reloadNameServer(rootapi.NoFields) error {
	zones, err := job.listZones()
	if err != nil {
		return err
	}
	if zone, isRepeated := siterules.Repeated(zoneNamesOfList(zones)); isRepeated {
		job.say("the zone %s has a file in more than one folder", zone)
		return errors.Join(nameServer.errNotAccepted, job.putBack(nameServer))
	}
	content, err := render(zoneListTemplate, zones)
	if err != nil {
		return err
	}
	if err := job.stage(zoneListFile, content); err != nil {
		return err
	}
	return job.testAndReload(nameServer)
}

// listZones returns a line per zone file, in the order of the zone names. A name goes between
// quotes into the name server's configuration, so only folders and files whose names pass the
// domain rule are taken; anything else is named in the output.
func (job *job) listZones() ([]zoneListLine, error) {
	folders, err := os.ReadDir(job.path(zonesFolder))
	if err != nil {
		return nil, err
	}
	var zones []zoneListLine
	for _, folder := range folders {
		if !folder.IsDir() || siterules.CheckDomain(folder.Name()) != nil {
			job.say("left %s/%s out of the list of zones", zonesFolder, folder.Name())
			continue
		}
		entries, err := os.ReadDir(job.path(zonesFolderOf(folder.Name())))
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			zone, isZoneFile := zoneOfFile(entry)
			if isZoneFile && siterules.CheckDomain(zone) == nil {
				zones = append(zones, zoneListLine{Zone: zone, File: zoneFile(folder.Name(), zone)})
				continue
			}
			if !isStagingFile(entry.Name()) {
				job.say("left %s/%s out of the list of zones", zonesFolderOf(folder.Name()), entry.Name())
			}
		}
	}
	slices.SortStableFunc(zones, func(one, other zoneListLine) int { return cmp.Compare(one.Zone, other.Zone) })
	return zones, nil
}

func zoneNamesOfList(zones []zoneListLine) []string {
	names := make([]string, 0, len(zones))
	for _, zone := range zones {
		names = append(names, zone.Zone)
	}
	return names
}

// isStagingFile says whether a file of a zone folder is one that staging keeps or writes beside a
// zone file.
func isStagingFile(fileName string) bool {
	for _, suffix := range []string{keptPreviousSuffix, keptAbsentSuffix, newFileSuffix} {
		if strings.HasSuffix(fileName, zoneFileSuffix+suffix) {
			return true
		}
	}
	return false
}

// keptZoneFiles lists what is kept of the list of zones and of the zone files of every folder.
func (job *job) keptZoneFiles() ([]string, error) {
	kept, err := job.keptFiles(nameServerFolder, func(fileName string) bool { return fileName == zoneListFileName })
	if err != nil {
		return nil, err
	}
	folders, err := os.ReadDir(job.path(zonesFolder))
	if err != nil {
		return nil, err
	}
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		keptInFolder, err := job.keptFiles(zonesFolderOf(folder.Name()), isZoneFileName)
		if err != nil {
			return nil, err
		}
		kept = append(kept, keptInFolder...)
	}
	return kept, nil
}

func isZoneFileName(fileName string) bool {
	return strings.HasSuffix(fileName, zoneFileSuffix)
}

// removeEmptyZoneFolders removes the folders of domains whose last zone file went.
func (job *job) removeEmptyZoneFolders() error {
	folders, err := os.ReadDir(job.path(zonesFolder))
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if !folder.IsDir() {
			continue
		}
		name := zonesFolderOf(folder.Name())
		entries, err := os.ReadDir(job.path(name))
		if err != nil {
			return err
		}
		if len(entries) > 0 {
			continue
		}
		if err := os.Remove(job.path(name)); err != nil {
			return err
		}
		job.say("removed %s", name)
	}
	return nil
}

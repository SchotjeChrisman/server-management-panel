package rootservice

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"slices"
	"strings"

	"serverpanel/internal/dnsrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

// writeZones stages the zone file of a domain and of each of its pointers, and the removal of
// every other zone file in the domain's folder: the zones of pointers that are gone. Nothing is
// loaded before reload_name_server.
func (job *job) writeZones(fields rootapi.ZonesFields) error {
	if err := checkZones(fields); err != nil {
		return err
	}
	if _, err := job.panelAccount(fields.Username); err != nil {
		return err
	}
	zones := zoneNamesOf(fields)
	// A pointer too: the domain of another account may have no zone file at the moment, which
	// the check of the folders below would not see.
	for _, zone := range zones {
		if err := job.checkDomainIsNotAnothers(fields.Username, zone); err != nil {
			return err
		}
	}
	if err := job.checkZoneNamesAreFree(fields.Username, fields.Domain, zones); err != nil {
		return err
	}
	contents := make([][]byte, len(zones))
	for position, zone := range zones {
		content, err := zoneFileContent(fields, zone)
		if err != nil {
			return err
		}
		contents[position] = content
	}
	if err := job.writeRecord(fields.Username, fields.Domain); err != nil {
		return err
	}
	if err := job.makeZonesFolder(fields.Domain); err != nil {
		return err
	}
	for position, zone := range zones {
		if err := job.stage(zoneFile(fields.Domain, zone), contents[position]); err != nil {
			return err
		}
	}
	return job.removeZonesOtherThan(fields.Domain, zones)
}

// removeZones stages the removal of every zone file of a domain. Its record may be gone already:
// remove_site runs first when a domain is deleted.
func (job *job) removeZones(fields rootapi.DomainFields) error {
	if err := rootapi.ValidUsername(fields.Username); err != nil {
		return err
	}
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if err := job.checkDomainIsNotAnothers(fields.Username, fields.Domain); err != nil {
		return err
	}
	return job.removeZonesOtherThan(fields.Domain, nil)
}

// checkZones checks every field of a write_zones request but the username, which is checked
// against the system.
func checkZones(fields rootapi.ZonesFields) error {
	if err := siterules.CheckDomain(fields.Domain); err != nil {
		return err
	}
	if len(fields.Pointers) > siterules.MaxPointers {
		return errTooManyPointers
	}
	for _, pointer := range fields.Pointers {
		if err := siterules.CheckDomain(pointer); err != nil {
			return err
		}
	}
	if err := checkOnce("zone", zoneNamesOf(fields)); err != nil {
		return err
	}
	if err := dnsrules.CheckSerial(fields.Serial); err != nil {
		return err
	}
	records := keptRecords(fields.Records)
	for _, record := range records {
		if err := dnsrules.CheckRecord(record, fields.Domain); err != nil {
			return err
		}
	}
	return dnsrules.CheckZones(fields.Domain, fields.Pointers, records)
}

// zoneNamesOf returns the domain and its pointers: the name of each zone the request writes.
func zoneNamesOf(fields rootapi.ZonesFields) []string {
	return append([]string{fields.Domain}, fields.Pointers...)
}

// checkZoneNamesAreFree reads the zone folders as they are. No other domain's folder may hold a
// zone of one of these names, and no folder of a domain that is not this account's a zone above
// or under one of them: the name server answers from the longer name's zone, which cuts its names
// out of the shorter one's. The web part checks the same across its database; this holds
// whatever the web part sends.
func (job *job) checkZoneNamesAreFree(username, domain string, zones []string) error {
	folders, err := os.ReadDir(job.path(zonesFolder))
	if err != nil {
		return err
	}
	for _, folder := range folders {
		if folder.Name() == domain || !folder.IsDir() {
			continue
		}
		if err := job.checkZonesOfOtherFolder(username, folder.Name(), zones); err != nil {
			return err
		}
	}
	return nil
}

func (job *job) checkZonesOfOtherFolder(username, otherDomain string, zones []string) error {
	otherZones, err := job.zonesIn(otherDomain)
	if err != nil {
		return err
	}
	isSameAccount, err := exists(job.path(recordFile(username, otherDomain)))
	if err != nil {
		return err
	}
	for _, zone := range zones {
		for _, otherZone := range otherZones {
			if zone == otherZone {
				return fmt.Errorf("The name server has the zone %s for another domain already.", zone)
			}
			if !isSameAccount && (isUnder(zone, otherZone) || isUnder(otherZone, zone)) {
				return fmt.Errorf("%s lies under or above the zone %s, which is not this account's.", zone, otherZone)
			}
		}
	}
	return nil
}

func isUnder(name, zone string) bool {
	return strings.HasSuffix(name, "."+zone)
}

// zonesIn returns the names of the zones whose files are in a domain's folder. A folder that is
// not there holds none.
func (job *job) zonesIn(domain string) ([]string, error) {
	entries, err := os.ReadDir(job.path(zonesFolderOf(domain)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var zones []string
	for _, entry := range entries {
		if zone, isZoneFile := zoneOfFile(entry); isZoneFile {
			zones = append(zones, zone)
		}
	}
	return zones, nil
}

// zoneOfFile returns the zone an entry of a domain's folder is the file of.
func zoneOfFile(entry fs.DirEntry) (zone string, isZoneFile bool) {
	zone, hasSuffix := strings.CutSuffix(entry.Name(), zoneFileSuffix)
	return zone, hasSuffix && entry.Type().IsRegular()
}

// removeZonesOtherThan stages the removal of the zone files of a domain's folder that are not
// of these zones.
func (job *job) removeZonesOtherThan(domain string, zones []string) error {
	present, err := job.zonesIn(domain)
	if err != nil {
		return err
	}
	for _, zone := range present {
		if slices.Contains(zones, zone) {
			continue
		}
		if err := job.stageRemoval(zoneFile(domain, zone)); err != nil {
			return err
		}
	}
	return nil
}

func (job *job) makeZonesFolder(domain string) error {
	path := job.path(zonesFolderOf(domain))
	if err := os.Mkdir(path, configurationDirMode); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	// Mkdir takes the umask off the mode.
	return os.Chmod(path, configurationDirMode)
}

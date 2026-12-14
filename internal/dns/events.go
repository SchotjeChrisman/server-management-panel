package dns

import (
	"context"
	"slices"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/sites"
)

// This file holds what each event of a domain does to its zone: the methods of sites.Zones.

// DomainAdded gives a new domain, whose row is written, its zone with the default records, and
// with two nameServerAddresses a pair of name servers on them, which its zone names. The zone is
// sent and loaded in the steps; should it break a rule, the root service refuses it there and
// the domain stays not finished. Its rows and its pair go with the domain's row.
func (service *Service) DomainAdded(ctx context.Context, domain sites.Domain, nameServerAddresses []string) (sites.ZoneChange, error) {
	if _, err := service.giveDefaultZone(ctx, domain, nameServerAddresses); err != nil {
		return sites.ZoneChange{}, err
	}
	return sites.ZoneChange{Steps: []sites.ZoneStep{service.createZone(domain), service.reloadNameServer()}}, nil
}

// DomainsRemoved takes the zones of domains that are about to be removed off the name server,
// with one reload for all. Their rows go with the domains' rows.
func (service *Service) DomainsRemoved(domains []sites.Domain) sites.ZoneChange {
	var change sites.ZoneChange
	for _, domain := range domains {
		change.Steps = append(change.Steps, service.removeZones(domain))
	}
	change.Steps = append(change.Steps, service.reloadNameServer())
	return change
}

// PointerAdded refuses a pointer whose zone, the domain's records under the pointer's name,
// would break a rule of a zone.
func (service *Service) PointerAdded(ctx context.Context, domain sites.Domain, pointer string) (sites.ZoneChange, error) {
	rows, err := service.zoneOf(ctx, domain)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	pointers, err := service.pointersOf(ctx, domain.Name)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	if err := checkZones(zonesFields(domain, append(pointers, pointer), rows)); err != nil {
		return sites.ZoneChange{}, &accounts.FieldError{Field: sites.FieldPointer, Message: err.Error()}
	}
	return service.sent(domain), nil
}

// PointersRemoved sends the zones of the domain again, which takes those of the pointers away.
func (service *Service) PointersRemoved(domain sites.Domain) sites.ZoneChange {
	return service.sent(domain)
}

// SubdomainAdded gives the zone the A record of a new subdomain, marked as the subdomain's,
// unless the zone has a record of any type under that name already.
func (service *Service) SubdomainAdded(ctx context.Context, domain sites.Domain, label string) (sites.ZoneChange, error) {
	rows, err := service.zoneOf(ctx, domain)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	if slices.ContainsFunc(rows.records, func(record storedRecord) bool { return record.Name == label }) {
		change := service.sent(domain)
		change.Notice = "The zone already has a record for " + label + ". It was left as it is."
		return change, nil
	}
	_, address, err := service.ownerWithAddress(ctx, domain)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	// The label passed the rule of a subdomain, which keeps it a plain label short enough for
	// the domain.
	added := storedRecord{Record: dnsrules.Record{Name: label, Type: dnsrules.A, Value: address}, isSubdomains: true}
	changed := rows.changedRecords(append(slices.Clone(rows.records), added), service.now())
	if err := service.checkChanged(ctx, domain, changed); err != nil {
		return sites.ZoneChange{}, &accounts.FieldError{Field: sites.FieldSubdomain, Message: err.Error()}
	}
	return service.changed(ctx, domain, rows, changed)
}

// SubdomainsRemoved takes away the record each subdomain added, and no other. A record whose
// going would break a rule of a zone, because an NS record names it by now, stays and loses its
// mark.
func (service *Service) SubdomainsRemoved(ctx context.Context, domain sites.Domain, labels []string) (sites.ZoneChange, error) {
	rows, err := service.zoneOf(ctx, domain)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	pointers, err := service.pointersOf(ctx, domain.Name)
	if err != nil {
		return sites.ZoneChange{}, err
	}
	records := slices.Clone(rows.records)
	var notices []string
	for _, label := range labels {
		position := slices.IndexFunc(records, func(record storedRecord) bool { return record.isSubdomains && record.Name == label })
		if position < 0 {
			continue
		}
		without := slices.Delete(slices.Clone(records), position, position+1)
		if dnsrules.CheckZones(domain.Name, pointers, zoneRows{records: without}.recordsOf()) == nil {
			records = without
			continue
		}
		records[position].isSubdomains = false
		notices = append(notices, "The record "+label+" was kept: "+label+"."+domain.Name+" is a name server of this zone.")
	}
	changed := zoneRows{serial: rows.serial, records: records}
	if len(records) != len(rows.records) {
		changed = rows.changedRecords(records, service.now())
	}
	change, err := service.changed(ctx, domain, rows, changed)
	change.Notice = strings.Join(notices, " ")
	return change, err
}

// sent is the change that only sends the zones of the domain again.
func (service *Service) sent(domain sites.Domain) sites.ZoneChange {
	return sites.ZoneChange{Steps: []sites.ZoneStep{service.sendZones(domain), service.reloadNameServer()}}
}

// changed writes the rows of a zone as changed, and returns the change that sends them and can
// put the rows back as they were.
func (service *Service) changed(ctx context.Context, domain sites.Domain, before, changed zoneRows) (sites.ZoneChange, error) {
	if err := service.writeZone(ctx, domain.Name, changed); err != nil {
		return sites.ZoneChange{}, err
	}
	change := service.sent(domain)
	change.PutBack = func(ctx context.Context) error { return service.writeZone(ctx, domain.Name, before) }
	return change, nil
}

// checkChanged checks the zones of the domain as they would be sent with changed rows.
func (service *Service) checkChanged(ctx context.Context, domain sites.Domain, changed zoneRows) error {
	pointers, err := service.pointersOf(ctx, domain.Name)
	if err != nil {
		return err
	}
	return checkZones(zonesFields(domain, pointers, changed))
}

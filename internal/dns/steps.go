package dns

import (
	"context"

	"serverpanel/internal/dnsrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// nameServerRefused is what the page says when the name server's test refused the zones. The
// test's output names files of other accounts, so it goes to Activity and the server's log only.
const nameServerRefused = "The name server did not accept the change."

// zonesFields describes the zones of a domain as the root service writes them: every record of
// the domain, under the domain and under each of its pointers.
func zonesFields(domain sites.Domain, pointers []string, rows zoneRows) rootapi.ZonesFields {
	fields := rootapi.ZonesFields{Username: domain.Username, Domain: domain.Name, Pointers: pointers, Serial: rows.serial, Records: []rootapi.ZoneRecord{}}
	for _, record := range rows.records {
		fields.Records = append(fields.Records, rootapi.ZoneRecord{
			Name: record.Name, Type: string(record.Type), Value: record.Value, Priority: record.Priority,
		})
	}
	return fields
}

// pointersOf returns the names of a domain's pointers, as they stand in the rows of sites.
func (service *Service) pointersOf(ctx context.Context, domain string) ([]string, error) {
	pointers, err := service.sites.Pointers(ctx, domain)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, pointer := range pointers {
		names = append(names, pointer.Name)
	}
	return names, nil
}

// checkZones is the rule of the zones of a domain as a whole before they are sent: the rules of
// dnsrules for the domain and each pointer, and the root service's cap on a request, which a zone
// that is full in bytes rather than in records meets.
func checkZones(fields rootapi.ZonesFields) error {
	records := make([]dnsrules.Record, len(fields.Records))
	for position, record := range fields.Records {
		records[position] = dnsrules.Record{Name: record.Name, Type: dnsrules.Type(record.Type), Value: record.Value, Priority: record.Priority}
	}
	if err := dnsrules.CheckZones(fields.Domain, fields.Pointers, records); err != nil {
		return err
	}
	requestBytes, err := rootapi.RequestBytes(rootapi.WriteZones, fields)
	if err != nil {
		return err
	}
	if requestBytes > rootapi.MaxRequestBytes {
		return dnsrules.ErrZoneFull
	}
	return nil
}

// writeZones has the root service write the zones of a domain. It reads the rows when it runs,
// so the same step run again sends the zones as the rows stand by then.
func (service *Service) writeZones(phrase string, domain sites.Domain) sites.ZoneStep {
	return sites.ZoneStep{Step: steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		rows, err := service.zoneOf(ctx, domain)
		if err != nil {
			return nil, err
		}
		pointers, err := service.pointersOf(ctx, domain.Name)
		if err != nil {
			return nil, err
		}
		return service.rootService.WriteZones(ctx, zonesFields(domain, pointers, rows))
	}}}
}

// createZone is the step of a new domain.
func (service *Service) createZone(domain sites.Domain) sites.ZoneStep {
	return service.writeZones("Create DNS zone "+domain.Name, domain)
}

// sendZones is the step of any other change of a domain's zones.
func (service *Service) sendZones(domain sites.Domain) sites.ZoneStep {
	return service.writeZones("Write DNS zones of "+domain.Name, domain)
}

func (service *Service) removeZones(domain sites.Domain) sites.ZoneStep {
	return sites.ZoneStep{Step: steps.Step{Phrase: "Remove DNS zones of " + domain.Name, Run: func(ctx context.Context) ([]string, error) {
		return service.rootService.RemoveZones(ctx, rootapi.DomainFields{Username: domain.Username, Domain: domain.Name})
	}}}
}

func (service *Service) reloadNameServer() sites.ZoneStep {
	return sites.ZoneStep{Step: steps.Step{Phrase: "Reload name server", Run: service.rootService.ReloadNameServer}, RefusalMeans: nameServerRefused}
}

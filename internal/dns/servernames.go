package dns

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"serverpanel/internal/dnsrules"
)

// This file holds whether a zone of this server answers for one of the server's own names
// without an address. Nothing writes a record for these names into a zone that exists, so
// Administrator settings warns instead.

// ZoneWithoutAddress returns the zone of this server a name lies in when that zone has no A or
// AAAA record of exactly that name, and with mayBeAlias no CNAME either; empty when the name
// lies in no zone here or has its address. Of zones above one another the longest name counts,
// as the name server answers from it. A pointer's zone holds its domain's records.
func (service *Service) ZoneWithoutAddress(ctx context.Context, name string, mayBeAlias bool) (string, error) {
	zone, domain, err := service.zoneHolding(ctx, name)
	if err != nil || zone == "" {
		return "", err
	}
	recordName := ""
	if name != zone {
		recordName = strings.TrimSuffix(name, "."+zone)
	}
	types := []dnsrules.Type{dnsrules.A, dnsrules.AAAA}
	if mayBeAlias {
		types = append(types, dnsrules.CNAME)
	}
	records, err := service.readRecords(ctx, domain)
	if err != nil {
		return "", err
	}
	for _, record := range records {
		if record.Name == recordName && slices.Contains(types, record.Type) {
			return "", nil
		}
	}
	return zone, nil
}

// zoneHolding returns the longest zone name the name is or lies under, with the domain whose
// records that zone holds; empty when there is none.
func (service *Service) zoneHolding(ctx context.Context, name string) (zone, domain string, err error) {
	const query = `SELECT domain, domain FROM dns_zones
		UNION ALL SELECT pointers.name, pointers.domain FROM pointers JOIN dns_zones ON dns_zones.domain = pointers.domain`
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return "", "", fmt.Errorf("read the zones: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var candidate, ofDomain string
		if err := rows.Scan(&candidate, &ofDomain); err != nil {
			return "", "", fmt.Errorf("read a zone: %w", err)
		}
		isHolding := name == candidate || strings.HasSuffix(name, "."+candidate)
		if isHolding && len(candidate) > len(zone) {
			zone, domain = candidate, ofDomain
		}
	}
	if err := rows.Err(); err != nil {
		return "", "", fmt.Errorf("read the zones: %w", err)
	}
	return zone, domain, nil
}

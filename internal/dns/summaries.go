package dns

import (
	"context"
	"fmt"

	"serverpanel/internal/dnsrules"
)

// ZoneSummary is the zone of a finished domain as DNS administration lists it.
type ZoneSummary struct {
	Domain  string
	Owner   string
	Records int
	// NameServers are the targets of the NS records, without their period, in the order the
	// records were added.
	NameServers []string
}

// Summaries lists the zone of every finished domain of the server, by domain.
func (service *Service) Summaries(ctx context.Context) ([]ZoneSummary, error) {
	domains, err := service.sites.All(ctx)
	if err != nil {
		return nil, err
	}
	counts, err := service.recordCounts(ctx)
	if err != nil {
		return nil, err
	}
	nameServers, err := service.nameServerTargets(ctx)
	if err != nil {
		return nil, err
	}
	var summaries []ZoneSummary
	for _, domain := range domains {
		if domain.NotFinished {
			continue
		}
		summaries = append(summaries, ZoneSummary{
			Domain: domain.Name, Owner: domain.Username, Records: counts[domain.Name], NameServers: nameServers[domain.Name],
		})
	}
	return summaries, nil
}

// recordCounts returns how many records the zone of each domain holds.
func (service *Service) recordCounts(ctx context.Context) (map[string]int, error) {
	rows, err := service.database.QueryContext(ctx, "SELECT domain, COUNT(*) FROM dns_records GROUP BY domain")
	if err != nil {
		return nil, fmt.Errorf("count the records of the zones: %w", err)
	}
	defer rows.Close()

	counts := map[string]int{}
	for rows.Next() {
		var domain string
		var count int
		if err := rows.Scan(&domain, &count); err != nil {
			return nil, fmt.Errorf("count the records of a zone: %w", err)
		}
		counts[domain] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("count the records of the zones: %w", err)
	}
	return counts, nil
}

// nameServerTargets returns the targets of the NS records of each domain's zone, in their order.
func (service *Service) nameServerTargets(ctx context.Context) (map[string][]string, error) {
	const query = "SELECT domain, value FROM dns_records WHERE type = ? ORDER BY number"
	rows, err := service.database.QueryContext(ctx, query, string(dnsrules.NS))
	if err != nil {
		return nil, fmt.Errorf("read the name servers of the zones: %w", err)
	}
	defer rows.Close()

	targets := map[string][]string{}
	for rows.Next() {
		var domain, target string
		if err := rows.Scan(&domain, &target); err != nil {
			return nil, fmt.Errorf("read a name server of a zone: %w", err)
		}
		targets[domain] = append(targets[domain], target)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the name servers of the zones: %w", err)
	}
	return targets, nil
}

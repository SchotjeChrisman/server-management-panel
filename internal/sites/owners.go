package sites

import (
	"context"
	"fmt"
)

// NameOwner is the account a domain or a pointer belongs to, and the domain of the site that
// answers for it: the domain itself, or the one a pointer points at.
type NameOwner struct {
	Username string
	Domain   string
}

// NameOwners returns the owner of every domain and every pointer, by its name, unfinished ones
// included. The nightly count of usage gives each name in the logs to its account through it.
func (service *Service) NameOwners(ctx context.Context) (map[string]NameOwner, error) {
	const query = `SELECT name, username, name FROM domains
		UNION ALL SELECT pointers.name, domains.username, domains.name FROM pointers JOIN domains ON domains.name = pointers.domain`
	rows, err := service.database.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("read the owners of the domains: %w", err)
	}
	defer rows.Close()
	owners := map[string]NameOwner{}
	for rows.Next() {
		var name string
		var owner NameOwner
		if err := rows.Scan(&name, &owner.Username, &owner.Domain); err != nil {
			return nil, fmt.Errorf("read the owner of a domain: %w", err)
		}
		owners[name] = owner
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the owners of the domains: %w", err)
	}
	return owners, nil
}

package ips

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
)

// queryer is a database or a transaction on it, for what reads inside and outside of one.
type queryer interface {
	QueryContext(ctx context.Context, query string, values ...any) (*sql.Rows, error)
}

// listed returns every address of the list, lowest first, each with the accounts that use it.
func listed(ctx context.Context, database queryer) ([]Address, error) {
	usedBy, err := accountsByAddress(ctx, database)
	if err != nil {
		return nil, err
	}
	rows, err := database.QueryContext(ctx, "SELECT address, netmask, status, COALESCE(reseller, '') FROM ips")
	if err != nil {
		return nil, fmt.Errorf("read the IP addresses: %w", err)
	}
	defer rows.Close()

	var listed []Address
	for rows.Next() {
		var address Address
		if err := rows.Scan(&address.Address, &address.Netmask, &address.Status, &address.Reseller); err != nil {
			return nil, fmt.Errorf("read an IP address: %w", err)
		}
		address.Accounts = usedBy[address.Address]
		listed = append(listed, address)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the IP addresses: %w", err)
	}
	slices.SortFunc(listed, Address.Compare)
	return listed, nil
}

// accountsByAddress returns for each address the accounts whose address it is, by name.
func accountsByAddress(ctx context.Context, database queryer) (map[string][]string, error) {
	rows, err := database.QueryContext(ctx, "SELECT address, username FROM account_ips ORDER BY username")
	if err != nil {
		return nil, fmt.Errorf("read the addresses of the accounts: %w", err)
	}
	defer rows.Close()

	usedBy := map[string][]string{}
	for rows.Next() {
		var address, username string
		if err := rows.Scan(&address, &username); err != nil {
			return nil, fmt.Errorf("read the address of an account: %w", err)
		}
		usedBy[address] = append(usedBy[address], username)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the addresses of the accounts: %w", err)
	}
	return usedBy, nil
}

// change runs statements that belong together in one transaction: all of them or none.
func (service *Service) change(ctx context.Context, statements func(transaction *sql.Tx) error) error {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("change the IP addresses: %w", err)
	}
	defer transaction.Rollback()
	if err := statements(transaction); err != nil {
		return err
	}
	if err := transaction.Commit(); err != nil {
		return fmt.Errorf("change the IP addresses: %w", err)
	}
	return nil
}

// insert writes the row of an address as it stands in address; the accounts that use it are not
// part of the row.
func insert(ctx context.Context, transaction *sql.Tx, address Address) error {
	const statement = "INSERT INTO ips (address, netmask, status, reseller) VALUES (?, ?, ?, NULLIF(?, ''))"
	if _, err := transaction.ExecContext(ctx, statement, address.Address, address.Netmask, string(address.Status), address.Reseller); err != nil {
		return fmt.Errorf("write the IP address %s: %w", address.Address, err)
	}
	return nil
}

func remove(ctx context.Context, transaction *sql.Tx, address Address) error {
	if _, err := transaction.ExecContext(ctx, "DELETE FROM ips WHERE address = ?", address.Address); err != nil {
		return fmt.Errorf("remove the IP address %s: %w", address.Address, err)
	}
	return nil
}

// update writes the status and the reseller of an address as they stand in address.
func update(ctx context.Context, transaction *sql.Tx, address Address) error {
	const statement = "UPDATE ips SET status = ?, reseller = NULLIF(?, '') WHERE address = ?"
	if _, err := transaction.ExecContext(ctx, statement, string(address.Status), address.Reseller, address.Address); err != nil {
		return fmt.Errorf("change the IP address %s: %w", address.Address, err)
	}
	return nil
}

// each runs one statement for every one of these addresses, all in one transaction.
func (service *Service) each(ctx context.Context, addresses []Address, statement func(ctx context.Context, transaction *sql.Tx, address Address) error) error {
	return service.change(ctx, func(transaction *sql.Tx) error {
		for _, address := range addresses {
			if err := statement(ctx, transaction, address); err != nil {
				return err
			}
		}
		return nil
	})
}

// setAddressOf stores the one address of a reseller or a user.
func setAddressOf(ctx context.Context, transaction *sql.Tx, username, address string) error {
	if _, err := transaction.ExecContext(ctx, "INSERT INTO account_ips (username, address) VALUES (?, ?)", username, address); err != nil {
		return fmt.Errorf("write the address of %s: %w", username, err)
	}
	return nil
}

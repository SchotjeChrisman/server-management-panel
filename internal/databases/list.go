package databases

import (
	"context"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
)

// Listed is a database as MySQL databases lists it.
type Listed struct {
	Database
	// IsMissing says that MariaDB does not have this finished database: its own user may have
	// dropped it. Only an answered listing says so.
	IsMissing bool
	// Tables and Bytes are MariaDB's estimate of the database's tables, data and indexes; zero
	// when the listing has no sizes or the database is missing or not finished.
	Tables int64
	Bytes  int64
}

// Listing is the databases of an account with what MariaDB reports of them.
type Listing struct {
	Databases []Listed
	// HasSizes says that the database server answered within the view's wait, or that there was
	// nothing to ask it.
	HasSizes bool
	// Version is the version MariaDB reported with the sizes ("11.8.6"); empty when it was not
	// asked, did not answer or reported none.
	Version string
}

// OneDatabase is a database as its own page shows it: as listed, with what the listing knows of
// MariaDB and the database's users.
type OneDatabase struct {
	Listed
	HasSizes bool
	Version  string
	Users    []User
}

// List returns the databases of the account, by name, with the sizes of the finished ones.
func (service *Service) List(ctx context.Context, owner accounts.Account) (Listing, error) {
	own, err := service.databasesOf(ctx, owner.Username)
	if err != nil {
		return Listing{}, err
	}
	return service.withSizes(ctx, owner.Username, own), nil
}

// One returns the database of the account of that name with its users. Its sizes are read with
// those of all the account's databases, so that this page and the list share one read. A name
// that is not one of the account's databases is not allowed before anything is asked.
func (service *Service) One(ctx context.Context, owner accounts.Account, name string) (OneDatabase, error) {
	own, err := service.databasesOf(ctx, owner.Username)
	if err != nil {
		return OneDatabase{}, err
	}
	position := slices.IndexFunc(own, func(database Database) bool { return database.Name == name })
	if position < 0 {
		return OneDatabase{}, accounts.ErrNotAllowed
	}
	users, err := service.usersOf(ctx, name)
	if err != nil {
		return OneDatabase{}, err
	}
	listing := service.withSizes(ctx, owner.Username, own)
	return OneDatabase{Listed: listing.Databases[position], HasSizes: listing.HasSizes, Version: listing.Version, Users: users}, nil
}

// withSizes lists the databases of an account, own in their order, with what MariaDB reports of
// the finished ones.
func (service *Service) withSizes(ctx context.Context, username string, own []Database) Listing {
	var finished []string
	for _, database := range own {
		if !database.NotFinished {
			finished = append(finished, database.Name)
		}
	}
	listing := Listing{HasSizes: true}
	for _, database := range own {
		listing.Databases = append(listing.Databases, Listed{Database: database})
	}
	if len(finished) == 0 {
		return listing
	}
	sizes, isAnswered := service.sizes.of(ctx, username, finished)
	if !isAnswered {
		listing.HasSizes = false
		return listing
	}
	listing.Version = sizes.Version
	found := map[string]rootapi.DatabaseSize{}
	for _, size := range sizes.Databases {
		found[size.Name] = size
	}
	for position, listed := range listing.Databases {
		if listed.NotFinished {
			continue
		}
		size, isThere := found[listed.Name]
		listing.Databases[position].IsMissing = !isThere
		listing.Databases[position].Tables, listing.Databases[position].Bytes = size.Tables, size.Bytes
	}
	return listing
}

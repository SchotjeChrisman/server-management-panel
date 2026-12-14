package mail

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Spam filters (128): the blocks of a domain and its adult filter. Each job stores
// the rows and then writes the domain's mail; when that is not written the rows are put back.

var (
	errNoBlockKind = &accounts.FieldError{Field: FieldBlockKind, Message: "Choose what to block."}
	errBlocksFull  = &accounts.FieldError{Field: FieldBlockValue, Message: fmt.Sprintf("A domain has at most %d blocks.", mailrules.MaxBlocksPerDomain)}
)

// Block is one block of a domain as Spam filters lists it. The page ticks it by its Number.
type Block struct {
	Number int64
	mailrules.Block
}

// SpamFilters are what Spam filters shows of a domain.
type SpamFilters struct {
	// Blocks come in the order they were added.
	Blocks          []Block
	IsAdultFiltered bool
}

// SpamFilters returns the blocks and the adult filter of a domain.
func (service *Service) SpamFilters(ctx context.Context, domain sites.Domain) (SpamFilters, error) {
	rows, err := service.blocksOf(ctx, domain.Name)
	if err != nil {
		return SpamFilters{}, err
	}
	stored, err := service.settingsOf(ctx, domain.Name)
	if err != nil {
		return SpamFilters{}, err
	}
	filters := SpamFilters{IsAdultFiltered: stored.isAdultFiltered}
	for _, row := range rows {
		filters.Blocks = append(filters.Blocks, Block{Number: row.number, Block: mailrules.Block{Kind: mailrules.BlockKind(row.kind), Value: row.value}})
	}
	return filters, nil
}

// AddBlock adds a block of the typed kind and value to a finished domain: no block twice, one
// size block, and at most mailrules.MaxBlocksPerDomain.
func (service *Service) AddBlock(ctx context.Context, domain sites.Domain, kind, value string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	if !slices.Contains(mailrules.BlockKinds, mailrules.BlockKind(kind)) {
		return errNoBlockKind
	}
	added, err := mailrules.TypedBlock(mailrules.BlockKind(kind), value)
	if err != nil {
		return refusedAt(FieldBlockValue, err)
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		rows, err := service.blocksOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		if len(rows) >= mailrules.MaxBlocksPerDomain {
			return errBlocksFull
		}
		existing := make([]mailrules.Block, len(rows))
		for position, row := range rows {
			existing[position] = mailrules.Block{Kind: mailrules.BlockKind(row.kind), Value: row.value}
		}
		if err := mailrules.CheckNewBlock(existing, added); err != nil {
			return refusedAt(FieldBlockValue, err)
		}
		row := blockRow{kind: string(added.Kind), value: added.Value}
		return service.writeChange(ctx, watcher, domain.Name, current,
			[]statement{insertBlock(domain.Name, row)}, []statement{deleteBlockOf(domain.Name, row)})
	})
}

// DeleteBlocks deletes ticked blocks of a finished domain, each named by its number and each
// once. A number that is not one of the domain's blocks refuses the whole request before anything
// changes.
func (service *Service) DeleteBlocks(ctx context.Context, domain sites.Domain, ticked []string, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		rows, err := service.blocksOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		going, err := named(ticked, rows, func(row blockRow) string { return strconv.FormatInt(row.number, 10) })
		if err != nil {
			return err
		}
		var removal, putBack []statement
		for _, row := range going {
			removal = append(removal, deleteBlock(domain.Name, row.number))
			putBack = append(putBack, putBlockBack(domain.Name, row))
		}
		return service.writeChange(ctx, watcher, domain.Name, current, removal, putBack)
	})
}

// SetAdultFilter turns the adult filter of a finished domain on or off.
func (service *Service) SetAdultFilter(ctx context.Context, domain sites.Domain, isOn bool, watcher steps.Watcher) error {
	if err := service.checkHasHostname(); err != nil {
		return err
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.settingsOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		after := before
		after.isAdultFiltered = isOn
		return service.writeChange(ctx, watcher, domain.Name, current,
			[]statement{storeSettings(domain.Name, after)}, []statement{storeSettings(domain.Name, before)})
	})
}

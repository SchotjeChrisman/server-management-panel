package firewall

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/netip"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/carerules"
	"serverpanel/internal/steps"
)

// The fields of Block an address, as accounts.FieldError.Field carries them.
const (
	FieldAddress = "address"
	FieldSeconds = "seconds"
)

// Kind is why an address is blocked: by an admin's hand, or after failed sign-ins on one of the
// five services. A failed sign-in is stored under the kind of its service.
type Kind string

const (
	KindHand  Kind = "hand"
	KindPanel Kind = "panel"
	KindFTP   Kind = "ftp"
	KindSSH   Kind = "ssh"
	// KindMailboxes is IMAP and POP3; KindSMTP is signing in to send mail.
	KindMailboxes Kind = "mailboxes"
	KindSMTP      Kind = "smtp"
)

// ServiceKinds are the five services failed sign-ins are counted on, in the order Sign-in
// attempts lists them.
var ServiceKinds = []Kind{KindPanel, KindSSH, KindFTP, KindMailboxes, KindSMTP}

var (
	errFirewallOff  = &accounts.FieldError{Message: "Turn the firewall on first."}
	errRequesterOwn = &accounts.FieldError{Field: FieldAddress, Message: "You are connected from this address. Blocking it would shut you out of the panel."}
	errServerOwn    = &accounts.FieldError{Field: FieldAddress, Message: "The server carries this address itself."}
	errNoLength     = &accounts.FieldError{Field: FieldSeconds, Message: "Choose how long the address stays blocked."}
	// errAllByHand is a block found at the cap with no block made after failed sign-ins to take
	// the place of.
	errAllByHand = errors.New("every block was made by hand")
)

// Block is a blocked address: the address in the form carerules.ParseBlockedAddress returns, why,
// the admin who blocked it by hand, and when the block ends.
type Block struct {
	Address string
	Kind    Kind
	By      string
	Until   time.Time
}

// BlockPhrase and UnblockPhrase are what Activity calls a block and an unblock, after the
// addresses as the pages show them.
func BlockPhrase(shownAddress string) string {
	return "Block " + shownAddress
}

func UnblockPhrase(shownAddresses string) string {
	return "Unblock " + shownAddresses
}

// BlockByHand blocks an address for one of the lengths an admin chooses from, as one job about
// the address as the pages show it. requester is the address the request comes from. Refused: an
// address that breaks the rule, that is, or whose /64 holds, the requester's or one the server
// carries, one blocked already, a block while the firewall is off, and one more block when all
// of them were made by hand.
func (service *Service) BlockByHand(ctx context.Context, admin, typedAddress string, seconds int, requester netip.Addr, watcher steps.Watcher) error {
	address, err := carerules.ParseBlockedAddress(typedAddress)
	if err != nil {
		return &accounts.FieldError{Field: FieldAddress, Message: err.Error()}
	}
	if !carerules.IsHandBlockSeconds(seconds) {
		return errNoLength
	}
	if carerules.BlockHolds(address, requester) {
		return errRequesterOwn
	}
	if err := service.checkNotServers(ctx, address); err != nil {
		return err
	}
	block := Block{Address: address, Kind: KindHand, By: admin, Until: service.now().Add(time.Duration(seconds) * time.Second)}
	return service.changeAsAdmin(ctx, func(ctx context.Context) error {
		if !service.isOn() {
			return errFirewallOff
		}
		err := service.addBlock(ctx, func(string) steps.Watcher { return watcher }, block)
		if errors.Is(err, errAllByHand) {
			return &accounts.FieldError{Message: carerules.ErrTooManyBlocks.Error()}
		}
		return err
	})
}

func (service *Service) checkNotServers(ctx context.Context, address string) error {
	carried, err := service.serverAddresses(ctx)
	if err != nil {
		return fmt.Errorf("read the server's addresses: %w", err)
	}
	if slices.ContainsFunc(carried, func(own netip.Addr) bool { return carerules.BlockHolds(address, own) }) {
		return errServerOwn
	}
	return nil
}

// blockAutomatically blocks an address after failed sign-ins, as a job the panel starts itself.
// Nothing is blocked while the firewall is off or while the address is blocked already, and the
// server's log names a block that finds every place taken by blocks made by hand.
func (service *Service) blockAutomatically(ctx context.Context, watch Watch, kind Kind, key netip.Addr, until time.Time) error {
	address, err := carerules.ParseBlockedAddress(key.String())
	if err != nil {
		// Loopback and the like are never blocked: the brake of the sign-in form stays for them.
		return nil
	}
	// The server's own addresses neither: a block of one cuts off what the server sends itself
	// and anyone who reaches the panel through it.
	if err := service.checkNotServers(ctx, address); errors.Is(err, errServerOwn) {
		return nil
	} else if err != nil {
		return err
	}
	return service.changeAsPanel(ctx, func(ctx context.Context) error {
		if !service.isOn() {
			return nil
		}
		err := service.addBlock(ctx, watch, Block{Address: address, Kind: kind, Until: until})
		if errors.Is(err, errAllByHand) {
			log.Printf("%s was not blocked after failed sign-ins: all %d blocks were made by hand", carerules.ShownBlockedAddress(address), carerules.MaxBlockedAddresses)
			return nil
		}
		return err
	})
}

// addBlock adds a block, as one job with the watcher watch gives for its phrase. At the cap the
// block takes the place of the automatic block that runs out soonest, and the server's log names
// it. The caller holds the lock.
func (service *Service) addBlock(ctx context.Context, watch Watch, block Block) error {
	state, err := service.readState(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(state.blocks, func(held Block) bool { return held.Address == block.Address }) {
		if block.Kind != KindHand {
			return nil
		}
		return &accounts.FieldError{Field: FieldAddress, Message: carerules.ErrBlockTwice.Error()}
	}
	var replaced []Block
	if len(state.blocks) >= carerules.MaxBlockedAddresses {
		soonest, err := soonestAutomatic(state.blocks)
		if err != nil {
			return err
		}
		replaced = []Block{soonest}
		state.blocks = slices.DeleteFunc(state.blocks, func(held Block) bool { return held.Address == soonest.Address })
	}
	state.blocks = append(state.blocks, block)
	shown := carerules.ShownBlockedAddress(block.Address)
	return service.write(ctx, watch(BlockPhrase(shown)), shown, state, func(ctx context.Context) error {
		for _, gone := range replaced {
			log.Printf("the block of %s gave its place to the block of %s: %d addresses are blocked", carerules.ShownBlockedAddress(gone.Address), shown, carerules.MaxBlockedAddresses)
		}
		return service.storeBlock(ctx, block, replaced)
	})
}

// soonestAutomatic is the block made after failed sign-ins that runs out first.
func soonestAutomatic(blocks []Block) (Block, error) {
	var soonest Block
	for _, block := range blocks {
		if block.Kind != KindHand && (soonest.Address == "" || block.Until.Before(soonest.Until)) {
			soonest = block
		}
	}
	if soonest.Address == "" {
		return Block{}, errAllByHand
	}
	return soonest, nil
}

// Unblock removes the blocks the ticked rows name by their addresses, as one job about them. A
// panel block also has the sign-in brake forget the address. An address that is not blocked
// refuses the whole request with accounts.ErrNotAllowed.
func (service *Service) Unblock(ctx context.Context, ticked []string, watcher steps.Watcher) error {
	if len(ticked) == 0 || len(ticked) > carerules.MaxBlockedAddresses {
		return accounts.ErrNotAllowed
	}
	return service.changeAsAdmin(ctx, func(ctx context.Context) error {
		state, err := service.readState(ctx)
		if err != nil {
			return err
		}
		var removed []Block
		var shown []string
		for _, address := range ticked {
			index := slices.IndexFunc(state.blocks, func(block Block) bool { return block.Address == address })
			if index < 0 {
				return accounts.ErrNotAllowed
			}
			removed, shown = append(removed, state.blocks[index]), append(shown, carerules.ShownBlockedAddress(address))
			state.blocks = slices.Delete(state.blocks, index, index+1)
		}
		return service.write(ctx, watcher, strings.Join(shown, ", "), state, func(ctx context.Context) error {
			if err := service.removeBlocks(ctx, removed); err != nil {
				return err
			}
			service.forgetPanelBlocks(removed)
			return nil
		})
	})
}

func (service *Service) forgetPanelBlocks(removed []Block) {
	for _, block := range removed {
		if block.Kind == KindPanel {
			service.forgetPanelFailures(netip.MustParseAddr(block.Address))
		}
	}
}

// blocks reads the blocks that have not run out.
func (service *Service) blocks(ctx context.Context) ([]Block, error) {
	const query = "SELECT address, kind, blocked_by, until FROM blocked_addresses WHERE until > ? ORDER BY address"
	rows, err := service.database.QueryContext(ctx, query, service.now().Unix())
	if err != nil {
		return nil, fmt.Errorf("read the blocked addresses: %w", err)
	}
	defer rows.Close()
	var blocks []Block
	for rows.Next() {
		var block Block
		var until int64
		if err := rows.Scan(&block.Address, &block.Kind, &block.By, &until); err != nil {
			return nil, fmt.Errorf("read the blocked addresses: %w", err)
		}
		block.Until = time.Unix(until, 0)
		blocks = append(blocks, block)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the blocked addresses: %w", err)
	}
	return blocks, nil
}

// storeBlock stores a new block in place of the ones it replaced and of a row of its address
// that ran out.
func (service *Service) storeBlock(ctx context.Context, block Block, replaced []Block) error {
	return inTransaction(ctx, service.database, "store the block of "+block.Address, func(transaction *sql.Tx) error {
		if err := deleteBlocks(ctx, transaction, replaced); err != nil {
			return err
		}
		const statement = `INSERT INTO blocked_addresses (address, kind, blocked_by, until) VALUES (?, ?, ?, ?)
			ON CONFLICT (address) DO UPDATE SET kind = excluded.kind, blocked_by = excluded.blocked_by, until = excluded.until`
		_, err := transaction.ExecContext(ctx, statement, block.Address, string(block.Kind), block.By, block.Until.Unix())
		return err
	})
}

func (service *Service) removeBlocks(ctx context.Context, removed []Block) error {
	return inTransaction(ctx, service.database, "remove the blocks", func(transaction *sql.Tx) error {
		return deleteBlocks(ctx, transaction, removed)
	})
}

func deleteBlocks(ctx context.Context, transaction *sql.Tx, blocks []Block) error {
	for _, block := range blocks {
		if _, err := transaction.ExecContext(ctx, "DELETE FROM blocked_addresses WHERE address = ?", block.Address); err != nil {
			return err
		}
	}
	return nil
}

// removeEnded removes the rows of blocks that ran out; the kernel let them go by itself.
func (service *Service) removeEnded(ctx context.Context) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM blocked_addresses WHERE until <= ?", service.now().Unix()); err != nil {
		return fmt.Errorf("remove the blocks that ran out: %w", err)
	}
	return nil
}

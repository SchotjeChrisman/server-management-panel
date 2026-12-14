package sites

import (
	"context"
	"net/netip"
	"sync"
	"time"

	"serverpanel/internal/accounts"
)

// This file holds "Points at this server" of Domain pointers: what DNS says about where a
// pointer's name leads, beside the address of the account. DNS is asked when the page is
// shown, and what it said is kept for a minute, so that reloading the page sends nothing new.

// LookUp asks DNS for the IPv4 addresses of a name. No address and no answer are both an
// error, and it gives up when its context ends.
type LookUp func(ctx context.Context, name string) ([]netip.Addr, error)

const (
	// lookUpWait is how long one view of the page waits for DNS, for all its pointers together.
	lookUpWait = 2 * time.Second
	// answerKept is how long what DNS said about a name is used again, "no answer" included.
	answerKept = time.Minute
)

// PointsAt is where a pointer's name leads.
type PointsAt struct {
	// IsHere says one of the name's addresses is the account's.
	IsHere bool
	// Elsewhere is the first address of a name that does not lead here; empty for a name
	// that leads here, has no address, or about which no answer came in time.
	Elsewhere string
}

// dnsAnswer is what DNS said about a name at one moment; no addresses when it said nothing.
type dnsAnswer struct {
	addresses []netip.Addr
	asked     time.Time
}

// nameLookup asks DNS and keeps its answers.
type nameLookup struct {
	lookUp LookUp
	now    func() time.Time

	lock    sync.Mutex
	answers map[string]dnsAnswer
}

// WherePointersLead says for each of these pointers of an account whether DNS leads its name
// to the account's address.
func (service *Service) WherePointersLead(ctx context.Context, owner accounts.Account, pointers []Pointer) (map[string]PointsAt, error) {
	address, _, err := service.addresses.AddressOf(ctx, owner)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(pointers))
	for position, pointer := range pointers {
		names[position] = pointer.Name
	}
	lead := map[string]PointsAt{}
	for name, addresses := range service.names.addressesOf(ctx, names) {
		lead[name] = pointsAt(addresses, address)
	}
	return lead, nil
}

// pointsAt compares the addresses of a name with the address of the account.
func pointsAt(addresses []netip.Addr, ofAccount string) PointsAt {
	for _, address := range addresses {
		if address.Unmap().String() == ofAccount {
			return PointsAt{IsHere: true}
		}
	}
	if len(addresses) == 0 {
		return PointsAt{}
	}
	return PointsAt{Elsewhere: addresses[0].Unmap().String()}
}

// addressesOf returns the IPv4 addresses of each name: what DNS said within the last minute,
// or what it says now, all names asked at once and within lookUpWait.
func (lookup *nameLookup) addressesOf(ctx context.Context, names []string) map[string][]netip.Addr {
	now := lookup.now()
	fresh := lookup.ask(ctx, lookup.notKept(names, now))

	lookup.lock.Lock()
	defer lookup.lock.Unlock()
	for name, addresses := range fresh {
		lookup.answers[name] = dnsAnswer{addresses: addresses, asked: now}
	}
	addresses := map[string][]netip.Addr{}
	for _, name := range names {
		addresses[name] = lookup.answers[name].addresses
	}
	return addresses
}

// notKept drops the answers that are older than a minute, so that a name that is asked no more
// does not stay, and returns the names among these that have no answer then.
func (lookup *nameLookup) notKept(names []string, now time.Time) []string {
	lookup.lock.Lock()
	defer lookup.lock.Unlock()
	for name, answer := range lookup.answers {
		if now.Sub(answer.asked) >= answerKept {
			delete(lookup.answers, name)
		}
	}
	var notKept []string
	for _, name := range names {
		if _, isKept := lookup.answers[name]; !isKept {
			notKept = append(notKept, name)
		}
	}
	return notKept
}

// ask asks DNS about each of these names, all at once, and returns what it said: no addresses
// for a name that has none or about which no answer came within lookUpWait.
func (lookup *nameLookup) ask(ctx context.Context, names []string) map[string][]netip.Addr {
	ctx, stop := context.WithTimeout(ctx, lookUpWait)
	defer stop()

	type answer struct {
		name      string
		addresses []netip.Addr
	}
	answers := make(chan answer, len(names))
	for _, name := range names {
		go func() {
			// The error is left: no address and no answer in time are shown alike.
			addresses, _ := lookup.lookUp(ctx, name)
			answers <- answer{name: name, addresses: addresses}
		}()
	}
	said := map[string][]netip.Addr{}
	for range names {
		answer := <-answers
		said[answer.name] = answer.addresses
	}
	return said
}

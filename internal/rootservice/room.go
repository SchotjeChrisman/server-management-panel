package rootservice

import "sync"

// The room for home operations: how many account-work copies of home operations may run at one
// moment, of one account and of the whole server. Deployments have a room of their own
// (deploy.go).
const (
	maxHomeOperationsPerAccount = 4
	maxHomeOperations           = 32
)

// room counts what runs of one kind, per account and on the whole server.
type room struct {
	lock       sync.Mutex
	perAccount map[string]int
	total      int

	maxPerAccount int
	maxTotal      int
}

func newRoom(maxPerAccount, maxTotal int) *room {
	return &room{perAccount: map[string]int{}, maxPerAccount: maxPerAccount, maxTotal: maxTotal}
}

// take gives the account a place, and says false when either cap is reached.
func (room *room) take(username string) bool {
	room.lock.Lock()
	defer room.lock.Unlock()
	if room.total >= room.maxTotal || room.perAccount[username] >= room.maxPerAccount {
		return false
	}
	room.total++
	room.perAccount[username]++
	return true
}

// give hands back a place the account took.
func (room *room) give(username string) {
	room.lock.Lock()
	defer room.lock.Unlock()
	room.total--
	room.perAccount[username]--
	if room.perAccount[username] == 0 {
		delete(room.perAccount, username)
	}
}

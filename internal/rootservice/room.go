package rootservice

import "sync"

// The room for home operations: how many account-work copies of home operations may run at one
// moment, of one account and of the whole server.
const (
	maxHomeOperationsPerAccount = 4
	maxHomeOperations           = 32
)

// room counts the copies of home operations that run.
type room struct {
	lock       sync.Mutex
	perAccount map[string]int
	total      int
}

func newRoom() *room {
	return &room{perAccount: map[string]int{}}
}

// take gives the account a place, and says false when either cap is reached.
func (room *room) take(username string) bool {
	room.lock.Lock()
	defer room.lock.Unlock()
	if room.total >= maxHomeOperations || room.perAccount[username] >= maxHomeOperationsPerAccount {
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

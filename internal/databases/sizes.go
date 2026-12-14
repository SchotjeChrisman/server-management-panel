package databases

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"

	"serverpanel/internal/rootapi"
)

// The root service runs one operation at a time and does not notice a caller that gave up, so
// every reload of a list behind a long operation would leave one more read in its queue, ahead of
// other accounts' work. The sizes are therefore kept per account for a while, and an account has
// one read on its way at most, which every view that comes meanwhile shares.

const (
	// keepSizesFor is how long an answer of read_databases is used for the views that follow it.
	keepSizesFor = 30 * time.Second
	// viewWait is how long a view waits for sizes before it shows its rows without them. The read
	// goes on, and its answer is kept for the next view.
	viewWait = 5 * time.Second
)

// keptSizes holds the last answer of read_databases per account and the read on its way.
type keptSizes struct {
	rootService RootService
	now         func() time.Time
	// viewWait is viewWait, shorter in tests.
	viewWait time.Duration

	lock    sync.Mutex
	answers map[string]keptAnswer
	reads   map[string]*sizeRead
}

// keptAnswer is an answer of read_databases with the names it was asked for.
type keptAnswer struct {
	names  []string
	sizes  rootapi.DatabaseSizes
	readAt time.Time
}

// sizeRead is one read_databases on its way. sizes and err are written before done is closed.
type sizeRead struct {
	names []string
	done  chan struct{}
	sizes rootapi.DatabaseSizes
	err   error
	// isDropped says that a job changed the account's databases while the read was on its way,
	// so its answer may miss one that is new. Guarded by the lock of keptSizes.
	isDropped bool
}

func newKeptSizes(rootService RootService, now func() time.Time) *keptSizes {
	return &keptSizes{
		rootService: rootService, now: now, viewWait: viewWait,
		answers: map[string]keptAnswer{}, reads: map[string]*sizeRead{},
	}
}

// of returns the sizes of the account's databases of these names, which are all its finished
// ones by name: those kept for the same names while they are young enough, else the answer of the
// read on its way, or of a new read when none is. A read for other names is waited for and then
// followed by one for these. isAnswered is false when no answer came within the view's wait.
func (kept *keptSizes) of(ctx context.Context, username string, names []string) (sizes rootapi.DatabaseSizes, isAnswered bool) {
	deadline := time.NewTimer(kept.viewWait)
	defer deadline.Stop()
	for {
		read, answer, isKept := kept.answerOrRead(ctx, username, names)
		if isKept {
			return answer, true
		}
		select {
		case <-read.done:
		case <-deadline.C:
			return rootapi.DatabaseSizes{}, false
		case <-ctx.Done():
			return rootapi.DatabaseSizes{}, false
		}
		if read.err != nil {
			return rootapi.DatabaseSizes{}, false
		}
		if !kept.wasDropped(read) && slices.Equal(read.names, names) {
			return read.sizes, true
		}
	}
}

// answerOrRead returns the kept answer of the account for these names while it is young enough;
// else the read on its way, which it starts for these names when there is none.
func (kept *keptSizes) answerOrRead(ctx context.Context, username string, names []string) (read *sizeRead, answer rootapi.DatabaseSizes, isKept bool) {
	kept.lock.Lock()
	defer kept.lock.Unlock()
	if answer, isThere := kept.answers[username]; isThere && slices.Equal(answer.names, names) && kept.now().Sub(answer.readAt) < keepSizesFor {
		return nil, answer.sizes, true
	}
	if read, isOnItsWay := kept.reads[username]; isOnItsWay {
		return read, rootapi.DatabaseSizes{}, false
	}
	read = &sizeRead{names: names, done: make(chan struct{})}
	kept.reads[username] = read
	// The read does not end with the view that started it: its answer serves the next views.
	go kept.carryOut(context.WithoutCancel(ctx), username, names, read)
	return read, rootapi.DatabaseSizes{}, false
}

// carryOut asks the root service for the sizes and keeps the answer, unless a job changed the
// account's databases meanwhile.
func (kept *keptSizes) carryOut(ctx context.Context, username string, names []string, read *sizeRead) {
	sizes, err := kept.rootService.ReadDatabases(ctx, rootapi.DatabasesFields{Username: username, Databases: names})
	if err != nil {
		// No view may be waiting for this read any more, so the log is the one place that hears.
		log.Printf("the sizes of the databases of %s were not read: %v", username, err)
	}
	kept.lock.Lock()
	read.sizes, read.err = sizes, err
	delete(kept.reads, username)
	if err == nil && !read.isDropped {
		kept.answers[username] = keptAnswer{names: read.names, sizes: sizes, readAt: kept.now()}
	}
	kept.lock.Unlock()
	close(read.done)
}

func (kept *keptSizes) wasDropped(read *sizeRead) bool {
	kept.lock.Lock()
	defer kept.lock.Unlock()
	return read.isDropped
}

// drop forgets the kept answer of an account, and the answer of the read on its way. That read
// stays the account's one read until it ends, and a view that waited for it asks again.
func (kept *keptSizes) drop(username string) {
	kept.lock.Lock()
	defer kept.lock.Unlock()
	delete(kept.answers, username)
	if read, isOnItsWay := kept.reads[username]; isOnItsWay {
		read.isDropped = true
	}
}

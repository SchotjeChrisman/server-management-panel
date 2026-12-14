package databases

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"serverpanel/internal/rootapi"
)

// listing is a Listing as a text to compare: "alice_a 2 users 14 tables 1024 bytes, alice_b missing".
func listingText(listing Listing) string {
	var texts []string
	for _, listed := range listing.Databases {
		text := fmt.Sprintf("%s %d users", listed.Name, listed.Users)
		switch {
		case listed.NotFinished:
			text += " not finished"
		case listed.IsMissing:
			text += " missing"
		case listing.HasSizes:
			text += fmt.Sprintf(" %d tables %d bytes", listed.Tables, listed.Bytes)
		}
		texts = append(texts, text)
	}
	return fmt.Sprintf("sizes=%t: %s", listing.HasSizes, strings.Join(texts, ", "))
}

func (fixture *fixture) wantListing(want string) {
	fixture.t.Helper()
	listing, err := fixture.service.List(ctx, fixture.account("alice"))
	if err != nil {
		fixture.t.Fatal(err)
	}
	if got := listingText(listing); got != want {
		fixture.t.Errorf("the list is\n%s\nwant\n%s", got, want)
	}
}

// Rule: the list shows the account's rows with their numbers of users and the sizes of the
// finished ones; a finished database MariaDB does not have is missing, and one that is not
// finished is not asked about.
func TestListShowsTheRowsWithTheirSizes(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop", "alice_report")
	fixture.addDatabase("alice", "alice_gone", false, "alice_gone")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.addDatabase("alice", "alice_empty", false)
	fixture.addDatabase("alan", "alan_shop", false, "alan_shop")
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop", Tables: 14, Bytes: 192937984})
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_empty"})
	fixture.wantListing("sizes=true: alice_empty 0 users 0 tables 0 bytes, alice_gone 1 users missing, alice_half 1 users not finished, alice_shop 2 users 14 tables 192937984 bytes")
}

// Rule: an account without finished databases asks the database server nothing.
func TestListWithoutFinishedDatabasesAsksNothing(t *testing.T) {
	fixture := newFixture(t)
	fixture.wantListing("sizes=true: ")
	fixture.addDatabase("alice", "alice_half", true, "alice_half")
	fixture.wantListing("sizes=true: alice_half 1 users not finished")
	if reads := fixture.rootService.readCount(); reads != 0 {
		t.Errorf("the list asked for sizes %d times, want none", reads)
	}
}

// Rule: when no sizes come within the wait, or the read fails, the rows are listed without them.
func TestListWithoutAnAnswer(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.failures[readDatabases] = refusedWith(rootapi.CodeUnreachable)
	fixture.wantListing("sizes=false: alice_shop 1 users")

	fixture.rootService.failures[readDatabases] = nil
	defer fixture.rootService.holdTheReads()()
	fixture.service.sizes.viewWait = 50 * time.Millisecond
	started := time.Now()
	fixture.wantListing("sizes=false: alice_shop 1 users")
	if took := time.Since(started); took > time.Second {
		t.Errorf("the list waited %s for sizes, want its wait", took)
	}
}

// Rule: fifty views of one account while a read is on its way make one request; each comes back
// within the wait with its rows. The answer is used for 30 seconds by the clock, and a view after
// them asks once more.
func TestViewsShareOneReadAndItsAnswer(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop", Tables: 1, Bytes: 12288})
	release := fixture.rootService.holdTheReads()
	fixture.service.sizes.viewWait = 200 * time.Millisecond

	var views sync.WaitGroup
	for range 50 {
		views.Go(func() {
			started := time.Now()
			listing, err := fixture.service.List(ctx, fixture.account("alice"))
			if err != nil || listing.HasSizes || len(listing.Databases) != 1 || time.Since(started) > 2*time.Second {
				t.Errorf("a view behind the held read got %+v, %v after %s", listing, err, time.Since(started))
			}
		})
	}
	views.Wait()
	if reads := fixture.rootService.readCount(); reads != 1 {
		t.Errorf("fifty views made %d reads, want 1", reads)
	}

	release()
	fixture.service.sizes.viewWait = viewWait
	fixture.wantListing("sizes=true: alice_shop 1 users 1 tables 12288 bytes")
	fixture.clock.pass(keepSizesFor - time.Second)
	fixture.wantListing("sizes=true: alice_shop 1 users 1 tables 12288 bytes")
	if reads := fixture.rootService.readCount(); reads != 1 {
		t.Errorf("views within 30 seconds of the answer made %d reads, want 1", reads)
	}
	fixture.clock.pass(time.Second)
	fixture.wantListing("sizes=true: alice_shop 1 users 1 tables 12288 bytes")
	if reads := fixture.rootService.readCount(); reads != 2 {
		t.Errorf("a view after 30 seconds made %d reads in all, want 2", reads)
	}
}

// Rule: a job drops what was kept for the account, and the answer of a read that was on its way
// at that moment is not kept: the next view asks again and sees the new database.
func TestACreateDropsTheKeptSizes(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop"})
	fixture.wantListing("sizes=true: alice_shop 1 users 0 tables 0 bytes")
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("blog", "blog"), nil); err != nil {
		t.Fatal(err)
	}
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_blog", Tables: 2, Bytes: 32768})
	fixture.wantListing("sizes=true: alice_blog 1 users 2 tables 32768 bytes, alice_shop 1 users 0 tables 0 bytes")
	if reads := fixture.rootService.readCount(); reads != 2 {
		t.Errorf("the views made %d reads, want 2", reads)
	}

	// A read is on its way while the next create runs.
	release := fixture.rootService.holdTheReads()
	fixture.service.sizes.viewWait = 50 * time.Millisecond
	fixture.clock.pass(keepSizesFor)
	fixture.wantListing("sizes=false: alice_blog 1 users, alice_shop 1 users")
	if _, err := fixture.service.Create(ctx, fixture.account("alice"), typed("wiki", "wiki"), nil); err != nil {
		t.Fatal(err)
	}
	release()
	fixture.service.sizes.viewWait = viewWait
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_wiki"})
	fixture.wantListing("sizes=true: alice_blog 1 users 2 tables 32768 bytes, alice_shop 1 users 0 tables 0 bytes, alice_wiki 1 users 0 tables 0 bytes")
	if reads := fixture.rootService.readCount(); reads != 4 {
		t.Errorf("the views made %d reads in all, want 4", reads)
	}
}

// Rule: a job that leaves the finished databases as they were drops the kept sizes all the same,
// also those of a read on its way.
func TestEveryJobDropsTheKeptSizes(t *testing.T) {
	fixture := newFixture(t)
	fixture.addDatabase("alice", "alice_shop", false, "alice_shop")
	fixture.addDatabase("alice", "alice_half", true)
	fixture.addDatabase("alice", "alice_more", true)
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop"})
	fixture.wantListing("sizes=true: alice_half 0 users not finished, alice_more 0 users not finished, alice_shop 1 users 0 tables 0 bytes")
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice_half"}, nil); err != nil {
		t.Fatal(err)
	}
	fixture.wantListing("sizes=true: alice_more 0 users not finished, alice_shop 1 users 0 tables 0 bytes")
	if reads := fixture.rootService.readCount(); reads != 2 {
		t.Errorf("the views made %d reads, want 2", reads)
	}

	release := fixture.rootService.holdTheReads()
	fixture.service.sizes.viewWait = 50 * time.Millisecond
	fixture.clock.pass(keepSizesFor)
	fixture.wantListing("sizes=false: alice_more 0 users not finished, alice_shop 1 users")
	if err := fixture.service.Delete(ctx, fixture.account("alice"), []string{"alice_more"}, nil); err != nil {
		t.Fatal(err)
	}
	release()
	fixture.service.sizes.viewWait = viewWait
	fixture.rootService.setSize(rootapi.DatabaseSize{Name: "alice_shop", Tables: 3, Bytes: 4096})
	fixture.wantListing("sizes=true: alice_shop 1 users 3 tables 4096 bytes")
	if reads := fixture.rootService.readCount(); reads != 4 {
		t.Errorf("the views made %d reads in all, want 4", reads)
	}
}

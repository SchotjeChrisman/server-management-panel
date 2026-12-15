package web

import (
	"testing"
	"time"
)

// The user dashboard shows the newest entries of the Activity log done for the account, with who
// started each and how it ended, and none done for another account.
func TestUserDashboardShowsRecentActivity(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	const statement = "INSERT INTO activity (what, done_for, started_by, started, took, result) VALUES (?, ?, ?, ?, 0, ?)"
	panel.exec(statement, "Create the mailbox info@alice.example.org", "alice", "hostco as alice", time.Now().UnixNano(), "done")
	panel.exec(statement, "Suspend bobby", "bobby", "webhaus", time.Now().UnixNano(), "done")
	home := contentOf(t, panel.visitorAs("alice").get("/user").Body.String())
	wantInOrder(t, home, `<h2 class="pf-v6-c-card__title-text">Recent activity</h2>`,
		`<div class="panel-item-name">Create the mailbox info@alice.example.org</div>`, "hostco as alice · ", "Done</span>")
	wantNone(t, home, "Suspend bobby")
	wantAll(t, contentOf(t, panel.visitorAs("bobby").get("/user").Body.String()), "Suspend bobby")
}

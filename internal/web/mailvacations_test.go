package web

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	vacationsList       = "/user/domains/alice.example.org/mail/vacations"
	createVacationRoute = vacationsList + "/create"
)

// vacationFields is a vacation message from the morning of 24 December 2098 to the evening of 4
// January 2099; without a mailbox it is the form of Modify.
func vacationFields(mailbox, text string) url.Values {
	fields := url.Values{
		"text": {text}, "start_part": {"Morning"}, "start_date": {"2098-12-24"}, "end_part": {"Evening"}, "end_date": {"2099-01-04"},
	}
	if mailbox != "" {
		fields.Set("mailbox", mailbox)
	}
	return fields
}

// Vacation messages as drawn on 122, and Set new vacation message and Modify vacation message as
// drawn on 123 with the parts of the day and a date box: the form offers the account's own mailbox
// and the domain's, each until it has one; a vacation message has its text written and then the
// domain's mail.
func TestVacationPages(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	wantInOrder(t, alice.get(createVacationRoute).Body.String(),
		`<a href="/user/domains/alice.example.org/mail/vacations" class="pf-v6-c-breadcrumb__link">Vacation messages</a>`,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Set new vacation message</h1>`,
		"Vacation account", `<option value="alice">alice@alice.example.org</option>`, `<option value="info">info@alice.example.org</option>`,
		"Vacation message", `name="text"`,
		"Vacation start", `<option value="Morning" selected>Morning</option>`, "Afternoon", "Evening",
		"Start date", `<input type="date" id="field-start_date" name="start_date" value=""`,
		"Vacation end", `<option value="Evening" selected>Evening</option>`,
		"End date", `<input type="date" id="field-end_date" name="end_date" value=""`, "Current server time: ",
		"Create", "Cancel",
	)

	asked := panel.rootService.requests()
	wantRedirect(t, alice.post(createVacationRoute, vacationFields("info", "Away until January.")), vacationsList+"?notice=vacation-saved")
	if got, want := panel.askedSince(asked), "write the vacation text of info of alice.example.org, write mail of alice.example.org [info:0]"; got != want {
		t.Errorf("creating asked the root service %q, want %q", got, want)
	}
	start := time.Date(2098, time.December, 24, 6, 0, 0, 0, time.Local).Unix()
	if written := panel.rootService.lastMailWritten().Vacations; len(written) != 1 || written[0].Start != start {
		t.Errorf("the vacation messages written are %+v, want one from %d", written, start)
	}
	wantLoggedNext(t, panel, len(panel.logged())-1, "setting a vacation message", did("Create vacation message for info@alice.example.org", "alice", "alice"))
	list := alice.get(vacationsList + "?notice=vacation-saved").Body.String()
	wantAll(t, list, "Vacation message saved")
	wantInOrder(t, list,
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Vacation messages</h1>`,
		`href="/user/domains/alice.example.org/mail/vacations/create"`, "Set new vacation message",
		`commandfor="confirm-delete"`, "Delete selected", "1 - 1 of 1",
		rowOf("info"), cellOf("Account", "info@alice.example.org"),
		cellOf("From", "24 December 2098, morning"), cellOf("Until", "4 January 2099, evening"),
		cellOf("Change", `<a href="/user/domains/alice.example.org/mail/vacations/info">modify</a>`),
		"Delete the ticked vacation messages?",
	)
	wantNone(t, alice.get(createVacationRoute).Body.String(), `<option value="info">`)

	const modify = vacationsList + "/info"
	wantInOrder(t, alice.get(modify).Body.String(),
		`<h1 class="pf-v6-c-title pf-m-2xl" id="page-title">Modify vacation message</h1>`,
		`value="info@alice.example.org"`, "disabled", "Away until January.</textarea>",
		`<option value="Morning" selected>`, `name="start_date" value="2098-12-24"`,
		`<option value="Evening" selected>`, `name="end_date" value="2099-01-04"`, "Update",
	)
	wantRedirect(t, alice.post(modify, with(vacationFields("", "Back soon."), "end_part", "Afternoon")), vacationsList+"?notice=vacation-saved")
	wantAll(t, alice.get(vacationsList).Body.String(), cellOf("Until", "4 January 2099, afternoon"))
	wantLoggedNext(t, panel, len(panel.logged())-1, "modifying a vacation message", did("Modify vacation message for info@alice.example.org", "alice", "alice"))

	wantRedirect(t, alice.post(vacationsList+"/delete", url.Values{"ticked": {"info"}}), vacationsList+"?notice=vacations-deleted")
	if rows := panel.rowsOf("mail_vacations"); rows != "" {
		t.Errorf("a deleted vacation message is still stored: %q", rows)
	}
}

// Rule: a refused form comes back with the reason at its field and what was typed, and changes
// nothing.
func TestVacationFormRefused(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	alice := panel.aliceWithMailboxes("info")
	before, asked := panel.state(), panel.rootService.requests()
	for _, refused := range []struct {
		fields url.Values
		field  string
	}{
		{vacationFields("nobody", "Away."), "mailbox"},
		{vacationFields("info", ""), "text"},
		{with(vacationFields("info", "Away."), "start_date", "soon"), "start_date"},
		{with(vacationFields("info", "Away."), "end_date", "2098-12-01"), "end_date"},
		{with(with(vacationFields("info", "Away."), "start_date", "2001-01-01"), "end_date", "2001-01-02"), "end_date"},
	} {
		answer := alice.post(createVacationRoute, refused.fields)
		wantStatus(t, answer, statusRefusedForm)
		wantAll(t, answer.Body.String(), fieldErrorMark(refused.field), `id="page-title">Set new vacation message</h1>`)
	}
	wantAll(t, alice.post(createVacationRoute, with(vacationFields("info", "<b>Away</b>"), "end_date", "2098-12-01")).Body.String(),
		"&lt;b&gt;Away&lt;/b&gt;</textarea>", `name="start_date" value="2098-12-24"`, `name="end_date" value="2098-12-01"`, `<option value="info" selected>`)
	if panel.state() != before || panel.askedSince(asked) != "" {
		t.Errorf("a refused vacation message changed what is stored or asked %q", panel.askedSince(asked))
	}
}

func TestVacationTexts(t *testing.T) {
	t.Parallel()
	for moment, want := range map[time.Time]string{
		time.Date(2026, time.December, 10, 3, 0, 0, 0, time.Local):  "night of 10 December 2026",
		time.Date(2026, time.December, 10, 13, 5, 0, 0, time.Local): "afternoon of 10 December 2026",
	} {
		if got := serverTimeText(moment); got != "Current server time: "+want+"." {
			t.Errorf("%v is %q", moment, got)
		}
	}
	if got := vacationMomentText(time.Date(2026, time.December, 24, 18, 0, 0, 0, time.Local)); got != "24 December 2026, evening" {
		t.Errorf("an evening is written %q", got)
	}
	if !strings.HasPrefix(serverTimeText(time.Now()), "Current server time: ") {
		t.Error("the line does not begin as drawn")
	}
}

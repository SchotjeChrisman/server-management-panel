package web

import (
	"net/http"
	"testing"
)

// Rule: a number in an address is 1 to 9 digits without a leading zero.
func TestParseNumber(t *testing.T) {
	numbers := map[string]int64{"1": 1, "91": 91, "999999999": 999999999}
	for text, want := range numbers {
		if number, isNumber := parseNumber(text); !isNumber || number != want {
			t.Errorf("parseNumber(%q) = %d, %t, want %d", text, number, isNumber, want)
		}
	}
	for _, text := range []string{"", "0", "01", "000000091", "1000000000", "-1", "+1", "1.0", "1e3", " 1", "1 ", "١", "one", "1/2", "0x1f"} {
		if number, isNumber := parseNumber(text); isNumber {
			t.Errorf("parseNumber(%q) = %d, want no number", text, number)
		}
	}
	if got := numberText(91); got != "000000091" {
		t.Errorf("numberText(91) = %q", got)
	}
}

// Rule: an address with anything but a number is no page (404); the number of another
// account's message or ticket is refused (403), like one nobody has.
func TestNumberInAnAddress(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss, asHostco, asWebhaus, asAlice, asBobby := panel.visitorAs("boss"), panel.visitorAs("hostco"), panel.visitorAs("webhaus"), panel.visitorAs("alice"), panel.visitorAs("bobby")
	wantRedirect(t, asHostco.post("/reseller/users/message/send", messageTo("Maintenance", "alice")), "/reseller/users?notice=message-sent")
	wantRedirect(t, asAlice.post("/user/messages/create", draftFields("Mail is broken", "Nothing arrives.")), "/user/messages?notice=ticket-created")
	wantRedirect(t, asHostco.post("/reseller/contact-admin", draftFields("More disk", "Please.")), "/reseller/messages?notice=ticket-created")
	before := panel.state()

	for _, number := range []string{"0", "01", "000000001", "1000000000", "-1", "1.0", "one", "1%20"} {
		for _, list := range []string{"/user/messages/", "/reseller/support/"} {
			visitor := asAlice
			if list == "/reseller/support/" {
				visitor = asHostco
			}
			wantStatus(t, visitor.get(list+number), http.StatusNotFound)
		}
		wantStatus(t, asAlice.post("/user/messages/"+number+"/reply", replyFields("A reply.")), http.StatusNotFound)
		wantStatus(t, asHostco.post("/reseller/support/"+number+"/reply", answerFields("An answer.", "open")), http.StatusNotFound)
		wantStatus(t, asHostco.post("/reseller/support/"+number+"/status", answerFields("", "closed")), http.StatusNotFound)
	}

	// 1 is the message to alice, 2 the ticket of alice to hostco, 3 that of hostco to the admins.
	refused := []struct {
		visitor *visitor
		path    string
	}{
		{asBobby, "/user/messages/1"}, {asBobby, "/user/messages/2"}, {asAlice, "/user/messages/3"}, {asAlice, "/user/messages/4"},
		{asHostco, "/reseller/messages/1"}, {asHostco, "/reseller/messages/2"}, {asWebhaus, "/reseller/messages/3"},
		{asWebhaus, "/reseller/support/2"}, {asBoss, "/reseller/support/2"}, {asBoss, "/admin/support/2"},
		{asHostco, "/reseller/support/3"}, {asHostco, "/reseller/support/1"}, {asBoss, "/admin/support/1"},
		{asBoss, "/admin/messages/1"}, {asBoss, "/admin/messages/3"},
	}
	for _, test := range refused {
		answer := test.visitor.get(test.path)
		wantStatus(t, answer, http.StatusForbidden)
		wantNone(t, answer.Body.String(), "Maintenance", "Mail is broken", "More disk")
	}
	posts := []struct {
		visitor *visitor
		path    string
	}{
		{asBobby, "/user/messages/2/reply"}, {asWebhaus, "/reseller/messages/3/reply"},
		{asWebhaus, "/reseller/support/2/reply"}, {asBoss, "/reseller/support/2/reply"}, {asBoss, "/admin/support/2/reply"},
		{asWebhaus, "/reseller/support/2/status"}, {asBoss, "/admin/support/2/status"}, {asHostco, "/reseller/support/3/status"},
		// The sender of a ticket replies on its Message system and does not answer it.
		{asHostco, "/reseller/support/3/reply"},
	}
	for _, test := range posts {
		wantStatus(t, test.visitor.post(test.path, answerFields("Let me in.", "closed")), http.StatusForbidden)
	}
	if panel.state() != before {
		t.Error("a request that was refused changed what is stored")
	}

	for _, test := range []struct {
		visitor *visitor
		path    string
	}{{asAlice, "/user/messages/1"}, {asAlice, "/user/messages/2"}, {asHostco, "/reseller/support/2"}, {asHostco, "/reseller/messages/3"}, {asBoss, "/admin/support/3"}} {
		wantStatus(t, test.visitor.get(test.path), http.StatusOK)
	}
}

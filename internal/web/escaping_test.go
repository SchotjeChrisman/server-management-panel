package web

import (
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Rule: what a person typed is shown again as text, never as markup of the page.
func TestTypedMarkupComesOutEscaped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	visitors := map[string]*visitor{"boss": panel.visitorAs("boss"), "hostco": panel.visitorAs("hostco"), "alice": panel.visitorAs("alice")}
	before := panel.state()

	// everyFieldMarkup fills every field of a form with markup.
	everyFieldMarkup := func(names ...string) url.Values {
		fields := url.Values{}
		for _, name := range names {
			fields.Set(name, markup)
		}
		return fields
	}
	accountFieldNames := []string{"username", "email", "password", "package", "domain", "domain_ip", "ip"}
	packageFieldNames := append([]string{"package_name", "ips", "name_servers"}, limitFieldNames...)
	passwordFieldNames := []string{"username", "password", "repeat_password"}
	tests := []struct {
		session string
		path    string
		fields  url.Values
		// isShownAgain says that the answer is the form with what was typed in it.
		isShownAgain bool
	}{
		{"boss", "/admin/admins/create", everyFieldMarkup(accountFieldNames...), true},
		{"boss", "/admin/resellers/create", everyFieldMarkup(accountFieldNames...), true},
		{"hostco", "/reseller/users/create", everyFieldMarkup(accountFieldNames...), true},
		{"boss", "/admin/reseller-packages/add", everyFieldMarkup(packageFieldNames...), true},
		{"hostco", "/reseller/user-packages/add", everyFieldMarkup(packageFieldNames...), true},
		{"boss", "/admin/reseller-packages/edit/" + resellerPackage, everyFieldMarkup(packageFieldNames...), true},
		{"hostco", "/reseller/user-packages/edit/" + userPackage, everyFieldMarkup(packageFieldNames...), true},
		{"boss", "/admin/resellers/hostco/modify", everyFieldMarkup(packageFieldNames[1:]...), true},
		{"hostco", "/reseller/users/alice/modify", everyFieldMarkup(limitFieldNames...), true},
		{"boss", "/admin/resellers/hostco/modify", everyFieldMarkup("package"), false},
		{"boss", "/admin/passwords", everyFieldMarkup(passwordFieldNames...), true},
		{"hostco", "/reseller/passwords", everyFieldMarkup(passwordFieldNames...), true},
		{"boss", "/admin/admins/suspend", everyFieldMarkup("ticked"), false},
		{"boss", "/admin/resellers/delete", everyFieldMarkup("ticked"), false},
		{"hostco", "/reseller/users/delete", everyFieldMarkup("ticked"), false},
		{"boss", "/admin/reseller-packages/delete", everyFieldMarkup("ticked"), false},
		{"hostco", "/reseller/user-packages/delete", everyFieldMarkup("ticked"), false},
		{"alice", "/user/domains/add", url.Values{"domain": {markup}, "php_version": {"8.5"}}, true},
		{"alice", "/user/domains/add", everyFieldMarkup("domain", "php_version"), true},
		{"alice", "/user/domains/suspend", everyFieldMarkup("ticked"), false},
		{"alice", "/user/domains/delete", everyFieldMarkup("ticked", "confirmation"), false},
		{"boss", "/admin/settings/administrator", everyFieldMarkup("backup_max_disk_usage_percent"), true},
		{"boss", "/admin/settings/server", everyFieldMarkup(slices.Collect(maps.Keys(serverCardFields("")))...), true},
		{"boss", "/admin/api-tokens/create", everyFieldMarkup("name", "can", "lasts", "current_password"), true},
		{"boss", "/admin/api-tokens/revoke", everyFieldMarkup("token"), false},
		{"boss", "/admin/notifications", everyFieldMarkup("webhook_on", "webhook_address"), true},
		{"boss", "/admin/notifications/test", everyFieldMarkup("webhook_on", "webhook_address"), false},
		// Markup alone would be a comment like any other, so a tab makes it one that is refused.
		{"boss", "/admin/resellers/hostco/comments", url.Values{"comment": {markup + "\t"}}, true},
		{"hostco", "/reseller/users/alice/comments", url.Values{"comment": {markup + "\t"}}, true},
	}
	for _, test := range tests {
		html := visitors[test.session].post(test.path, test.fields).Body.String()
		wantNone(t, html, markup, "<script>alert")
		if test.isShownAgain && !strings.Contains(html, markupEscaped) {
			t.Errorf("%s does not show again what was typed", test.path)
		}
	}
	for _, path := range []string{"/admin/resellers/", "/reseller/users/", "/admin/reseller-packages/edit/", "/reseller/user-packages/edit/"} {
		for _, page := range []string{"", "/modify"} {
			html := visitors["boss"].get(path + url.PathEscape(markup) + page).Body.String()
			wantNone(t, html, markup, "<script>alert", markupEscaped)
		}
	}
	if panel.state() != before {
		t.Error("a form full of markup changed what is stored")
	}
}

// An e-mail address may hold characters that mean something in HTML. It is stored as typed
// and escaped wherever it is shown.
func TestStoredValueComesOutEscaped(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	const email, emailEscaped = "o'hara&sons@example.com", "o&#39;hara&amp;sons@example.com"

	asBoss, asHostco := panel.visitorAs("boss"), panel.visitorAs("hostco")
	wantRedirect(t, asBoss.post("/admin/admins/create", with(accountFields("ohara", ""), "email", email)), "/admin/admins?notice=account-created")
	asHostco.post("/reseller/users/create", with(accountFields("oharas", userPackage), "email", email))
	if stored := panel.account("oharas").Email; stored != email {
		t.Fatalf("the address was stored as %q", stored)
	}
	for _, html := range []string{asBoss.get("/admin/admins").Body.String(), asHostco.get("/reseller/users/oharas").Body.String()} {
		wantAll(t, html, emailEscaped)
		wantNone(t, html, email)
	}
}

// Every link of the sidebar on the two home pages leads to a page that is there.
func TestHomePagesLeadToPagesThatExist(t *testing.T) {
	t.Parallel()
	panel := newPopulatedPanel(t)
	asBoss := panel.visitorAs("boss")
	linkToAPage := regexp.MustCompile(`<a class="pf-v6-c-nav__link" href="([^"]+)"><span class="pf-v6-c-nav__link-text">`)
	// An admin at Reseller level has neither Contact server admin nor a Message system there.
	wantLinks := map[string]int{"/admin": 39, "/reseller": 11}
	for home, want := range wantLinks {
		links := linkToAPage.FindAllStringSubmatch(asBoss.get(home).Body.String(), -1)
		if len(links) != want {
			t.Errorf("%s has %d links, want %d", home, len(links), want)
		}
		for _, link := range links {
			wantStatus(t, asBoss.get(link[1]), 200)
		}
	}
}

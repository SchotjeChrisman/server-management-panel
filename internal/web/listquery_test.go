package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

var sortKeysTested = []string{"username", "status"}

// Rule: a list takes q, sort, desc, page and per from its address, and a value outside what it
// takes counts as not given.
func TestParseListQuery(t *testing.T) {
	plain := listQuery{Page: 1, PerPage: 20}
	with := func(change func(query *listQuery)) listQuery {
		query := plain
		change(&query)
		return query
	}
	longest := strings.Repeat("é", 64)
	tests := []struct {
		address string
		want    listQuery
	}{
		{"", plain},
		{"q=host", with(func(query *listQuery) { query.Search = "host" })},
		{"q=" + longest, with(func(query *listQuery) { query.Search = longest })},
		{"q=" + longest + "x", plain},
		{"q=%27+OR+1%3D1+--", with(func(query *listQuery) { query.Search = "' OR 1=1 --" })},
		{"sort=status", with(func(query *listQuery) { query.Sort = "status" })},
		{"sort=status&desc=1", with(func(query *listQuery) { query.Sort = "status"; query.Descending = true })},
		{"sort=status&desc=true", with(func(query *listQuery) { query.Sort = "status" })},
		{"sort=status&desc=0", with(func(query *listQuery) { query.Sort = "status" })},
		{"sort=Status", plain},
		{"sort=password_hash", plain},
		{"sort=username%3B+DROP+TABLE+accounts", plain},
		// Without a column there is nothing to turn around.
		{"desc=1", plain},
		{"sort=password_hash&desc=1", plain},
		{"page=3", with(func(query *listQuery) { query.Page = 3 })},
		{"page=0", plain},
		{"page=-1", plain},
		{"page=%2B2", plain},
		{"page=2.5", plain},
		{"page=two", plain},
		{"page=99999999999999999999", plain},
		{"page=2147483648", plain},
		{"per=10", with(func(query *listQuery) { query.PerPage = 10 })},
		{"per=50", with(func(query *listQuery) { query.PerPage = 50 })},
		{"per=100", with(func(query *listQuery) { query.PerPage = 100 })},
		{"per=20", plain},
		{"per=0", plain},
		{"per=25", plain},
		{"per=1000000", plain},
		{"per=-10", plain},
		{"per=all", plain},
		{"q=al&sort=username&desc=1&page=2&per=10", listQuery{Search: "al", Sort: "username", Descending: true, Page: 2, PerPage: 10}},
		// One wrong value does not take the others with it.
		{"q=al&sort=nosuch&page=2&per=7", with(func(query *listQuery) { query.Search = "al"; query.Page = 2 })},
	}
	for _, test := range tests {
		values, err := url.ParseQuery(test.address)
		if err != nil {
			t.Fatal(err)
		}
		if got := parseListQuery(values, sortKeysTested); got != test.want {
			t.Errorf("parseListQuery(%q) = %+v, want %+v", test.address, got, test.want)
		}
	}
}

// Rule: the values are read on GET only.
func TestListQueryIsReadOnGetOnly(t *testing.T) {
	const address = "/admin/resellers?q=al&sort=username&desc=1&page=2&per=10"
	asked := listQueryOf(httptest.NewRequest(http.MethodGet, address, nil), sortKeysTested)
	if want := (listQuery{Search: "al", Sort: "username", Descending: true, Page: 2, PerPage: 10}); asked != want {
		t.Errorf("a GET asks %+v, want %+v", asked, want)
	}
	posted := httptest.NewRequest(http.MethodPost, address, strings.NewReader("q=al&page=2"))
	posted.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if got, want := listQueryOf(posted, sortKeysTested), (listQuery{Page: 1, PerPage: 20}); got != want {
		t.Errorf("a POST asks %+v, want the plain list %+v", got, want)
	}
}

func TestListQueryAddress(t *testing.T) {
	tests := []struct {
		query listQuery
		want  string
	}{
		{listQuery{Page: 1, PerPage: 20}, "/list"},
		{listQuery{Search: "a b&c", Page: 1, PerPage: 20}, "/list?q=a+b%26c"},
		{listQuery{Sort: "status", Page: 1, PerPage: 20}, "/list?sort=status"},
		{listQuery{Sort: "status", Descending: true, Page: 3, PerPage: 50}, "/list?desc=1&page=3&per=50&sort=status"},
	}
	for _, test := range tests {
		address := test.query.address("/list")
		if address != test.want {
			t.Errorf("the address of %+v is %q, want %q", test.query, address, test.want)
		}
		// What an address says is what the list reads from it again.
		parsed, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if again := parseListQuery(parsed.Query(), sortKeysTested); again != test.query {
			t.Errorf("%q is read as %+v, want %+v", address, again, test.query)
		}
	}
}

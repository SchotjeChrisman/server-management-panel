package web

import (
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"unicode/utf8"
)

// This file holds what a list takes from its address: what is searched for, the order, and
// which rows are shown. The list view in listview.go acts on it.

// The names these travel under in the address of a list.
const (
	paramSearch     = "q"
	paramSort       = "sort"
	paramDescending = "desc"
	paramPage       = "page"
	paramPerPage    = "per"
)

const (
	maxSearchLength = 64 // in characters
	defaultPerPage  = 20
	isDescending    = "1"
)

// perPageChoices is how many rows a page of a list can have.
var perPageChoices = []int{10, defaultPerPage, 50, 100}

// listQuery is what the address of a list asks for.
type listQuery struct {
	Search     string // rows must hold this text in the list's search column; empty: every row
	Sort       string // the key of the column to sort by; empty: the list's own order
	Descending bool   // the order of Sort turned around
	Page       int    // from 1
	PerPage    int    // one of perPageChoices
}

// listQueryOf reads what a request asks of a list whose columns have these keys. Only a GET asks
// anything: a form shown again after a refused POST shows the list as it is at first.
func listQueryOf(r *http.Request, sortKeys []string) listQuery {
	if r.Method != http.MethodGet {
		return parseListQuery(nil, sortKeys)
	}
	return parseListQuery(r.URL.Query(), sortKeys)
}

// parseListQuery takes a list's query from the values of its address. A value outside what a
// list takes counts as not given. Nothing of it ever becomes part of an SQL text: the list view
// searches, sorts and cuts in memory.
func parseListQuery(values url.Values, sortKeys []string) listQuery {
	query := listQuery{Page: 1, PerPage: defaultPerPage}
	if search := values.Get(paramSearch); utf8.RuneCountInString(search) <= maxSearchLength {
		query.Search = search
	}
	if sort := values.Get(paramSort); slices.Contains(sortKeys, sort) {
		query.Sort = sort
		query.Descending = values.Get(paramDescending) == isDescending
	}
	// 31 bits keep the number inside an int everywhere; ParseUint takes no sign.
	if page, err := strconv.ParseUint(values.Get(paramPage), 10, 31); err == nil && page >= 1 {
		query.Page = int(page)
	}
	if perPage, err := strconv.ParseUint(values.Get(paramPerPage), 10, 31); err == nil && slices.Contains(perPageChoices, int(perPage)) {
		query.PerPage = int(perPage)
	}
	return query
}

// address returns the address of the list at path that asks for this query. What a list does
// when nothing is given is left out, so the plain list keeps its plain address. always is what
// the list's address carries whatever is asked.
func (query listQuery) address(path string, always ...HiddenField) string {
	values := url.Values{}
	for _, kept := range always {
		values.Set(kept.Name, kept.Value)
	}
	if query.Search != "" {
		values.Set(paramSearch, query.Search)
	}
	for _, kept := range query.orderAndPerPage() {
		values.Set(kept.Name, kept.Value)
	}
	if query.Page > 1 {
		values.Set(paramPage, strconv.Itoa(query.Page))
	}
	if len(values) == 0 {
		return path
	}
	return path + "?" + values.Encode()
}

// orderAndPerPage is the part of the query a new search keeps, as the fields the search box
// sends along. The page is not in it: a new search begins on its first page.
func (query listQuery) orderAndPerPage() []HiddenField {
	var fields []HiddenField
	if query.Sort != "" {
		fields = append(fields, HiddenField{Name: paramSort, Value: query.Sort})
	}
	if query.Descending {
		fields = append(fields, HiddenField{Name: paramDescending, Value: isDescending})
	}
	if query.PerPage != defaultPerPage {
		fields = append(fields, HiddenField{Name: paramPerPage, Value: strconv.Itoa(query.PerPage)})
	}
	return fields
}

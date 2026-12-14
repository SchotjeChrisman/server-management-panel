package web

import (
	"cmp"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// This file holds the list view every table shares: search in one column, sorting by a column
// title, and paging. A page describes its table as a list of its rows' type, fetches the rows the
// session may see as before, and has the view pick the rows to show.

// list describes a table whose rows are made from values of T.
type list[T any] struct {
	Path string // the list's own address
	// Always is what every address of the list carries beside what is asked, such as closed=1
	// for the list of closed tickets; empty: nothing.
	Always      []HiddenField
	SearchLabel string              // what the empty search box says, such as "Find a reseller"
	SearchIn    func(item T) string // the text of the one column the search looks at
	Columns     []listColumn[T]
}

// listColumn is one column of a list.
type listColumn[T any] struct {
	Key   string // names the column in the address: sort=Key
	Title string
	Cell  func(item T) Cell
	// Compare gives the order a click on the title sorts by; nil: by the text of the cells.
	Compare func(a, b T) int
	// IsWide is Column.IsWide.
	IsWide bool
}

// shownList is what one request sees of a list.
type shownList[T any] struct {
	Items   []T      // the rows of the page asked for, in order
	Columns []Column // the titles, each leading to the list sorted by its column
	Search  Search
	Paging  Paging
}

// query reads what a request asks of this list.
func (list list[T]) query(r *http.Request) listQuery {
	keys := make([]string, len(list.Columns))
	for position, column := range list.Columns {
		keys[position] = column.Key
	}
	return listQueryOf(r, keys)
}

// show picks from items, which come in the list's own order, the rows the query asks for.
// A page past the end shows the last one.
func (list list[T]) show(query listQuery, items []T) shownList[T] {
	found := list.search(items, query.Search)
	list.sort(found, query)
	query.Page = min(query.Page, lastPage(len(found), query.PerPage))
	first := (query.Page - 1) * query.PerPage
	end := min(first+query.PerPage, len(found))
	return shownList[T]{
		Items:   found[first:end],
		Columns: list.columnTitles(query),
		Search: Search{
			Path: list.Path, Name: paramSearch, MaxLength: maxSearchLength,
			Label: list.SearchLabel, Value: query.Search, Kept: append(slices.Clone(list.Always), query.orderAndPerPage()...),
		},
		Paging: list.paging(query, first, end, len(found)),
	}
}

// cells returns the cells of one row, in the order of the columns.
func (list list[T]) cells(item T) []Cell {
	cells := make([]Cell, len(list.Columns))
	for position, column := range list.Columns {
		cells[position] = column.Cell(item)
	}
	return cells
}

// search returns the items that hold the typed text in the search column, as a slice of its own.
func (list list[T]) search(items []T, typed string) []T {
	found := make([]T, 0, len(items))
	for _, item := range items {
		if containsWithoutCase(list.SearchIn(item), typed) {
			found = append(found, item)
		}
	}
	return found
}

// containsWithoutCase says whether text holds typed, ASCII letters compared without case.
func containsWithoutCase(text, typed string) bool {
	return strings.Contains(lowerASCII(text), lowerASCII(typed))
}

// sort puts items in the order of the column the query names. Rows that are equal there keep
// the list's own order.
func (list list[T]) sort(items []T, query listQuery) {
	position := slices.IndexFunc(list.Columns, func(column listColumn[T]) bool { return column.Key == query.Sort })
	if position < 0 {
		return
	}
	compare := list.Columns[position].comparison()
	if query.Descending {
		ascending := compare
		compare = func(a, b T) int { return ascending(b, a) }
	}
	slices.SortStableFunc(items, compare)
}

func (column listColumn[T]) comparison() func(a, b T) int {
	if column.Compare != nil {
		return column.Compare
	}
	return func(a, b T) int {
		return cmp.Compare(column.Cell(a).sortText(), column.Cell(b).sortText())
	}
}

// sortText is the text a cell is sorted by when its column has no order of its own. Like the
// search it takes ASCII letters without case, so that "Basic" stands before "Direct" and
// "starter" after both.
func (cell Cell) sortText() string {
	if cell.Status != "" {
		return string(cell.Status)
	}
	return lowerASCII(cell.Text)
}

// lastPage is the number of the last page of so many rows; a list without rows has one page.
func lastPage(rows, perPage int) int {
	return max(1, (rows+perPage-1)/perPage)
}

// columnTitles makes each title a link: to the list sorted by that column, or turned around
// when it is sorted by it already. A new order begins on the first page.
func (list list[T]) columnTitles(query listQuery) []Column {
	titles := make([]Column, len(list.Columns))
	for position, column := range list.Columns {
		isSortedByThis := query.Sort == column.Key
		sorted := query
		sorted.Sort = column.Key
		sorted.Descending = isSortedByThis && !query.Descending
		sorted.Page = 1
		titles[position] = Column{Title: column.Title, SortPath: sorted.address(list.Path, list.Always...)}
		switch {
		case isSortedByThis && query.Descending:
			titles[position].Sorted = Descending
		case isSortedByThis:
			titles[position].Sorted = Ascending
		}
	}
	return titles
}

// paging describes the page shown: rows first to end, counted from 0, of total.
func (list list[T]) paging(query listQuery, first, end, total int) Paging {
	paging := Paging{Count: "0 of 0"}
	if total > 0 {
		paging.Count = strconv.Itoa(first+1) + " - " + strconv.Itoa(end) + " of " + strconv.Itoa(total)
	}
	if query.Page > 1 {
		before := query
		before.Page--
		paging.Previous = before.address(list.Path, list.Always...)
	}
	if end < total {
		after := query
		after.Page++
		paging.Next = after.address(list.Path, list.Always...)
	}
	for _, perPage := range perPageChoices {
		choice := query
		choice.PerPage = perPage
		choice.Page = 1
		paging.PerPage = append(paging.PerPage, Choice{
			Label:     strconv.Itoa(perPage) + " per page",
			Path:      choice.address(list.Path, list.Always...),
			IsCurrent: perPage == query.PerPage,
		})
	}
	return paging
}

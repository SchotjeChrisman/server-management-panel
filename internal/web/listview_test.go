package web

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"testing"
)

// fruit is the row of the list these tests show.
type fruit struct {
	Name  string
	Count int
}

var fruitList = list[fruit]{
	Path:        "/fruit",
	SearchLabel: "Find a fruit",
	SearchIn:    func(item fruit) string { return item.Name },
	Columns: []listColumn[fruit]{
		{Key: "name", Title: "Fruit", Cell: func(item fruit) Cell { return Cell{Text: item.Name} }},
		{
			Key: "count", Title: "Count",
			Cell:    func(item fruit) Cell { return Cell{Text: fmt.Sprint(item.Count)} },
			Compare: func(a, b fruit) int { return cmp.Compare(a.Count, b.Count) },
		},
	},
}

// The list's own order, which is neither that of the names nor that of the counts.
var fruits = []fruit{{"Pear", 9}, {"apple", 10}, {"Cherry", 9}, {"APPLEJACK", 2}, {"Äpfel", 100}, {"banana", 9}}

func namesOf(items []fruit) string {
	names := make([]string, len(items))
	for position, item := range items {
		names[position] = item.Name
	}
	return strings.Join(names, " ")
}

func plainQuery() listQuery {
	return listQuery{Page: 1, PerPage: defaultPerPage}
}

// Rule: the search finds the rows whose one column contains the typed text, ASCII letters
// compared without case.
func TestListSearch(t *testing.T) {
	tests := []struct{ typed, want string }{
		{"", "Pear apple Cherry APPLEJACK Äpfel banana"},
		{"apple", "apple APPLEJACK"},
		{"APPLE", "apple APPLEJACK"},
		{"pLe", "apple APPLEJACK"},
		{"an", "banana"},
		{"e", "Pear apple Cherry APPLEJACK Äpfel"},
		// Only ASCII letters are compared without case.
		{"Ä", "Äpfel"},
		{"ä", ""},
		{"apple pear", ""},
		{"%", ""},
		{"_", ""},
		{"nosuch", ""},
	}
	for _, test := range tests {
		query := plainQuery()
		query.Search = test.typed
		shown := fruitList.show(query, fruits)
		if got := namesOf(shown.Items); got != test.want {
			t.Errorf("a search for %q finds %q, want %q", test.typed, got, test.want)
		}
		if shown.Search.Value != test.typed {
			t.Errorf("the search box holds %q, want %q", shown.Search.Value, test.typed)
		}
	}
}

// Rule: a column title sorts by that column and a second click turns it around; without one the
// order is the list's own.
func TestListSort(t *testing.T) {
	tests := []struct {
		sort       string
		descending bool
		want       string
	}{
		{"", false, "Pear apple Cherry APPLEJACK Äpfel banana"},
		// ASCII letters without case, as in the search.
		{"name", false, "apple APPLEJACK banana Cherry Pear Äpfel"},
		{"name", true, "Äpfel Pear Cherry banana APPLEJACK apple"},
		// By number, not by text, and rows with the same count keep the list's own order.
		{"count", false, "APPLEJACK Pear Cherry banana apple Äpfel"},
		{"count", true, "Äpfel apple Pear Cherry banana APPLEJACK"},
	}
	for _, test := range tests {
		query := plainQuery()
		query.Sort, query.Descending = test.sort, test.descending
		if got := namesOf(fruitList.show(query, fruits).Items); got != test.want {
			t.Errorf("sorted by %q, descending %v: %q, want %q", test.sort, test.descending, got, test.want)
		}
	}
	if namesOf(fruits) != "Pear apple Cherry APPLEJACK Äpfel banana" {
		t.Error("showing the list changed the order of the rows it was given")
	}
}

func TestListColumnTitles(t *testing.T) {
	query := listQuery{Search: "a", Page: 3, PerPage: 50}
	unsorted := fruitList.show(query, fruits).Columns
	want := []Column{
		{Title: "Fruit", SortPath: "/fruit?per=50&q=a&sort=name"},
		{Title: "Count", SortPath: "/fruit?per=50&q=a&sort=count"},
	}
	if !slices.Equal(unsorted, want) {
		t.Errorf("the titles of the unsorted list are %+v, want %+v", unsorted, want)
	}

	query.Sort = "name"
	ascending := fruitList.show(query, fruits).Columns
	want = []Column{
		{Title: "Fruit", SortPath: "/fruit?desc=1&per=50&q=a&sort=name", Sorted: Ascending},
		{Title: "Count", SortPath: "/fruit?per=50&q=a&sort=count"},
	}
	if !slices.Equal(ascending, want) {
		t.Errorf("the titles of the list sorted by name are %+v, want %+v", ascending, want)
	}

	query.Descending = true
	descending := fruitList.show(query, fruits).Columns
	want = []Column{
		{Title: "Fruit", SortPath: "/fruit?per=50&q=a&sort=name", Sorted: Descending},
		{Title: "Count", SortPath: "/fruit?per=50&q=a&sort=count"},
	}
	if !slices.Equal(descending, want) {
		t.Errorf("the titles of the list sorted by name, turned around, are %+v, want %+v", descending, want)
	}
}

// manyFruits returns so many rows, named row-001 and so on.
func manyFruits(count int) []fruit {
	items := make([]fruit, count)
	for position := range items {
		items[position] = fruit{Name: fmt.Sprintf("row-%03d", position+1)}
	}
	return items
}

// Rule: the toolbar says "1 - 20 of 318" with previous, next and the choice of rows per page,
// and a page past the end shows the last one.
func TestListPaging(t *testing.T) {
	tests := []struct {
		rows, page, perPage int
		wantCount           string
		wantFirst, wantLast string
		wantPrevious        string
		wantNext            string
	}{
		{318, 1, 20, "1 - 20 of 318", "row-001", "row-020", "", "/fruit?page=2"},
		{318, 2, 20, "21 - 40 of 318", "row-021", "row-040", "/fruit", "/fruit?page=3"},
		{318, 16, 20, "301 - 318 of 318", "row-301", "row-318", "/fruit?page=15", ""},
		{318, 17, 20, "301 - 318 of 318", "row-301", "row-318", "/fruit?page=15", ""},
		{318, 2147483647, 20, "301 - 318 of 318", "row-301", "row-318", "/fruit?page=15", ""},
		{318, 4, 100, "301 - 318 of 318", "row-301", "row-318", "/fruit?page=3&per=100", ""},
		{318, 2, 10, "11 - 20 of 318", "row-011", "row-020", "/fruit?per=10", "/fruit?page=3&per=10"},
		{20, 1, 20, "1 - 20 of 20", "row-001", "row-020", "", ""},
		{20, 2, 20, "1 - 20 of 20", "row-001", "row-020", "", ""},
		{21, 2, 20, "21 - 21 of 21", "row-021", "row-021", "/fruit", ""},
		{1, 1, 50, "1 - 1 of 1", "row-001", "row-001", "", ""},
	}
	for _, test := range tests {
		shown := fruitList.show(listQuery{Page: test.page, PerPage: test.perPage}, manyFruits(test.rows))
		paging := shown.Paging
		if paging.Count != test.wantCount || paging.Previous != test.wantPrevious || paging.Next != test.wantNext {
			t.Errorf("%d rows, page %d of %d each: count %q, previous %q, next %q; want %q, %q, %q",
				test.rows, test.page, test.perPage, paging.Count, paging.Previous, paging.Next, test.wantCount, test.wantPrevious, test.wantNext)
		}
		if first, last := shown.Items[0].Name, shown.Items[len(shown.Items)-1].Name; first != test.wantFirst || last != test.wantLast {
			t.Errorf("%d rows, page %d of %d each: shows %s to %s, want %s to %s", test.rows, test.page, test.perPage, first, last, test.wantFirst, test.wantLast)
		}
	}
}

func TestListWithoutRows(t *testing.T) {
	for _, page := range []int{1, 7} {
		shown := fruitList.show(listQuery{Search: "nosuch", Page: page, PerPage: 20}, fruits)
		if len(shown.Items) != 0 || shown.Paging.Count != "0 of 0" || shown.Paging.Previous != "" || shown.Paging.Next != "" {
			t.Errorf("page %d of a list without rows: %d rows, paging %+v", page, len(shown.Items), shown.Paging)
		}
	}
}

func TestListPerPageChoices(t *testing.T) {
	query := listQuery{Search: "a", Sort: "name", Page: 2, PerPage: 50}
	got := fruitList.show(query, manyFruits(318)).Paging.PerPage
	// Another number of rows per page begins on the first page.
	want := []Choice{
		{Label: "10 per page", Path: "/fruit?per=10&q=a&sort=name"},
		{Label: "20 per page", Path: "/fruit?q=a&sort=name"},
		{Label: "50 per page", Path: "/fruit?per=50&q=a&sort=name", IsCurrent: true},
		{Label: "100 per page", Path: "/fruit?per=100&q=a&sort=name"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("the choices are %+v, want %+v", got, want)
	}
}

// A new search keeps the order and the rows per page and begins on its first page.
func TestListSearchBox(t *testing.T) {
	query := listQuery{Search: "a", Sort: "name", Descending: true, Page: 2, PerPage: 50}
	got := fruitList.show(query, fruits).Search
	want := Search{
		Path: "/fruit", Name: "q", MaxLength: 64, Label: "Find a fruit", Value: "a",
		Kept: []HiddenField{{Name: "sort", Value: "name"}, {Name: "desc", Value: "1"}, {Name: "per", Value: "50"}},
	}
	if got.Path != want.Path || got.Name != want.Name || got.MaxLength != want.MaxLength || got.Label != want.Label ||
		got.Value != want.Value || !slices.Equal(got.Kept, want.Kept) {
		t.Errorf("the search box is %+v, want %+v", got, want)
	}
}

// What a list always carries is in every address of its own and in its search box.
func TestListCarriesWhatItAlwaysDoes(t *testing.T) {
	closedFruit := fruitList
	closedFruit.Always = []HiddenField{{Name: "closed", Value: "1"}}
	shown := closedFruit.show(listQuery{Search: "a", Page: 1, PerPage: 2}, fruits)

	addresses := []string{shown.Paging.Next}
	for _, column := range shown.Columns {
		if column.SortPath != "" {
			addresses = append(addresses, column.SortPath)
		}
	}
	for _, choice := range shown.Paging.PerPage {
		addresses = append(addresses, choice.Path)
	}
	for _, address := range addresses {
		if !strings.HasPrefix(address, "/fruit?closed=1&") {
			t.Errorf("the address %q does not carry closed=1", address)
		}
	}
	if want := []HiddenField{{Name: "closed", Value: "1"}, {Name: "per", Value: "2"}}; !slices.Equal(shown.Search.Kept, want) {
		t.Errorf("the search box keeps %+v, want %+v", shown.Search.Kept, want)
	}
	if plain := fruitList.show(listQuery{Page: 1, PerPage: 20}, fruits); len(plain.Search.Kept) != 0 {
		t.Errorf("a list that always carries nothing keeps %+v in its search box", plain.Search.Kept)
	}
}

func TestListSortsStatusCellsByTheirStatus(t *testing.T) {
	statuses := list[Status]{
		SearchIn: func(Status) string { return "" },
		Columns:  []listColumn[Status]{{Key: "status", Title: "Status", Cell: func(status Status) Cell { return Cell{Status: status} }}},
	}
	shown := statuses.show(listQuery{Sort: "status", Page: 1, PerPage: 20}, []Status{Suspended, Active, Suspended, Active})
	if want := []Status{Active, Active, Suspended, Suspended}; !slices.Equal(shown.Items, want) {
		t.Errorf("sorted by status: %v, want %v", shown.Items, want)
	}
}

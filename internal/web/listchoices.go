package web

import (
	"net/http"
	"slices"
)

// This file holds the choices above a list that each travel under a name of their own in its
// address, such as "Most processor first" or "Every reseller". A value the page does not offer is
// no page, unlike a value of the list view's own, which counts as not given.

// offered is one value of a fixed choice: the word it travels under, its label, and what it means
// to the page, such as an order.
type offered[Meaning any] struct {
	param   string
	label   string
	meaning Meaning
}

// choiceAsked reads a fixed choice from the address: without it the first value; a value outside
// the list, or a second value, is no page.
func choiceAsked[Meaning any](r *http.Request, name string, values []offered[Meaning]) (chosen offered[Meaning], isPage bool) {
	asked, isAsked := r.URL.Query()[name]
	if !isAsked {
		return values[0], true
	}
	if len(asked) != 1 {
		return offered[Meaning]{}, false
	}
	return offeredNamed(values, asked[0])
}

// offeredNamed is the value of a fixed choice that travels under param.
func offeredNamed[Meaning any](values []offered[Meaning], param string) (offered[Meaning], bool) {
	position := slices.IndexFunc(values, func(value offered[Meaning]) bool { return value.param == param })
	if position < 0 {
		return offered[Meaning]{}, false
	}
	return values[position], true
}

// choiceFilter is the button of a fixed choice; addressOf is the list's address with a value.
func choiceFilter[Meaning any](id, name string, values []offered[Meaning], current string, addressOf func(param string) string) Filter {
	filter := Filter{ID: id, Name: name}
	for _, value := range values {
		filter.Choices = append(filter.Choices, Choice{Label: value.label, Path: addressOf(value.param), IsCurrent: value.param == current})
		if value.param == current {
			filter.Label = value.label
		}
	}
	return filter
}

// narrowingAsked reads the name a list is narrowed to: without it none; a name outside names, or a
// second value, is no page.
func narrowingAsked(r *http.Request, param string, names []string) (name string, isPage bool) {
	asked, isAsked := r.URL.Query()[param]
	if !isAsked {
		return "", true
	}
	if len(asked) != 1 || !slices.Contains(names, asked[0]) {
		return "", false
	}
	return asked[0], true
}

// nameFilter is the button that narrows a list to one of names, its first choice every, such as
// "Every user"; addressOf is the list's address with a name, or with none for "".
func nameFilter(id, name, every string, names []string, current string, addressOf func(name string) string) Filter {
	filter := Filter{ID: id, Name: name, Label: every, Choices: []Choice{{Label: every, Path: addressOf(""), IsCurrent: current == ""}}}
	if current != "" {
		filter.Label = current
	}
	for _, each := range names {
		filter.Choices = append(filter.Choices, Choice{Label: each, Path: addressOf(each), IsCurrent: each == current})
	}
	return filter
}

// occurringNames are the names of the items, each once, in order.
func occurringNames[Item any](items []Item, nameOf func(Item) string) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, nameOf(item))
	}
	slices.Sort(names)
	return slices.Compact(names)
}

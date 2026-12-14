package web

import (
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// This file holds the Appearance entry of the user menu: it turns the account's appearance
// around, light to dark or dark to light, and comes back to the page it was used on.

const (
	appearancePath = "/appearance"
	// fieldReturnTo is the field in which the entry names the page to come back to.
	fieldReturnTo = "return_to"
)

func (site *site) turnAppearance(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	turned := !prefersDark(r)
	if err := site.callAPI(r, http.MethodPatch, "/api/v1/account", api.AccountChangeOwn{PrefersDark: &turned}, nil); err != nil {
		fail(w, err)
		return
	}
	back := r.PostFormValue(fieldReturnTo)
	if !isPanelPath(back) {
		back = "/"
	}
	sendOnWithNotice(w, r, back, noticeAppearanceChanged)
}

// returnPath is the page a request shows, for the Appearance entry to come back to. A page shown
// in answer to a POST has no address of its own to come back to; the way from there leads to
// "/", which sends on to the account's home page.
func returnPath(r *http.Request) string {
	if r.Method != http.MethodGet {
		return "/"
	}
	return r.URL.Path
}

// isPanelPath says whether a text is a path inside the panel, made of nothing but the characters
// the panel's own addresses have. The browser is sent there, and the text comes from a form
// field anybody can fill in: "//host" and "/\host" would lead to another site, and a path with
// a "?" could bring a query of its own.
func isPanelPath(path string) bool {
	if !strings.HasPrefix(path, "/") || strings.Contains(path, "//") {
		return false
	}
	return !strings.ContainsFunc(path, func(character rune) bool {
		switch {
		case character >= 'a' && character <= 'z', character >= 'A' && character <= 'Z', character >= '0' && character <= '9':
			return false
		}
		return character != '/' && character != '-' && character != '_'
	})
}

package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// This file holds the Comments card of an account's page and of the page that says an account
// was created: one text about the account, kept by whoever may modify it there. The account's
// owner never sees it.

func (pages accountPages) commentsPath(username string) string {
	return pages.accountPath(username) + "/comments"
}

// commentsForm builds the form of the Comments card; comment is what its box holds.
func (pages accountPages) commentsForm(username, comment string) Form {
	return Form{
		Action: pages.commentsPath(username),
		Submit: "Save comments",
		Fields: []Field{{
			Kind: Textarea, Name: accounts.FieldComment, Label: "Comments on " + username, Value: comment,
			Help: "Not required. The account's owner cannot read them.",
		}},
	}
}

func (pages accountPages) saveComments(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	username := r.PathValue("username")
	typed := r.PostFormValue(accounts.FieldComment)
	// These pages are about one role, so the API keeps no comment on a user at the address of a reseller.
	err := pages.site.callAPI(r, http.MethodPut, pages.apiPath(username, "comment"), api.Comment{Comment: typed}, nil)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			comments := pages.commentsForm(username, typed).withError(fieldError)
			pages.showAccountWith(w, r, actor, statusRefusedForm, comments)
		}
		return
	}
	sendOnWithNotice(w, r, pages.accountPath(username), noticeCommentsSaved)
}

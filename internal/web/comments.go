package web

import (
	"net/http"

	"serverpanel/internal/accounts"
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
	// These pages are about one role, so the address of a reseller keeps no comment on a user.
	account, found := pages.accountInPath(w, r, actor)
	if !found {
		return
	}
	typed := r.PostFormValue(accounts.FieldComment)
	err := pages.site.accounts.SetComment(r.Context(), actor, pages.level, account.Username, typed)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			comments := pages.commentsForm(account.Username, typed).withError(fieldError)
			pages.showAccountWith(w, r, actor, statusRefusedForm, account, comments)
		}
		return
	}
	sendOnWithNotice(w, r, pages.accountPath(account.Username), noticeCommentsSaved)
}

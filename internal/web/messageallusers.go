package web

import (
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/messages"
)

// This file holds "Message all users" of Reseller level: one message to every user the
// signed-in account created.

var messageAllUsersPage = Link{Name: "Message all users", Path: "/reseller/message-all-users"}

func (site *site) messageAllUsersForm(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	site.showMessageAllUsers(w, r, actor, http.StatusOK, messages.Draft{}, nil)
}

// showMessageAllUsers shows the form. After a refused request, typed holds what was written
// and fieldError what was wrong with it.
func (site *site) showMessageAllUsers(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, typed messages.Draft, fieldError *accounts.FieldError) {
	form := messageForm(messageAllUsersPage.Path, "All users", typed, ResellerLevel.Path)
	if fieldError != nil {
		form = form.withError(fieldError)
	}
	showInFrame(w, r, status, actor, accounts.LevelReseller, "one-form", Page{
		Title:      messageAllUsersPage.Name,
		Breadcrumb: []Link{ResellerLevel},
		Content:    form,
	})
}

func (site *site) messageAllUsers(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	typed := readDraft(r)
	users, err := site.accounts.Accounts(r.Context(), actor, accounts.LevelReseller, accounts.RoleUser)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	var usernames []string
	for _, user := range users {
		// An account that is not finished cannot be written to, and one such user must not
		// keep the message from all the others.
		if !user.NotFinished {
			usernames = append(usernames, user.Username)
		}
	}
	err = site.messages.Send(r.Context(), actor, accounts.LevelReseller, usernames, typed)
	if err != nil {
		if fieldError, status := refusedDraft(w, err); fieldError != nil {
			site.showMessageAllUsers(w, r, actor, status, typed, fieldError)
		}
		return
	}
	sendOnWithNotice(w, r, ResellerLevel.Path, noticeMessageSent)
}

package web

import (
	"net/http"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
)

// accountPages is the pages about the accounts of one role at one level: the list with its
// suspend and delete buttons and, where the level has them, the create form, the page of one
// account and its Modify page. Admin level and Reseller level share the handlers; what differs
// between them is written down in a value of this type, in admin.go and reseller.go.
//
// The handlers are in the files accountlist.go, createaccount.go, oneaccount.go,
// modifyaccount.go, sendmessage.go and welcomemessage.go.
type accountPages struct {
	site  *site
	level accounts.Level
	role  accounts.Role // of the accounts on these pages
	noun  string        // what one of them is called: "Reseller"

	list            Link // the list; the suspend and delete routes and the account pages are below its path
	listDescription string
	searchLabel     string                           // what the list's empty search box says: "Find a reseller"
	columns         []listColumn[api.ManagedAccount] // the columns between the name and the status: emailColumn and the others
	listLinks       []Link                           // other pages, linked after the buttons above the list

	create            Link // the create form; no Path: these accounts are not created here
	createDescription string
	// createIsUnderList says that the create form is reached by a button above the list and leads
	// back to the list. Otherwise it is reached from the home page and answers with a page of
	// what was created.
	createIsUnderList bool

	hasAccountPages bool // every account has a page of its own, and a Modify page
}

// addRoutes registers the pages. With a list at /admin/resellers they are:
//
//	GET  /admin/resellers                     the list
//	POST /admin/resellers/suspend             suspend or unsuspend the ticked rows
//	POST /admin/resellers/delete              delete the ticked rows
//	POST /admin/resellers/message             the form of a message to the ticked rows
//	POST /admin/resellers/message/send        send that message
//	GET  /admin/resellers/{username}          one account
//	GET  /admin/resellers/{username}/modify   its Modify page
//	POST /admin/resellers/{username}/modify   either form of the Modify page
//	POST /admin/resellers/{username}/sign-in-as   go on as that account
//	POST /admin/resellers/{username}/comments     save the comment on that account
//
// and the create form at its own path, with GET and POST, together with the welcome message
// of the accounts it creates:
//
//	GET  /admin/resellers/welcome-message         the page that edits it
//	POST /admin/resellers/welcome-message         save it
//	POST /admin/resellers/welcome-message/reset   go back to the default
func (pages accountPages) addRoutes(mux *http.ServeMux) {
	at := func(handler levelHandler) http.Handler {
		return pages.site.at(pages.level, handler)
	}
	// The pages that call the API write no Activity of their own: the API does.
	through := func(handler levelHandler) http.Handler {
		return pages.site.through(pages.level, handler)
	}
	mux.Handle("GET "+pages.list.Path, through(pages.showList))
	mux.Handle("POST "+pages.suspendPath(), through(pages.suspend))
	mux.Handle("POST "+pages.deletePath(), through(pages.delete))
	mux.Handle("POST "+pages.messagePath(), at(pages.writeMessage))
	mux.Handle("POST "+pages.sendMessagePath(), at(pages.sendMessage))
	if pages.create.Path != "" {
		mux.Handle("GET "+pages.create.Path, through(pages.createForm))
		mux.Handle("POST "+pages.create.Path, through(pages.createAccount))
		mux.Handle("GET "+pages.welcomePath(), through(pages.welcomeForm))
		mux.Handle("POST "+pages.welcomePath(), through(pages.saveWelcome))
		mux.Handle("POST "+pages.resetWelcomePath(), through(pages.resetWelcome))
	}
	// Nobody signs in as an admin.
	if pages.role != accounts.RoleAdmin {
		mux.Handle("POST "+pages.signInAsPath("{username}"), through(pages.signInAs))
	}
	if pages.hasAccountPages {
		mux.Handle("GET "+pages.accountPath("{username}"), through(pages.showAccount))
		mux.Handle("GET "+pages.modifyPath("{username}"), through(pages.modifyForm))
		mux.Handle("POST "+pages.modifyPath("{username}"), through(pages.modify))
		mux.Handle("POST "+pages.commentsPath("{username}"), through(pages.saveComments))
	}
}

func (pages accountPages) suspendPath() string {
	return pages.list.Path + "/suspend"
}

func (pages accountPages) deletePath() string {
	return pages.list.Path + "/delete"
}

func (pages accountPages) accountPath(username string) string {
	return pages.list.Path + "/" + username
}

func (pages accountPages) modifyPath(username string) string {
	return pages.accountPath(username) + "/modify"
}

// home is the level's home page, the first step of every breadcrumb.
func (pages accountPages) home() Link {
	return levelLink(pages.level)
}

// apiPath is the address of these accounts in the API, or with a username of one of them.
func (pages accountPages) apiPath(username ...string) string {
	path := "/api/v1/" + string(pages.level) + "/" + string(pages.role) + "s"
	for _, name := range username {
		path += "/" + url.PathEscape(name)
	}
	return path
}

// asTarget is an account of the API as the rules of accounts.May read it.
func asTarget(account api.ManagedAccount) accounts.Account {
	return accounts.Account{Username: account.Username, Role: accounts.Role(account.Role), Creator: account.Creator}
}

func statusOf(account api.ManagedAccount) Status {
	switch {
	case account.NotFinished:
		return NotFinished
	case account.Suspended && account.SuspendedForBandwidth:
		return SuspendedForBandwidth
	case account.Suspended:
		return Suspended
	}
	return Active
}

// handSetLimits stands where the name of a package would, for an account whose limits were set
// by hand, and for an admin.
const handSetLimits = "Custom"

func packageText(packageName string) string {
	if packageName == "" {
		return handSetLimits
	}
	return packageName
}

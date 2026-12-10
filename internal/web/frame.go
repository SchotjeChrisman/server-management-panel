package web

import (
	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

// Link is a name that leads to a page of the panel.
type Link struct {
	Name string
	Path string
}

// The three levels, each with its home page.
var (
	AdminLevel    = Link{Name: "Admin level", Path: "/admin"}
	ResellerLevel = Link{Name: "Reseller level", Path: "/reseller"}
	UserLevel     = Link{Name: "User level", Path: "/user"}
)

// Page is the data of a page inside the frame: the top bar, then the white
// page with breadcrumb, title, description and buttons, then the content.
type Page struct {
	Title       string
	Description string // one line under the title; empty: none

	Username string // the signed-in account, shown on the user menu
	Levels   []Link // the levels that account has, highest first
	Level    Link   // the level this page belongs to, marked in the top bar

	Breadcrumb []Link // the pages above this one, the level's home first; empty on a home page
	Actions    []Link // buttons beside the title; the first is drawn as the main one
	Message    Alert  // outcome of the last action, shown in the corner; no Title: none

	Content any // what the page's own "content" template reads
}

// SignIn is the data of the page "sign-in".
type SignIn struct {
	Username string // as typed, shown again after a failed attempt
	Error    string // why signing in failed; empty on the first visit
}

// Form builds the sign-in form. It posts the fields "username" and "password",
// under the names the account service has for them.
func (page SignIn) Form() Form {
	return Form{
		Action: "/sign-in",
		Error:  page.Error,
		Submit: "Sign in",
		Fields: []Field{
			{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: page.Username, Required: true, Autocomplete: "username"},
			{Kind: Password, Name: accounts.FieldPassword, Label: "Password", Required: true, Autocomplete: "current-password"},
		},
	}
}

// FirstRun is the data of the page "first-run", where the first admin is
// created. Each value is shown again as typed; each error is shown under its
// field. The passwords are never shown again.
type FirstRun struct {
	SetupCodePath string // the file on the server that holds the setup code

	Username  string
	Email     string
	SetupCode string

	UsernameError       string
	EmailError          string
	PasswordError       string
	PasswordRepeatError string
	SetupCodeError      string
	Error               string // a failure that belongs to no single field
}

// What stands under a username field and a password field, wherever an account is made or a
// password is set.
const (
	usernameHelp = "4 to 8 lower-case letters or digits, a letter first."
	passwordHelp = "At least 12 characters."
)

// fieldPasswordRepeat is the second password box of first run. Only the page
// compares it: the account service takes one password for a new account.
const fieldPasswordRepeat = "password_repeat"

// Form builds the first-run form. It posts the fields "username", "email",
// "password", "password_repeat" and "setup_code".
func (page FirstRun) Form() Form {
	return Form{
		Action: "/first-run",
		Error:  page.Error,
		Submit: "Create account",
		Fields: []Field{
			{
				Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: page.Username, Required: true,
				Help:  usernameHelp,
				Error: page.UsernameError, Autocomplete: "username",
			},
			{
				Kind: Text, Name: accounts.FieldEmail, Label: "E-mail", Value: page.Email, Required: true,
				Error: page.EmailError, Autocomplete: "email",
			},
			{
				Kind: Password, Name: accounts.FieldPassword, Label: "Password", Required: true,
				Help:  passwordHelp,
				Error: page.PasswordError, Autocomplete: "new-password",
			},
			{
				Kind: Password, Name: fieldPasswordRepeat, Label: "Repeat password", Required: true,
				Error: page.PasswordRepeatError, Autocomplete: "new-password",
			},
			{
				Kind: Text, Name: signin.FieldSetupCode, Label: "Setup code", Value: page.SetupCode, Required: true,
				Help:  "The code in the file " + page.SetupCodePath + " on the server.",
				Error: page.SetupCodeError, Autocomplete: "off",
			},
		},
	}
}

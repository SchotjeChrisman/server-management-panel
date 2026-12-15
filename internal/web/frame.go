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
	TitleLabel  Status // a label beside the title, such as Open on a ticket; empty: none
	Description string // one line under the title; empty: none

	Username string // the signed-in account, shown on the level switch and the user menu
	Initials string // of Username, in the round mark of the level switch
	// ActingFor is who works in the session when somebody signed in as the account, shown
	// beside the username as "hostco (by chris)"; empty: the account itself.
	ActingFor string
	Levels    []Link // the levels that account has, highest first, in the level switch's menu
	Level     Link   // the level this page belongs to, named on the level switch
	// Sidebar is the level's dashboard and pages, under the level switch.
	Sidebar Sidebar
	// Searched is the text in the top bar's search box: what the search page looked for; empty
	// on every other page.
	Searched string
	// PrefersDark says that the account chose the dark appearance.
	PrefersDark bool
	// ReturnPath is where the user menu's Appearance entry comes back to: this page.
	ReturnPath string
	// Waiting says how many messages and tickets wait for the account, such as "3 messages
	// waiting", and MessagesPath is the account's Message system, where it leads. No
	// MessagesPath: the top bar shows no count.
	Waiting      string
	WaitingCount int
	MessagesPath string
	// Bell is an admin's bell with the open alerts; nil: the account has none.
	Bell *AlertsBell

	Breadcrumb []Link // the pages above this one, the level's home first; empty on a home page
	// Choice is a list with a button beside the title, such as the domain the pages of User
	// level work on; no Path: none.
	Choice  ChoiceForm
	Actions []Link // buttons beside the title; the first is drawn as the main one
	Posts   []Link // buttons after those that change something: each posts to its path
	// PostFields are sent along with each of Posts, such as the number of what it changes.
	PostFields []HiddenField
	// DangerPost is a last button, drawn in red, that posts to its path and ends something
	// for good, such as Stop on a job that runs; no Path: none.
	DangerPost Link
	Message    Alert // outcome of the last action, shown in the corner; no Title: none
	// Notes are said above the content and hold for the whole page, such as why it can change
	// nothing now; empty: none.
	Notes []Alert

	// Dialogs are the confirm dialogs the page's buttons and row menus open, which stay closed
	// until one does.
	Dialogs []ConfirmDialog

	Content any // what the page's own "content" template reads
}

// ChoiceForm is a list to choose from with its button. It is sent with GET to Path, where what
// was chosen arrives under the name of the list.
type ChoiceForm struct {
	Path string
	// Select is a Field of the kind Select; its Label is read to screen readers.
	Select Field
	Submit string
}

// SignIn is the data of the page "sign-in".
type SignIn struct {
	Username     string // as typed, shown again after a failed attempt
	KeepSignedIn bool   // as ticked
	Error        string // why signing in failed; empty on the first visit
	// CanRecoverPassword says whether "Forgot your password?" is there.
	CanRecoverPassword bool
	// Notice is what the address asks the page to say, such as that a new password was saved.
	Notice Alert
}

// The tick boxes of the sign-in pages.
const (
	fieldKeepSignedIn = "keep_signed_in"
	fieldTrustDevice  = "trust_device"
)

// Form builds the sign-in form. It posts the fields "username" and "password",
// under the names the account service has for them, and the tick "keep_signed_in".
func (page SignIn) Form() Form {
	return Form{
		Action: signInPath,
		Error:  page.Error,
		Submit: "Sign in",
		Fields: []Field{
			{Kind: Text, Name: accounts.FieldUsername, Label: "Username", Value: page.Username, Required: true, Autocomplete: "username"},
			{Kind: Password, Name: accounts.FieldPassword, Label: "Password", Required: true, Autocomplete: "current-password"},
			{Kind: Checkbox, Name: fieldKeepSignedIn, Label: "Keep me signed in on this device", Checked: page.KeepSignedIn},
		},
	}
}

// SecondStep is the data of the pages "sign-in-code" and "sign-in-recovery-code": the second
// step of a sign-in. What was typed is not shown again: a code works once.
type SecondStep struct {
	Error string // why the step failed; empty on the first visit
}

// CodeForm builds the form of the code step. It posts the field "code" and the tick
// "trust_device".
func (page SecondStep) CodeForm() Form {
	return Form{
		Action: signInCodePath,
		Error:  page.Error,
		Submit: "Verify",
		Fields: []Field{
			{Kind: Text, Name: signin.FieldCode, Label: "Code", Required: true, Autocomplete: "one-time-code"},
			{Kind: Checkbox, Name: fieldTrustDevice, Label: "Trust this device for 30 days"},
		},
	}
}

// fieldRecoveryCode is the one field of the recovery-code step.
const fieldRecoveryCode = "recovery_code"

// RecoveryCodeForm builds the form of the recovery-code step. It posts the field "recovery_code".
func (page SecondStep) RecoveryCodeForm() Form {
	return Form{
		Action: signInRecoveryCodePath,
		Error:  page.Error,
		Submit: "Verify",
		Fields: []Field{
			{Kind: Text, Name: fieldRecoveryCode, Label: "Recovery code", Required: true, Autocomplete: "off"},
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

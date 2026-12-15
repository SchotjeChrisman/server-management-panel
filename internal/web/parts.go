package web

import (
	"slices"

	"serverpanel/internal/certrules"
	"serverpanel/internal/charts"
)

// This file holds the data each part takes. A page hands one of these values
// to the template of the same name, for example {{template "form" .Content}}.

// The kinds of a Field.
const (
	Text       = "text"
	Password   = "password"
	Textarea   = "textarea"
	Select     = "select"
	Checkbox   = "checkbox"
	Checkboxes = "checkboxes"
	// Switch is a tick drawn as a switch: something that is on or off.
	Switch = "switch"
	// Radios are round buttons of which exactly one is chosen, each with a line under it.
	Radios = "radios"
	// Date is a box the browser offers a calendar for; it posts the day as 2006-01-02.
	Date = "date"
	// Sentence is a line of running text with its controls inside it, such as "Blacklist IPs
	// after [10] failed sign-in attempts".
	Sentence = "sentence"
)

// Form is the data of the template "form": fields in one to three columns,
// then the submit button. It is always sent with POST.
type Form struct {
	Action  string // the path the form is posted to
	Columns int    // fields beside each other: 1, 2 or 3; 5 is a grid of five parts whose fields take Span of them; 9 is the same in one row of nine parts, with the submit button as the last part, for the short form above the rows of a domain; 0 means 1
	// IsCode says the form's text boxes hold code, in letters of one width, and are as wide as the
	// page.
	IsCode bool
	Fields []Field
	Error  string // a failure that belongs to no single field; empty: none
	Submit string // the text on the submit button
	// OtherSubmits are further buttons that post the same fields, each to its own path.
	OtherSubmits []Link
	// LinkSubmits are buttons drawn as links that post to their own path whatever the fields
	// hold: the browser does not check the fields first, since what they do needs none of them.
	LinkSubmits []Link
	// DangerOpens are buttons drawn as red links that open the page's confirm dialog with the id
	// in Path, in place of posting the fields: what they do cannot be undone.
	DangerOpens []Link
	// Reset is the text on a button that puts the fields back as the page was loaded and sends
	// nothing; empty: no such button.
	Reset      string
	CancelPath string // where the Cancel link leads; empty: no Cancel link
	Links      []Link // other pages, as plain links after the buttons
	// Hidden are values the form sends along without showing them. A name may come more than
	// once, as the ticked rows of a list do.
	Hidden []HiddenField
}

// ErrorAlert turns the form's own error into the alert shown above its fields.
func (form Form) ErrorAlert() Alert {
	return Alert{Kind: Failure, Title: form.Error}
}

// Field is the data of the template "field": one group of a form. Name must
// be unique on the page, because the label finds its control by it.
type Field struct {
	Kind  string // Text, Password, Date, Textarea, Select, Checkbox, Checkboxes, Switch, Radios or Sentence
	Name  string // the name the value is posted under; for Checkboxes only the group's id; a Sentence has none
	Label string // inside a Sentence: the words before the control

	Value   string   // what was typed or chosen; a Password is never shown again, nor a private key (ShownValue)
	Options []Option // Select and Radios: the choices
	Checked bool     // Checkbox and Switch: ticked; a ticked box posts Name=on
	Ticks   []Tick   // Checkboxes: the tick boxes
	// Inputs are the controls of a Sentence, each a Text or a Select with the words before it
	// as its Label and the words behind it as its After.
	Inputs []Field
	After  string // inside a Sentence, and for a Text: the words behind the control
	// Before is, for a Text, fixed text in front of the control in letters of one width, such as
	// the prefix of a database name, which the box does not take; empty: none.
	Before string

	// Placeholder is what an empty Text box says it takes, such as "example.org"; empty: nothing.
	Placeholder string
	// HidesLabel leaves the label of a Text or Select to screen readers: the box stands in a
	// row of boxes that say themselves what they take.
	HidesLabel   bool
	Help         string // helper text under the control; empty: none
	Error        string // shown under the control in place of Help; empty: none
	Required     bool
	Numeric      bool   // Text: holds a whole number, so a phone shows its number keys
	Disabled     bool   // Text and Checkbox: shown and not changed; the browser posts nothing for it
	Rows         int    // Textarea: the lines it shows before it scrolls; 0 means 4
	Wide         bool   // spans all columns of the form
	Span         int    // in a form of 5 Columns: how many of them the field takes; 0 means 1
	IsCode       bool   // the box shows letters of one width
	Autocomplete string // the autocomplete hint for browsers and password managers; empty: none
	Autofocus    bool   // Text: has the focus when its page or its dialog opens
	// IsFileText marks a Textarea that holds the text of a file, which is shown whole even with a
	// private key in it: a part left out would be lost at the file's next save.
	IsFileText bool
}

// ShownValue is the Value as the page shows it: nothing when it holds a private key, so that a
// key typed or pasted into any field of any form is not shown again.
func (field Field) ShownValue() string {
	if !field.IsFileText && certrules.HoldsPrivateKey(field.Value) {
		return ""
	}
	return field.Value
}

// Option is one choice of a Select or Radios field.
type Option struct {
	Value string
	Label string
	Help  string // Radios: the line under the choice; empty: none
}

// Tick is one tick box of a Checkboxes field. A ticked box posts Name=on.
type Tick struct {
	Name    string
	Label   string
	Checked bool
}

// Status is the state of an account, of a switch, of a ticket or of an API token, the priority
// of a ticket, how an entry of the Activity log ended or how far one of its steps is, who may
// use an IP address, the kind of a domain pointer and where it leads, whose page a site shows
// on an error, what a version of PHP is used for, the access of an FTP account, a database the
// database server lacks, or whether a backup storage is reachable, drawn as a coloured label.
type Status string

const (
	Active      Status = "Active"
	Suspended   Status = "Suspended"
	NotFinished Status = "Not finished"
	On          Status = "On"
	Off         Status = "Off"
	Open        Status = "Open"
	Closed      Status = "Closed"
	Low         Status = "Low"
	Medium      Status = "Medium"
	High        Status = "High"
	Running     Status = "Running"
	Live        Status = "Live"
	Replaced    Status = "Replaced"
	Done        Status = "Done"
	Failed      Status = "Failed"
	Stopped     Status = "Stopped"
	Waiting     Status = "Waiting"
	NotDone     Status = "Not done"
	Expired     Status = "Expired"
	Server      Status = "Server"
	Free        Status = "Free"
	Shared      Status = "Shared"
	Owned       Status = "Owned"
	Alias       Status = "Alias"
	Redirecting Status = "Redirect"
	Yes         Status = "Yes"
	NoAddress   Status = "No address"
	YourPage    Status = "Your page"
	ServersPage Status = "Server's page"
	// DefaultForNewSites is the version of PHP a new site gets.
	DefaultForNewSites Status = "Default for new sites"
	// The folders an FTP account works in: the whole home or one folder of its own, a domain's
	// folder, or the domain's public_ftp.
	UserAccess   Status = "User"
	DomainAccess Status = "Domain"
	FTPAccess    Status = "FTP"
	// Missing is a database the database server does not have.
	Missing Status = "Missing"
	// What the last check of a backup storage found.
	Reachable     Status = "Reachable"
	NotReachable  Status = "Not reachable"
	NotCheckedYet Status = "Not checked yet"
	// Complete is a run of the server's backups whose every step ended well.
	Complete Status = "Complete"
	// SuspendedForBandwidth is an account the count of usage suspended until next month.
	SuspendedForBandwidth Status = "Suspended (bandwidth)"
	// NearItsLimits and Fine are the states of a user of Usage by user that is not kept out.
	NearItsLimits Status = "Near its limits"
	Fine          Status = "Fine"
	// Good and Failing are what a disk's own SMART figures say of its health.
	Good    Status = "Good"
	Failing Status = "Failing"
	// OffStoppedByHand is a service an admin stopped, which the panel does not start again.
	OffStoppedByHand Status = "Off, stopped by hand"
	// Watched is an address with failed sign-ins that no block holds.
	Watched Status = "Watched"
)

// TickedField is the name under which a table's ticked rows are posted: one
// value per ticked row, the row's Key.
const TickedField = "ticked"

// Table is the data of the template "table".
type Table struct {
	Label   string // what the table lists, for screen readers
	Form    string // id of the form the tick boxes belong to; empty: no tick column
	Columns []Column
	Rows    []Row
}

// HasRowMenus says whether any row has a menu, and so whether the table has a column for them.
func (table Table) HasRowMenus() bool {
	return slices.ContainsFunc(table.Rows, func(row Row) bool { return len(row.Menu.Items) > 0 })
}

// The two orders a table can be sorted in, as aria-sort names them.
const (
	Ascending  = "ascending"
	Descending = "descending"
)

// Column is one column title of a Table.
type Column struct {
	Title string
	// SortPath is where a click on the title leads: the same list sorted by this column, or
	// turned around when it is sorted by it already. Empty: the title is plain text.
	SortPath string
	Sorted   string // Ascending or Descending when the rows are in this column's order; else empty
	// IsWide marks the column of long text that takes the width left: its text wraps, and that
	// of the other columns does not, so a short figure never breaks over two lines.
	IsWide bool
}

// Row is one row of a Table.
type Row struct {
	Key string // what the row's tick box posts, such as the username
	// CannotBeTicked leaves the row of a table with tick boxes without one, such as a row that
	// leads up a level.
	CannotBeTicked bool
	// Label is what the tick box is called for screen readers after "Select"; empty: the Key.
	// A key that means nothing to a person, such as a record's number, needs one.
	Label  string
	Ticked bool
	Cells  []Cell  // in the order of the table's Columns
	Menu   RowMenu // what can be done with this row alone; no Items: no menu
}

// RowMenu is the data of the template "row-menu": the three dots at the end of a row and the
// entries they open.
type RowMenu struct {
	ID    string // unique on the page: the dots open the entries by it
	Label string // what the dots are called for screen readers, such as "Actions for hostco"
	Items []MenuItem
}

// MenuItem is one entry of a RowMenu. Set exactly one of Path, PostsTo and Opens.
type MenuItem struct {
	Label   string
	Path    string // a link to another page
	PostsTo string // posts to this path, with Field=Value when Field is set
	Field   string
	Value   string
	// Fields are posted along, for an entry whose route takes more than one value.
	Fields []HiddenField
	// Opens opens the confirm dialog with this id in place of a link or a post.
	Opens string
	// IsDanger says the entry posts something that cannot be undone, such as Delete. It is
	// drawn in red under a line.
	IsDanger bool
}

// Cell is one value in a table or a description list: a status label when
// Status is set, else a yellow label when IsWarning is set, else day blocks
// when Days has blocks, else links beside each other when Links is set, else a
// link when Path is set, else plain text.
type Cell struct {
	// Icon is the name of a Font Awesome icon in front of the value, such as "folder"; empty: none.
	Icon   string
	Text   string
	Path   string
	Status Status
	Links  []CellLink
	// IsCode says plain text is code, such as a command line: it is shown in letters of one width.
	IsCode bool
	// IsWarning shows the Text as a yellow label, for a figure that nears a limit.
	IsWarning bool
	// Days shows the day blocks of a check or a service; no Blocks: none.
	Days charts.DayBlocks
}

// CellLink is one of the links of a Cell that has several, such as "Edit" and "View" of a row.
// Set exactly one of Path and PostsTo.
type CellLink struct {
	Name string
	Path string
	// PostsTo is where a link that changes something posts Fields to.
	PostsTo string
	Fields  []HiddenField
	// IsOutside says the link leads out of the panel, to a site: it opens in a new tab.
	IsOutside bool
}

// Toolbar is the data of the template "toolbar": what stands above a table.
type Toolbar struct {
	Form    string // id of the table's form, the same as Table.Form
	Search  Search // the box that searches the list, before the buttons; no Path: none
	Filters []Filter
	// Select is a choice the buttons post along with the ticked rows, such as the reseller of
	// "Assign to": a Field of the kind Select whose Label is read to screen readers. No Name: none.
	Select  Field
	Buttons []ToolbarButton
	Links   []Link // other pages, as plain links after the buttons
	Paging  Paging // which rows are shown, at the end; no Count: none
}

// Search is the search box of a list. The browser sends it with GET to the list's own address,
// where what was typed arrives as "q".
type Search struct {
	Path      string // the list's own address
	Name      string // the name what was typed is sent under
	MaxLength int    // the most characters the box takes
	Label     string // what the empty box says, such as "Find a reseller"
	Value     string // what was searched for
	// Kept is the rest of the list's address that a new search keeps: the order and the rows
	// per page.
	Kept []HiddenField
}

// Filter is one choice above a list that narrows it to the rows with one value in a column:
// a button that opens the values, each a link to the list narrowed to it.
type Filter struct {
	ID      string // unique on the page: the button opens the values by it
	Name    string // the column it narrows by, such as "Started by"
	Label   string // what the button says: the name, with the value the list is narrowed to
	Choices []Choice
}

// HiddenField is a value a form sends along without showing it.
type HiddenField struct {
	Name  string
	Value string
}

// Paging is the end of a list's toolbar: which rows are shown, the pages before and after,
// and the choice of rows per page.
type Paging struct {
	Count    string // "1 - 20 of 318"
	Previous string // the address of the page before this one; empty on the first page
	Next     string // the address of the page after this one; empty on the last page
	PerPage  []Choice
}

// Choice is one of several addresses to choose from, one of which is the page shown now.
type Choice struct {
	Label     string
	Path      string
	IsCurrent bool
}

// ToolbarButton is one button of a Toolbar. Set exactly one of Path, PostsTo
// and Opens.
type ToolbarButton struct {
	Label   string
	Path    string // a link to another page, drawn as the main button
	PostsTo string // posts the ticked rows to this path
	Opens   string // opens the confirm dialog with this id, drawn in red
	// IsDanger says that PostsTo leads to something that cannot be undone: the button is drawn
	// in red, and the server asks before it does it.
	IsDanger bool
}

// ConfirmDialog is the data of the template "confirm-dialog": the question
// asked before the ticked rows are deleted.
type ConfirmDialog struct {
	ID      string // the id a ToolbarButton names in Opens
	Title   string
	Text    string
	Confirm string // the text on the red button
	Form    string // id of the table's form, the same as Table.Form
	PostsTo string // the path the ticked rows are posted to
	// Fields are what a dialog without a Form posts to PostsTo with a form of its own, such as
	// the one row a row menu's entry asks about.
	Fields []HiddenField
}

// The kinds of an Alert.
const (
	Success = "success"
	Warning = "warning"
	Failure = "danger"
)

// Alert is the data of the template "alert", a message inside the page, and
// of Page.Message, the message in the corner of the page.
type Alert struct {
	Kind  string // Success, Warning or Failure
	Title string
	Text  string // more words under the title; empty: none
	Link  Link   // where a message inside the page leads; no Path: nowhere
}

// Detail is one line of the template "description-list": a term and its value.
type Detail struct {
	Term  string
	Value Cell
	// HasBar says a bar under the value shows how much of something is used, BarPercent of it
	// from 0 to 100, as the figures of a home page draw it.
	HasBar     bool
	BarPercent int
}

// Home is the data of the template "home": groups of links, and beside them
// a panel with figures.
type Home struct {
	Groups     []LinkGroup
	PanelTitle string
	Figures    []Detail
}

// LinkGroup is one titled group of the pages of a level, in the sidebar and on a home page.
type LinkGroup struct {
	Title string
	Icon  string // the Font Awesome icon in front of the title in the sidebar, such as "globe"
	Links []Link
}

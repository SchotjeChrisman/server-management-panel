package web

// This file holds the data each part takes. A page hands one of these values
// to the template of the same name, for example {{template "form" .Content}}.

// The kinds of a Field.
const (
	Text       = "text"
	Password   = "password"
	Select     = "select"
	Checkboxes = "checkboxes"
)

// Form is the data of the template "form": fields in one to three columns,
// then the submit button. It is always sent with POST.
type Form struct {
	Action     string // the path the form is posted to
	Columns    int    // fields beside each other: 1, 2 or 3; 0 means 1
	Fields     []Field
	Error      string // a failure that belongs to no single field; empty: none
	Submit     string // the text on the submit button
	CancelPath string // where the Cancel link leads; empty: no Cancel link
}

// ErrorAlert turns the form's own error into the alert shown above its fields.
func (form Form) ErrorAlert() Alert {
	return Alert{Kind: Failure, Title: form.Error}
}

// Field is the data of the template "field": one group of a form. Name must
// be unique on the page, because the label finds its control by it.
type Field struct {
	Kind  string // Text, Password, Select or Checkboxes
	Name  string // the name the value is posted under; for Checkboxes only the group's id
	Label string

	Value   string   // what was typed or chosen; a Password is never shown again
	Options []Option // Select: the choices
	Ticks   []Tick   // Checkboxes: the tick boxes

	Help         string // helper text under the control; empty: none
	Error        string // shown under the control in place of Help; empty: none
	Required     bool
	Wide         bool   // spans all columns of the form
	Autocomplete string // the autocomplete hint for browsers and password managers; empty: none
}

// Option is one choice of a Select field.
type Option struct {
	Value string
	Label string
}

// Tick is one tick box of a Checkboxes field. A ticked box posts Name=on.
type Tick struct {
	Name    string
	Label   string
	Checked bool
}

// Status is the state of an account, drawn as a coloured label.
type Status string

const (
	Active      Status = "Active"
	Suspended   Status = "Suspended"
	NotFinished Status = "Not finished"
)

// TickedField is the name under which a table's ticked rows are posted: one
// value per ticked row, the row's Key.
const TickedField = "ticked"

// Table is the data of the template "table".
type Table struct {
	Label   string // what the table lists, for screen readers
	Form    string // id of the form the tick boxes belong to; empty: no tick column
	Columns []string
	Rows    []Row
}

// Row is one row of a Table.
type Row struct {
	Key    string // what the row's tick box posts, such as the username
	Ticked bool
	Cells  []Cell // in the order of the table's Columns
}

// Cell is one value in a table or a description list: a status label when
// Status is set, else a link when Path is set, else plain text.
type Cell struct {
	Text   string
	Path   string
	Status Status
}

// Toolbar is the data of the template "toolbar": the buttons above a table.
type Toolbar struct {
	Form    string // id of the table's form, the same as Table.Form
	Buttons []ToolbarButton
	Links   []Link // other pages, as plain links after the buttons
}

// ToolbarButton is one button of a Toolbar. Set exactly one of Path, PostsTo
// and Opens.
type ToolbarButton struct {
	Label   string
	Path    string // a link to another page, drawn as the main button
	PostsTo string // posts the ticked rows to this path
	Opens   string // opens the confirm dialog with this id, drawn in red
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
}

// Detail is one line of the template "description-list": a term and its value.
type Detail struct {
	Term  string
	Value Cell
}

// Home is the data of the template "home": groups of links, and beside them
// a panel with figures.
type Home struct {
	Groups     []LinkGroup
	PanelTitle string
	Figures    []Detail
}

// LinkGroup is one titled group of links on a home page.
type LinkGroup struct {
	Title string
	Links []Link
}

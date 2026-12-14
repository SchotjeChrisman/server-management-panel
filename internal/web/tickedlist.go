package web

import "serverpanel/internal/accounts"

// TickedList is the data of the page "ticked-list": a table whose rows can be ticked, the
// buttons that act on the ticked rows, and the question asked before they are deleted.
type TickedList struct {
	Toolbar Toolbar
	Table   Table
	Confirm ConfirmDialog
}

// PlainList is the data of the page "plain-list": a table without tick boxes and what stands
// above it.
type PlainList struct {
	Toolbar Toolbar
	Table   Table
}

// The ids that tie the tick boxes, the buttons and the dialog of a ticked list together.
const (
	tickedRowsForm = "ticked-rows"
	confirmDelete  = "confirm-delete"
)

// newTickedList puts a list page together: the table gets its tick column, and the toolbar gets,
// after its own buttons, the button that opens the question. question says what is asked, what
// its red button is called and where that button posts the ticked rows.
func newTickedList(table Table, toolbar Toolbar, question ConfirmDialog) TickedList {
	table.Form = tickedRowsForm
	question.ID = confirmDelete
	question.Form = tickedRowsForm
	toolbar.Form = tickedRowsForm
	toolbar.Buttons = append(toolbar.Buttons, ToolbarButton{Label: question.Confirm, Opens: confirmDelete})
	return TickedList{Toolbar: toolbar, Table: table, Confirm: question}
}

// refusalMessage is the message a list shows when the account service refused what was asked
// for its ticked rows.
func refusalMessage(fieldError *accounts.FieldError) Alert {
	return Alert{Kind: Failure, Title: fieldError.Message}
}

package web

import (
	"net/http"
	"strconv"
)

// This file holds the typed confirmation: the question a list asks before it deletes something
// for good. "Delete" posts the ticked rows; the list is shown again with the question open and
// the ticked names inside its form; its red button posts them once more with the word that was
// typed. Nothing is deleted without the right word.

// fieldConfirmation is the box the word is typed into.
const fieldConfirmation = "confirmation"

// TypedConfirm is the data of the template "typed-confirm-dialog".
type TypedConfirm struct {
	Title string
	Text  string // what goes, and that it cannot be undone
	// Word is what has to be typed: accounts.ConfirmationWord of the ticked names.
	Word    string
	Error   string   // why the word that was typed is not taken; empty: none was typed yet
	Confirm string   // the text on the red button
	PostsTo string   // the delete route
	Ticked  []string // the names the question is about, posted along
	// Kept are the other fields of the list's form, such as the folder a file list shows,
	// posted along.
	Kept     []HiddenField
	ListPath string // the list without the question, where Close and Cancel lead
}

// WordField is the box the word is typed into.
func (question TypedConfirm) WordField() Field {
	return Field{
		Kind: Text, Name: fieldConfirmation, Label: "Type " + question.Word + " to confirm",
		Error: question.Error, Required: true, Autocomplete: "off", Autofocus: true,
	}
}

// answeredBy says whether a delete request carries the right word. When it does not, the caller
// shows its list with the question it gets back, at that status: the question as it is for a
// request that only ticked rows, and with what was wrong for one that typed another word.
func (question TypedConfirm) answeredBy(r *http.Request) (isConfirmed bool, toAsk TypedConfirm, status int) {
	if !r.PostForm.Has(fieldConfirmation) {
		return false, question, http.StatusOK
	}
	if r.PostFormValue(fieldConfirmation) != question.Word {
		question.Error = "That is not " + question.Word + "."
		return false, question, statusRefusedForm
	}
	return true, question, http.StatusOK
}

// counted is a number with what it counts: "1 user", "5 users".
func counted(number int, noun string) string {
	if number == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(number) + " " + noun + "s"
}

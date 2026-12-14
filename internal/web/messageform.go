package web

import (
	"errors"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/api"
	"serverpanel/internal/messages"
)

// This file holds the form a message or a new ticket is written on. Send a message, Message
// all users, Contact server admin and Create a ticket all use it.

// fieldTo is the field that shows whom the message goes to. It is shown only: the browser
// posts nothing for it.
const fieldTo = "to"

var priorityOptions = []Option{
	{Value: string(messages.PriorityLow), Label: string(Low)},
	{Value: string(messages.PriorityMedium), Label: string(Medium)},
	{Value: string(messages.PriorityHigh), Label: string(High)},
}

// messageForm builds the form: to whom the message goes, its priority, its subject and its
// text. typed is what the fields hold.
func messageForm(action, to string, typed messages.Draft, cancelPath string) Form {
	priority := typed.Priority
	if priority == "" {
		priority = string(messages.PriorityMedium)
	}
	return Form{
		Action:     action,
		Columns:    2,
		Submit:     "Save",
		CancelPath: cancelPath,
		Fields: []Field{
			{Kind: Text, Name: fieldTo, Label: "To", Value: to, Disabled: true},
			{Kind: Select, Name: messages.FieldPriority, Label: "Priority", Value: priority, Options: priorityOptions},
			{Kind: Text, Name: messages.FieldSubject, Label: "Subject", Value: typed.Subject, Required: true, Wide: true, Autocomplete: "off"},
			{Kind: Textarea, Name: messages.FieldMessage, Label: "Message", Value: typed.Text, Required: true, Wide: true, Rows: 8},
		},
	}
}

// readDraft reads what such a form posted.
func readDraft(r *http.Request) messages.Draft {
	return messages.Draft{
		Priority: r.PostFormValue(messages.FieldPriority),
		Subject:  r.PostFormValue(messages.FieldSubject),
		Text:     r.PostFormValue(messages.FieldMessage),
	}
}

// messageBody is the body that sends what such a form posted to the accounts named.
func messageBody(usernames []string, typed messages.Draft) api.MessageToAccounts {
	return api.MessageToAccounts{To: usernames, Priority: typed.Priority, Subject: typed.Subject, Message: typed.Text}
}

// refusedDraft sorts the error of a message that was not sent, as errorForForm does. It
// returns what the form is to say when it is shown again and the status of that answer, or
// it answers the request itself and returns nil.
func refusedDraft(w http.ResponseWriter, err error) (fieldError *accounts.FieldError, status int) {
	if errors.Is(err, messages.ErrTooMany) {
		return &accounts.FieldError{Message: api.TooManyMessagesText}, http.StatusTooManyRequests
	}
	return errorForForm(w, err), statusRefusedForm
}

// The two fields of "E-mail a copy of all messages to", on the Message system and in the
// Ticket options card.
const fieldCopyEnabled = "copy_enabled"

func copyAddressFields(copyTo messages.CopyAddress, canSendMail bool) []Field {
	return []Field{
		{Kind: Checkbox, Name: fieldCopyEnabled, Label: "E-mail a copy of all messages to", Checked: copyTo.IsOn},
		{
			Kind: Text, Name: messages.FieldCopyAddress, Label: "E-mail address", Value: copyTo.Address, Autocomplete: "off",
			Help: mailHelp(copyTo.Address, canSendMail, "Kept for later: the server cannot send e-mail yet."),
		},
	}
}

func readCopyAddress(r *http.Request) messages.CopyAddress {
	return messages.CopyAddress{
		IsOn:    r.PostForm.Has(fieldCopyEnabled),
		Address: r.PostFormValue(messages.FieldCopyAddress),
	}
}

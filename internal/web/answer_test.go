package web

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"serverpanel/internal/accounts"
)

func TestErrorForForm(t *testing.T) {
	fieldError := &accounts.FieldError{Field: accounts.FieldUsername, Message: "This username is taken."}
	tests := []struct {
		name       string
		err        error
		wantInForm bool
		wantStatus int
	}{
		{"something to put right in the form", fieldError, true, http.StatusOK},
		{"the same, wrapped", fmt.Errorf("create: %w", fieldError), true, http.StatusOK},
		{"not allowed", accounts.ErrNotAllowed, false, http.StatusForbidden},
		{"a failure of the panel", errors.New("the database is gone"), false, http.StatusInternalServerError},
	}
	for _, test := range tests {
		answer := httptest.NewRecorder()
		inForm := errorForForm(answer, test.err)
		if (inForm != nil) != test.wantInForm {
			t.Errorf("%s: returned %v", test.name, inForm)
		}
		if answer.Code != test.wantStatus {
			t.Errorf("%s: status %d, want %d", test.name, answer.Code, test.wantStatus)
		}
		if test.wantInForm && answer.Body.Len() != 0 {
			t.Errorf("%s: an answer was written although the handler shows the form", test.name)
		}
		wantNone(t, answer.Body.String(), "the database is gone")
	}
}

func TestFormWithError(t *testing.T) {
	newForm := func() Form {
		return Form{Fields: []Field{{Name: accounts.FieldUsername}, {Name: accounts.FieldPassword}}}
	}

	atField := newForm().withError(&accounts.FieldError{Field: accounts.FieldPassword, Message: "Too short."})
	if atField.Fields[1].Error != "Too short." || atField.Fields[0].Error != "" || atField.Error != "" {
		t.Errorf("an error on a field of the form: %+v", atField)
	}
	for _, field := range []string{"", accounts.FieldEmail} {
		aboveFields := newForm().withError(&accounts.FieldError{Field: field, Message: "One admin must remain."})
		if aboveFields.Error != "One admin must remain." || aboveFields.Fields[0].Error != "" || aboveFields.Fields[1].Error != "" {
			t.Errorf("an error on the field %q, which the form does not have: %+v", field, aboveFields)
		}
	}
}

func TestFirstRunWithError(t *testing.T) {
	tests := []struct {
		field string
		got   func(page FirstRun) string
	}{
		{accounts.FieldUsername, func(page FirstRun) string { return page.UsernameError }},
		{accounts.FieldEmail, func(page FirstRun) string { return page.EmailError }},
		{accounts.FieldPassword, func(page FirstRun) string { return page.PasswordError }},
		{"setup_code", func(page FirstRun) string { return page.SetupCodeError }},
		{"", func(page FirstRun) string { return page.Error }},
		{accounts.FieldPackage, func(page FirstRun) string { return page.Error }},
	}
	for _, test := range tests {
		page := FirstRun{}.withError(&accounts.FieldError{Field: test.field, Message: "wrong"})
		if test.got(page) != "wrong" {
			t.Errorf("an error on %q landed elsewhere: %+v", test.field, page)
		}
	}
}

func TestShowPageThatDoesNotExist(t *testing.T) {
	answer := httptest.NewRecorder()
	showPage(answer, http.StatusOK, "no-such-page", nil)
	if answer.Code != http.StatusInternalServerError {
		t.Errorf("status %d, want 500", answer.Code)
	}
	wantAll(t, answer.Body.String(), "Something went wrong")
}

func TestProblemPages(t *testing.T) {
	refused := httptest.NewRecorder()
	refuse(refused)
	wantAll(t, refused.Body.String(), "Not allowed", `href="/"`)

	failed := httptest.NewRecorder()
	fail(failed, errors.New("the database is gone"))
	wantAll(t, failed.Body.String(), "Something went wrong", `href="/"`)
	wantNone(t, failed.Body.String(), "the database is gone")
}

func TestLimitTexts(t *testing.T) {
	unlimited, five := accounts.Limit{Unlimited: true}, accounts.Limit{Value: 5}
	tests := []struct{ got, want string }{
		{limitText(unlimited), "Unlimited"},
		{limitText(five), "5"},
		{limitText(accounts.Limit{}), "0"},
		{megabytesText(unlimited), "Unlimited"},
		{megabytesText(five), "5 MB"},
		{signedInAs(accounts.Account{Username: "boss"}), "Signed in as boss"},
		{signedInAs(accounts.Account{Username: "alice", PackageName: "Standard"}), "Signed in as alice · package Standard"},
	}
	for _, test := range tests {
		if test.got != test.want {
			t.Errorf("got %q, want %q", test.got, test.want)
		}
	}
}

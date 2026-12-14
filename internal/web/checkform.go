package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/checks"
	"serverpanel/internal/monitorrules"
)

// This file holds the form of a site check (047), as Add check and Edit check of the Admin level
// and of a user's domain show it, with "Test now" and the routes that pause and delete a check.

// checkScope is where the form works: the checks of the Admin level, or those of one domain.
type checkScope struct {
	owner checks.Owner
	level accounts.Level
	// checksPath is the address the scope's routes lie under, such as /admin/monitoring/checks.
	checksPath string
	// listPath is the page of the scope's checks, where Cancel and a delete lead.
	listPath   string
	breadcrumb []Link
	// doneFor is whom the Activity entry of a change is for.
	doneFor string
	// checkPath is the page a check is shown on.
	checkPath func(number int64) string
	// mayChange says whether a check may be changed here; mayStop whether it may be paused and
	// deleted, which an admin may do to a user's check as well.
	mayChange, mayStop func(check checks.Check) bool
}

func (scope checkScope) addPath() string { return scope.checksPath + "/add" }

func (scope checkScope) editPath(number int64) string {
	return scope.checksPath + "/" + strconv.FormatInt(number, 10) + "/edit"
}

func (scope checkScope) testPath() string { return scope.checksPath + "/test" }

func (scope checkScope) pausePath() string { return scope.checksPath + "/pause" }

func (scope checkScope) deletePath() string { return scope.checksPath + "/delete" }

// deleteDialog is the question asked before a check is deleted, from the edit form or a row menu.
func (scope checkScope) deleteDialog(check checks.Check) ConfirmDialog {
	number := strconv.FormatInt(check.Number, 10)
	return ConfirmDialog{
		ID:      "delete-check-" + number,
		Title:   "Delete check " + check.Name + "?",
		Text:    "The check stops, and its answer times, outages and uptime are deleted with it.",
		Confirm: "Delete",
		PostsTo: scope.deletePath(),
		Fields:  []HiddenField{{Name: paramCheck, Value: number}},
	}
}

// paramCheck names a check in the address of 093 and in the posts of the check routes; a new
// check's kind comes in paramKind, as the updates' filter names its kind.
const paramCheck = "check"

// kindLabels are the kinds as the Kind choice names them.
var kindLabels = map[monitorrules.Kind]string{
	monitorrules.KindWeb: "Web page", monitorrules.KindPort: "Port", monitorrules.KindPing: "Ping", monitorrules.KindDNS: "DNS record",
}

// kindAsked reads ?kind= of the form's page: a Web page without it; a kind the scope may not
// make, or more than one value, is no page.
func (scope checkScope) kindAsked(r *http.Request) (kind monitorrules.Kind, isKind bool) {
	asked, isAsked := r.URL.Query()[paramKind]
	if !isAsked {
		return monitorrules.KindWeb, true
	}
	return scope.kindOf(asked)
}

// kindPosted reads the kind the form posts along with its fields.
func (scope checkScope) kindPosted(r *http.Request) (kind monitorrules.Kind, isKind bool) {
	return scope.kindOf(r.PostForm[paramKind])
}

// kindOf is the one kind of the values, when the scope may make it.
func (scope checkScope) kindOf(values []string) (kind monitorrules.Kind, isKind bool) {
	if len(values) != 1 {
		return "", false
	}
	kind = monitorrules.Kind(values[0])
	return kind, kind.IsKnown() && (!scope.owner.IsUser() || kind == monitorrules.KindWeb)
}

// checkAsked returns the check a POST names in "check", when the scope may stop it and, with
// isChange, change it. Any other number refuses the request.
func (site *site) checkAsked(w http.ResponseWriter, r *http.Request, scope checkScope, isChange bool) (checks.Check, bool) {
	number, isNumber := parseNumber(r.FormValue(paramCheck))
	if !isNumber {
		refuse(w)
		return checks.Check{}, false
	}
	return site.checkNumbered(w, r, scope, number, isChange, refuse)
}

// checkNumbered returns the check with the number when the scope may stop it and, with isChange,
// change it; else it answers with refusal.
func (site *site) checkNumbered(w http.ResponseWriter, r *http.Request, scope checkScope, number int64, isChange bool, refusal func(http.ResponseWriter)) (checks.Check, bool) {
	check, err := site.checks.Numbered(r.Context(), number)
	if errors.Is(err, checks.ErrNoCheck) {
		refusal(w)
		return checks.Check{}, false
	}
	if err != nil {
		fail(w, err)
		return checks.Check{}, false
	}
	if !scope.mayStop(check) || (isChange && !scope.mayChange(check)) {
		refusal(w)
		return checks.Check{}, false
	}
	return check, true
}

// checkForm is one view of the form: of a new check of the kind, or of the check being edited.
type checkForm struct {
	scope checkScope
	kind  monitorrules.Kind
	// edited is the check being edited; no Number: a new one.
	edited checks.Check
	// typed is what was posted; nil: the form's first view.
	typed url.Values
	// notes stand above the form, such as the result of "Test now".
	notes []Alert
}

func (form checkForm) isEdit() bool { return form.edited.Number != 0 }

// show shows the form with the status, and an error under its field or above them.
func (site *site) showCheckForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, status int, form checkForm, fieldError *accounts.FieldError) {
	scope := form.scope
	typed := form.typed
	if typed == nil {
		typed = firstValues(form.edited, form.isEdit())
	}
	fields := checkFields(form.kind, typed, scope.owner.IsUser())
	view := Form{
		Action: scope.addPath(), Columns: 2, Fields: fields, Submit: "Save",
		OtherSubmits: []Link{{Name: "Test now", Path: scope.testPath()}},
		CancelPath:   scope.listPath,
		Hidden:       []HiddenField{{Name: paramKind, Value: string(form.kind)}},
	}
	page := Page{Title: "Add check", Breadcrumb: scope.breadcrumb, Notes: form.notes, Description: "Other kinds: an open port, a ping and a DNS record."}
	if scope.owner.IsUser() {
		page.Description = "The check asks a page of this site every minute or as often as chosen."
	} else if !form.isEdit() {
		page.Choice = kindChoice(scope.addPath(), form.kind)
	}
	if form.isEdit() {
		number := form.edited.Number
		view.Action = scope.editPath(number)
		view.Hidden = []HiddenField{{Name: paramCheck, Value: strconv.FormatInt(number, 10)}}
		dialog := scope.deleteDialog(form.edited)
		view.DangerOpens = []Link{{Name: "Delete", Path: dialog.ID}}
		page.Dialogs = []ConfirmDialog{dialog}
		view.CancelPath = scope.checkPath(number)
		page.Title, page.Description = "Edit check", form.edited.Name
	}
	if fieldError != nil {
		view = view.withError(fieldError)
	}
	page.Content = view
	showInFrame(w, r, status, actor, scope.level, "one-form", page)
}

// kindChoice is the Kind list beside the title of Add check, which loads the form for the kind
// chosen. Each kind's form posts its own fields only.
func kindChoice(addPath string, current monitorrules.Kind) ChoiceForm {
	choice := ChoiceForm{Path: addPath, Submit: "Choose", Select: Field{Kind: Select, Name: paramKind, Label: "Kind", Value: string(current)}}
	for _, kind := range monitorrules.Kinds {
		choice.Select.Options = append(choice.Select.Options, Option{Value: string(kind), Label: kindLabels[kind]})
	}
	return choice
}

// firstValues are what the form holds on its first view: a check's own values, or those a new
// check starts with.
func firstValues(check checks.Check, isEdit bool) url.Values {
	if !isEdit {
		return url.Values{
			checks.FieldEvery: {strconv.Itoa(monitorrules.DefaultEverySeconds)}, checks.FieldSeconds: {strconv.Itoa(monitorrules.DefaultTimeoutSeconds)},
			checks.FieldFailures: {strconv.Itoa(monitorrules.DefaultFailuresForDown)}, checks.FieldExpectedStatus: {strconv.Itoa(monitorrules.DefaultExpectedStatus)},
			checks.FieldRecordType: {monitorrules.RecordTypes[0]},
		}
	}
	values := url.Values{
		checks.FieldName: {check.Name}, checks.FieldEvery: {strconv.Itoa(check.Every)}, checks.FieldSeconds: {strconv.Itoa(check.Seconds)},
		checks.FieldFailures: {strconv.Itoa(check.FailuresForDown)},
	}
	switch check.Kind {
	case monitorrules.KindWeb:
		values.Set(checks.FieldAddress, check.Address.String())
		values.Set(checks.FieldExpectedStatus, strconv.Itoa(check.ExpectedStatus))
		values.Set(checks.FieldPageText, check.PageText)
		if check.WarnsOfCertificate {
			values.Set(checks.FieldCertificate, checks.TickedValue)
		}
	case monitorrules.KindPort:
		values.Set(checks.FieldHost, check.Address.Host)
		values.Set(checks.FieldPort, strconv.Itoa(check.Address.Port))
	case monitorrules.KindPing:
		values.Set(checks.FieldHost, check.Address.Host)
	case monitorrules.KindDNS:
		values.Set(checks.FieldRecordName, check.Address.Host)
		values.Set(checks.FieldRecordType, check.RecordType)
		values.Set(checks.FieldExpected, check.ExpectedAnswer)
	}
	return values
}

// checkFields are the fields of a kind's form, as drawn for a Web page: the others have their
// own fields in place of the address.
func checkFields(kind monitorrules.Kind, typed url.Values, isUser bool) []Field {
	text := func(name, label string) Field {
		return Field{Kind: Text, Name: name, Label: label, Value: typed.Get(name), Required: true, Autocomplete: "off"}
	}
	name := text(checks.FieldName, "Name")
	name.Wide = true
	fields := []Field{name, offeredNumbers(checks.FieldEvery, "Every", typed, monitorrules.EverySeconds, checks.EveryText)}
	switch kind {
	case monitorrules.KindWeb:
		address := text(checks.FieldAddress, "Address")
		address.Wide, address.IsCode, address.Placeholder = true, true, "https://shop.example.org/checkout"
		if isUser {
			address.Help = "An address of this site, without a port."
		}
		status := text(checks.FieldExpectedStatus, "Expected status")
		status.Numeric = true
		fields = append(fields, address, status, seconds(typed))
		pageText := text(checks.FieldPageText, "Page must contain")
		pageText.Required, pageText.Wide = false, true
		pageText.Placeholder, pageText.Help = "Any text of the page", "Catches a page that answers but shows an error."
		fields = append(fields, pageText, failures(typed), Field{
			Kind: Checkbox, Name: checks.FieldCertificate, Label: "Warn when the certificate has less than 14 days left",
			Checked: typed.Get(checks.FieldCertificate) == checks.TickedValue, Wide: true,
		})
	case monitorrules.KindPort:
		port := text(checks.FieldPort, "Port")
		port.Numeric = true
		fields = append(fields, hostField(typed), port, seconds(typed), failures(typed))
	case monitorrules.KindPing:
		fields = append(fields, hostField(typed), seconds(typed), failures(typed))
	case monitorrules.KindDNS:
		recordName := text(checks.FieldRecordName, "Name")
		recordName.Placeholder = "example.com"
		recordType := Field{Kind: Select, Name: checks.FieldRecordType, Label: "Type", Value: typed.Get(checks.FieldRecordType)}
		for _, each := range monitorrules.RecordTypes {
			recordType.Options = append(recordType.Options, Option{Value: each, Label: each})
		}
		expected := text(checks.FieldExpected, "Expected")
		expected.Required, expected.Wide, expected.Help = false, true, "Empty: any answer passes."
		fields = append(fields, recordName, recordType, expected, seconds(typed), failures(typed))
	}
	return fields
}

func hostField(typed url.Values) Field {
	return Field{Kind: Text, Name: checks.FieldHost, Label: "Host", Value: typed.Get(checks.FieldHost), Placeholder: "mail.example.com", Required: true, Autocomplete: "off"}
}

func seconds(typed url.Values) Field {
	return Field{Kind: Text, Name: checks.FieldSeconds, Label: "Give up after (seconds)", Value: typed.Get(checks.FieldSeconds), Required: true, Numeric: true, Autocomplete: "off"}
}

func failures(typed url.Values) Field {
	return offeredNumbers(checks.FieldFailures, "Count it as down after", typed, monitorrules.FailuresForDown, func(count int) string {
		return countOf(count, "failure", "failures") + " in a row"
	})
}

// offeredNumbers is a Select of numbers, each written by label.
func offeredNumbers(name, title string, typed url.Values, numbers []int, label func(int) string) Field {
	field := Field{Kind: Select, Name: name, Label: title, Value: typed.Get(name)}
	for _, number := range numbers {
		field.Options = append(field.Options, Option{Value: strconv.Itoa(number), Label: label(number)})
	}
	return field
}

// testResultNote is what "Test now" found, above the form.
func testResultNote(check checks.Check, result checks.Result) Alert {
	if result.HasPassed() {
		return Alert{Kind: Success, Title: "The check passes", Text: "It answered in " + millisecondsText(float64(result.Milliseconds)) + "."}
	}
	return Alert{Kind: Failure, Title: "The check fails", Text: result.Failure.Text(check.Address.Host) + "."}
}

// addCheck stores a new check of the scope from its form, of the kind its address names.
func (site *site) addCheck(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope) {
	kind, isKind := scope.kindPosted(r)
	if !isKind {
		refuse(w)
		return
	}
	posted := checkFieldsPosted(r)
	check, err := site.checks.Add(r.Context(), scope.owner, kind, posted)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showCheckForm(w, r, actor, statusRefusedForm, checkForm{scope: scope, kind: kind, typed: posted}, fieldError)
		}
		return
	}
	noteActivity(r, "Add check "+check.Name, scope.doneFor)
	sendOnWithNotice(w, r, scope.checkPath(check.Number), noticeCheckAdded)
}

// saveCheck changes a check of the scope from its form.
func (site *site) saveCheck(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope) {
	number, isNumber := parseNumber(r.PathValue("number"))
	if !isNumber {
		refuse(w)
		return
	}
	check, isAllowed := site.checkNumbered(w, r, scope, number, true, refuse)
	if !isAllowed {
		return
	}
	posted := checkFieldsPosted(r)
	saved, err := site.checks.Save(r.Context(), check, posted)
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showCheckForm(w, r, actor, statusRefusedForm, checkForm{scope: scope, kind: check.Kind, edited: check, typed: posted}, fieldError)
		}
		return
	}
	noteActivity(r, "Change check "+saved.Name, scope.doneFor)
	sendOnWithNotice(w, r, scope.checkPath(saved.Number), noticeCheckSaved)
}

// checkFieldsPosted is what a form posted less the kind and the check's number, which name the
// form and are no fields of the check.
func checkFieldsPosted(r *http.Request) url.Values {
	fields := url.Values{}
	for name, values := range r.PostForm {
		if name != paramCheck && name != paramKind {
			fields[name] = values
		}
	}
	return fields
}

// testCheck runs what the form holds once and shows the form again with the result above it.
// The form of an edit names its check, whose kind it has.
func (site *site) testCheck(w http.ResponseWriter, r *http.Request, actor accounts.Account, scope checkScope) {
	form := checkForm{scope: scope, typed: checkFieldsPosted(r)}
	if r.PostForm.Has(paramCheck) {
		check, isAllowed := site.checkAsked(w, r, scope, true)
		if !isAllowed {
			return
		}
		form.edited, form.kind = check, check.Kind
	} else {
		kind, isKind := scope.kindPosted(r)
		if !isKind {
			refuse(w)
			return
		}
		form.kind = kind
	}
	check, result, err := site.checks.Test(r.Context(), actor.Username, scope.owner, form.kind, form.typed)
	if errors.Is(err, checks.ErrTestedTooOften) {
		site.showCheckForm(w, r, actor, http.StatusTooManyRequests, form, &accounts.FieldError{Message: err.Error()})
		return
	}
	if err != nil {
		if fieldError := errorForForm(w, err); fieldError != nil {
			site.showCheckForm(w, r, actor, statusRefusedForm, form, fieldError)
		}
		return
	}
	form.notes = []Alert{testResultNote(check, result)}
	site.showCheckForm(w, r, actor, http.StatusOK, form, nil)
}

// pauseCheck pauses a check of the scope, or lets a paused one run again.
func (site *site) pauseCheck(w http.ResponseWriter, r *http.Request, scope checkScope) {
	check, isAllowed := site.checkAsked(w, r, scope, false)
	if !isAllowed {
		return
	}
	switched, err := site.checks.SwitchPause(r.Context(), check)
	if err != nil {
		fail(w, err)
		return
	}
	what, notice := "Pause check ", noticeCheckPaused
	if !switched.IsPaused {
		what, notice = "Resume check ", noticeCheckResumed
	}
	noteActivity(r, what+check.Name, checkDoneFor(check))
	sendOnWithNotice(w, r, scope.checkPath(check.Number), notice)
}

// deleteCheck removes a check of the scope with its runs and outages.
func (site *site) deleteCheck(w http.ResponseWriter, r *http.Request, scope checkScope) {
	check, isAllowed := site.checkAsked(w, r, scope, false)
	if !isAllowed {
		return
	}
	if err := site.checks.Delete(r.Context(), check); err != nil {
		fail(w, err)
		return
	}
	noteActivity(r, "Delete check "+check.Name, checkDoneFor(check))
	sendOnWithNotice(w, r, scope.listPath, noticeCheckDeleted)
}

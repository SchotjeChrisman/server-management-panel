package files

import (
	"context"
	"strconv"
	"strings"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// Report is how work on ticked rows went.
type Report struct {
	// IsWhole says every row was done and nothing was left out.
	IsWhole bool
	// Text says how many were done and why the others were not: "3 copied. Not copied:
	// index.html is already there."
	Text string
}

// CheckRows is the rule of a request about ticked rows of a folder: a folder that breaks the path
// rule is no page, and a ticked name that breaks the name rule refuses the whole request.
func CheckRows(folder string, names []string) error {
	if err := checkFolder(folder); err != nil {
		return err
	}
	if err := filerules.CheckTickedNames(names); err != nil {
		return refused(err.Error())
	}
	return nil
}

// Copy copies the ticked rows with everything in them into the destination as it was typed.
// Nothing there is replaced; links and special files are left out.
func (manager *Manager) Copy(ctx context.Context, username, folder string, names []string, destination string) (Report, error) {
	fields, err := transferFields(username, folder, names, destination)
	if err != nil {
		return Report{}, err
	}
	outcome, err := manager.root.CopyEntries(ctx, fields)
	return reportOfTransfer(outcome, err, fields.To, "copied")
}

// Move moves the ticked rows into the destination as it was typed. Nothing there is replaced.
func (manager *Manager) Move(ctx context.Context, username, folder string, names []string, destination string) (Report, error) {
	fields, err := transferFields(username, folder, names, destination)
	if err != nil {
		return Report{}, err
	}
	outcome, err := manager.root.MoveEntries(ctx, fields)
	return reportOfTransfer(outcome, err, fields.To, "moved")
}

// Delete removes the ticked rows, folders with everything in them.
func (manager *Manager) Delete(ctx context.Context, username, folder string, names []string) (Report, error) {
	if err := CheckRows(folder, names); err != nil {
		return Report{}, err
	}
	outcome, err := manager.root.DeleteEntries(ctx, rootapi.EntriesFields{Username: username, Folder: folder, Names: names})
	if err != nil {
		return Report{}, answerOf(err, Shown(folder), "changed")
	}
	return reportOf(outcome, "deleted", rowSentence("deleted")), nil
}

// SetPermission sets the permission typed as three octal digits on each ticked file and folder
// itself, never on what a folder holds. Links and special files are left as they are.
func (manager *Manager) SetPermission(ctx context.Context, username, folder string, names []string, digits string) (Report, error) {
	if err := CheckRows(folder, names); err != nil {
		return Report{}, err
	}
	if _, err := filerules.ParsePermission(digits); err != nil {
		return Report{}, refused(err.Error())
	}
	outcome, err := manager.root.SetPermission(ctx, rootapi.PermissionFields{Username: username, Folder: folder, Names: names, Mode: digits})
	if err != nil {
		return Report{}, answerOf(err, Shown(folder), "changed")
	}
	sentence := func(notDone rootapi.NotDone) string {
		if notDone.Code == rootapi.CodeNotFile {
			return notDone.Name + " is a link or a special file."
		}
		return sentenceFor(notDone.Code, notDone.Name, "changed")
	}
	return reportOf(outcome, "set", sentence), nil
}

// transferFields checks a request of Copy to or Move to: the rows, and the destination, which
// must not be a ticked folder or lie inside one.
func transferFields(username, folder string, names []string, typedDestination string) (rootapi.TransferFields, error) {
	if err := CheckRows(folder, names); err != nil {
		return rootapi.TransferFields{}, err
	}
	destination, err := Destination(typedDestination)
	if err != nil {
		return rootapi.TransferFields{}, err
	}
	if isInsideTicked(folder, names, destination) {
		return rootapi.TransferFields{}, refused("The destination is a ticked folder or lies inside one.")
	}
	return rootapi.TransferFields{Username: username, Folder: folder, Names: names, To: destination}, nil
}

// reportOfTransfer: a refusal of the whole request is about the destination.
func reportOfTransfer(outcome rootapi.Outcome, err error, destination, verb string) (Report, error) {
	code, _ := codeOf(err)
	switch code {
	case rootapi.CodeMissing, rootapi.CodeNotFolder:
		return Report{}, refused("The destination " + Shown(destination) + " is not a folder that is there.")
	}
	if err != nil {
		return Report{}, answerOf(err, Shown(destination), verb)
	}
	return reportOf(outcome, verb, rowSentence(verb)), nil
}

func rowSentence(verb string) func(rootapi.NotDone) string {
	return func(notDone rootapi.NotDone) string {
		return sentenceFor(notDone.Code, notDone.Name, verb)
	}
}

// reportOf writes how it went: "3 copied. Not copied: index.html is already there. 1 link or
// special file was left out."
func reportOf(outcome rootapi.Outcome, verb string, sentence func(rootapi.NotDone) string) Report {
	text := strconv.Itoa(outcome.Done) + " " + verb + "."
	if len(outcome.NotDone) > 0 {
		reasons := make([]string, len(outcome.NotDone))
		for position, notDone := range outcome.NotDone {
			reasons[position] = sentence(notDone)
		}
		text += " Not " + verb + ": " + strings.Join(reasons, " ")
	}
	switch {
	case outcome.Skipped == 1:
		text += " 1 link or special file was left out."
	case outcome.Skipped > 1:
		text += " " + strconv.Itoa(outcome.Skipped) + " links and special files were left out."
	}
	return Report{IsWhole: len(outcome.NotDone) == 0 && outcome.Skipped == 0, Text: text}
}

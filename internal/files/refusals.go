package files

import (
	"errors"
	"fmt"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// What a request of the file manager fails with when it was not done. Every other error means
// the root service gave no answer.
var (
	// ErrBusy: the root service has no room for one more home operation.
	ErrBusy = errors.New("Too many file operations are running. Try again in a moment.")
	// ErrStopped: the operation took longer than it may and was ended. What it had done stays,
	// whole files and folders and never half a file.
	ErrStopped = errors.New("This took too long and was stopped. Part of it may be done.")
)

// NotFoundError is a path that breaks its rule, a folder or file that is not there, or one that
// lies behind a link the file manager does not follow: the address is no page.
type NotFoundError struct {
	Sentence string
}

func (notFound *NotFoundError) Error() string {
	return notFound.Sentence
}

// RefusedError is a request that was turned down as a whole and changed nothing, with the
// sentence the page shows.
type RefusedError struct {
	Sentence string
}

func (refused *RefusedError) Error() string {
	return refused.Sentence
}

const (
	notThere = "This folder or file is not there, or the file manager cannot open it."
	// throughLink is the sentence for the code outside.
	throughLink = "This path goes through a link that the file manager does not follow. Open the folder it points to instead."
)

func notFound() error {
	return &NotFoundError{Sentence: notThere}
}

func refused(sentence string) error {
	return &RefusedError{Sentence: sentence}
}

// codeOf returns the code of a refusal of the root service. Its own checks refuse with a
// sentence instead, which the pages do not show: the file manager checked the request by the
// same rules, so such a refusal counts as a failure.
func codeOf(err error) (code string, isRefusal bool) {
	var refusal *rootapi.RefusedError
	if !errors.As(err, &refusal) {
		return "", false
	}
	return refusal.Reason, true
}

// answerOf turns what the root service answered about an entry into what the pages show. verb
// ends the sentence of a failure: "index.html could not be copied".
func answerOf(err error, name, verb string) error {
	code, isRefusal := codeOf(err)
	if !isRefusal {
		return err
	}
	switch code {
	case rootapi.CodeBusy:
		return ErrBusy
	case rootapi.CodeStopped:
		return ErrStopped
	case rootapi.CodeOutside:
		return &NotFoundError{Sentence: throughLink}
	}
	return refused(sentenceFor(code, name, verb))
}

// sentenceFor is the sentence about an entry that was not done for a code. Any code that is not
// on the list, which only a copy that misbehaves can answer, gets the sentence of failed.
func sentenceFor(code, name, verb string) string {
	switch code {
	case rootapi.CodeMissing:
		return name + " is not there."
	case rootapi.CodeExists:
		return name + " is already there."
	case rootapi.CodeDenied:
		return "The permissions do not allow this for " + name + "."
	case rootapi.CodeNotFolder:
		return name + " is not a folder."
	case rootapi.CodeNotFile:
		return name + " is not a file."
	case rootapi.CodeNotEmpty:
		return name + " is a folder that is not empty."
	case rootapi.CodeOutside:
		return throughLink
	case rootapi.CodeTooLarge:
		return name + " is too large."
	case rootapi.CodeTooMany:
		return fmt.Sprintf("More than %d files and folders would be copied. Copy fewer at a time.", filerules.MaxCopiedEntries)
	case rootapi.CodeChanged:
		return name + " changed while it was read."
	case rootapi.CodeDiskFull:
		return "The disk is full."
	}
	return name + " could not be " + verb + "."
}

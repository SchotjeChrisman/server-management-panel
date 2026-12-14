package certificates

import (
	"context"
	"errors"

	"serverpanel/internal/accounts"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds the step of a job that has the root service store something for a domain, and
// what its refusal means for the form.

// refusal is how the root service refused a storing step: its code, and its reason, the last line
// of its output, which is a sentence about the request and quotes nothing that was sent.
type refusal struct {
	code   string
	reason string
}

// forForm returns the error a job ends with when its storing step was refused: the reason at the
// field for a refusal of the request, else the job's own error.
func (refused refusal) forForm(field string, jobErr error) error {
	switch refused.code {
	case rootapi.CodeInvalid:
		return &accounts.FieldError{Field: field, Message: refused.reason}
	case rootapi.CodeMissing:
		return ErrAuthoritiesWithoutPaste
	}
	return jobErr
}

// readBack looks at what the store holds after a storing step that got no answer, notes it, and
// says whether the step was done all the same.
type readBack func(ctx context.Context, stored rootapi.SiteCertificate) (isDone bool, err error)

// storeStep returns the step that asks the root service to store something for a domain. A
// refusal is kept in refused. When no answer came, the store is read once and readBack decides;
// with no readBack the step failed.
func (service *Service) storeStep(phrase string, domain sites.Domain, refused *refusal, ask func(ctx context.Context) ([]string, error), check readBack) steps.Step {
	return steps.Step{Phrase: phrase, Run: func(ctx context.Context) ([]string, error) {
		output, err := ask(ctx)
		var refusedErr *rootapi.RefusedError
		if errors.As(err, &refusedErr) {
			*refused = refusal{code: refusedErr.Reason, reason: lastLine(output)}
			return output, err
		}
		if !isNoAnswer(err) || check == nil {
			return output, err
		}
		stored, readErr := service.rootService.ReadCertificate(ctx, domainFields(domain))
		if readErr != nil {
			return output, err
		}
		isDone, noteErr := check(ctx, stored)
		if noteErr != nil || !isDone {
			return output, errors.Join(err, noteErr)
		}
		return append(output, "the answer did not come; the store holds what was asked for"), nil
	}}
}

// pairReadBack takes a pair other than the one noted before as the one the step stored.
func (service *Service) pairReadBack(domain string, before Row, source string) readBack {
	return func(ctx context.Context, stored rootapi.SiteCertificate) (bool, error) {
		if !stored.HasPair || stored.Facts.Fingerprint == before.Facts.Fingerprint {
			return false, nil
		}
		if before.HasRequest() && stored.Request == "" {
			if err := service.noteRequest(ctx, domain, "", service.now()); err != nil {
				return false, err
			}
		}
		return true, service.notePair(ctx, domain, source, stored.Facts)
	}
}

func lastLine(output []string) string {
	if len(output) == 0 {
		return ""
	}
	return output[len(output)-1]
}

// domainFields names a domain to the root service.
func domainFields(domain sites.Domain) rootapi.DomainFields {
	return rootapi.DomainFields{Username: domain.Username, Domain: domain.Name}
}

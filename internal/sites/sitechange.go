package sites

import (
	"context"
	"errors"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/steps"
)

// This file holds the way every change of what hangs on a finished domain goes: the rows are
// written, the site is written again from them and loaded, and when the server does not take
// it the rows are put back as they were.

// siteChange is one change of the rows that hang on a domain, and what goes with it.
type siteChange struct {
	write []statement
	// undo puts the rows back as they were before write.
	undo []statement
	// before are the steps that come before the site is written, such as the folder of a new
	// subdomain.
	before []step
	// after are the steps that come once the web server has loaded the site. When one of them
	// fails the change stays, because the site is what the rows say by then.
	after []step
	// afterFailed is what the page says behind the reason when a step of after failed.
	afterFailed string
}

// changeSite does one change of a finished domain of an account as a job of its own. prepare
// runs once the job holds the server: it checks the request against the domain as it stands
// then and says what changes.
func (service *Service) changeSite(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher, prepare func(ctx context.Context, domain Domain) (siteChange, error)) error {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return err
	}
	defer end()

	domain, err := service.finished(ctx, owner, name)
	if err != nil {
		return err
	}
	change, err := prepare(ctx, domain)
	if err != nil {
		return err
	}
	if err := service.writeAll(ctx, change.write); err != nil {
		return err
	}
	isLoaded, err := service.follow(ctx, domain, watcher, change)
	if err == nil {
		return nil
	}
	var failed *FailedError
	if isLoaded {
		if errors.As(err, &failed) {
			failed.Reason += change.afterFailed
		}
		return err
	}
	if errors.As(err, &failed) {
		failed.Reason += nothingChanged
	}
	return errors.Join(err, service.writeAll(ctx, change.undo))
}

// finished returns the domain of an account that a change names. A domain that is not the
// account's is not allowed, whoever has it or nobody.
func (service *Service) finished(ctx context.Context, owner accounts.Account, name string) (Domain, error) {
	named, err := service.Named(ctx, owner, []string{name})
	if err != nil {
		return Domain{}, err
	}
	if named[0].NotFinished {
		return Domain{}, errNotFinished(name)
	}
	return named[0], nil
}

// errNotFinished refuses a change of a domain that was not made to its end or is being deleted.
func errNotFinished(name string) error {
	return &accounts.FieldError{Message: name + " is not finished: it can only be deleted."}
}

// follow has the server follow rows that were just written: the steps before, the site written
// from the rows and loaded, the steps after. isLoaded says whether the web server loaded the
// site, and so whether the server is what the rows say.
func (service *Service) follow(ctx context.Context, domain Domain, watcher steps.Watcher, change siteChange) (isLoaded bool, err error) {
	writeSite, err := service.writeSite(ctx, domain)
	if err != nil {
		return false, err
	}
	reload := service.reloadWebServer()
	ask := reload.Run
	reload.Run = func(ctx context.Context) ([]string, error) {
		output, err := ask(ctx)
		isLoaded = err == nil
		return output, err
	}
	err = run(ctx, watcher, domain.Name, nil, slices.Concat(change.before, []step{writeSite, reload}, change.after)...)
	return isLoaded, err
}

// rowKind is how the rows of one table that hangs on a domain are read, named and written.
type rowKind[T any] struct {
	list func(ctx context.Context, domain string) ([]T, error)
	// name is what a delete request calls a row: the label, the pointer, the path, the type or
	// the handler.
	name   func(row T) string
	insert func(domain string, row T) statement
	remove func(domain, name string) statement
}

// removal is the change that deletes the rows of a domain that a request names: the ticked
// rows, each by its own name and once. A name that is no row of the domain refuses the whole
// request before anything is changed; one that is a row passed its rule when the row was made.
// removed are the rows that go.
func removal[T any](ctx context.Context, kind rowKind[T], domain string, names []string) (change siteChange, removed []T, err error) {
	rows, err := kind.list(ctx, domain)
	if err != nil {
		return siteChange{}, nil, err
	}
	for _, name := range slices.Compact(slices.Sorted(slices.Values(names))) {
		position := slices.IndexFunc(rows, func(row T) bool { return kind.name(row) == name })
		if position < 0 {
			return siteChange{}, nil, accounts.ErrNotAllowed
		}
		change.write = append(change.write, kind.remove(domain, name))
		change.undo = append(change.undo, kind.insert(domain, rows[position]))
		removed = append(removed, rows[position])
	}
	return change, removed, nil
}

// deleteRows handles "Delete selected" of a page that lists rows of a domain.
func deleteRows[T any](ctx context.Context, service *Service, owner accounts.Account, domain string, kind rowKind[T], names []string, watcher steps.Watcher) error {
	return service.changeSite(ctx, owner, domain, watcher, func(ctx context.Context, domain Domain) (siteChange, error) {
		change, _, err := removal(ctx, kind, domain.Name, names)
		return change, err
	})
}

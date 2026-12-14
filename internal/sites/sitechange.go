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
	// zones is what the change did to the domain's zones, whose steps come right before the
	// site is written.
	zones ZoneChange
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
	_, err := service.changeSiteWithNotice(ctx, owner, name, watcher, prepare)
	return err
}

// changeSiteWithNotice is changeSite for a change that can change the domain's zones in a way
// the page tells of: notice is the zones' sentence about it, or empty.
func (service *Service) changeSiteWithNotice(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher, prepare func(ctx context.Context, domain Domain) (siteChange, error)) (notice string, err error) {
	ctx, end, err := service.begin(ctx)
	if err != nil {
		return "", err
	}
	defer end()

	domain, err := service.finished(ctx, owner, name)
	if err != nil {
		return "", err
	}
	change, err := prepare(ctx, domain)
	if err != nil {
		return "", err
	}
	if err := service.writeAll(ctx, change.write); err != nil {
		return "", errors.Join(err, change.zones.putBack(ctx))
	}
	loaded, err := service.follow(ctx, domain, watcher, change)
	if err == nil {
		return change.zones.Notice, nil
	}
	var failed *FailedError
	if loaded.webServer {
		if errors.As(err, &failed) {
			failed.Reason += change.afterFailed
		}
		return "", err
	}
	if errors.As(err, &failed) {
		failed.Reason += nothingChanged
	}
	return "", errors.Join(err, service.writeAll(ctx, change.undo), change.zones.putBack(ctx), change.zones.sendAgainIfKept(ctx, loaded, err))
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

// loadedParts says which services loaded a change that was followed, and whether its zones were
// written for the name server.
type loadedParts struct {
	zonesWritten bool
	nameServer   bool
	webServer    bool
}

// follow has the server follow rows that were just written: the steps before, the zones sent
// and loaded, the site written from the rows and loaded, the steps after. loaded says which
// services loaded the change, and so whether they are what the rows say.
func (service *Service) follow(ctx context.Context, domain Domain, watcher steps.Watcher, change siteChange) (loaded loadedParts, err error) {
	writeSite, err := service.writeSite(ctx, domain)
	if err != nil {
		return loadedParts{}, err
	}
	reload := notingDone(service.reloadWebServer(), &loaded.webServer)
	err = run(ctx, watcher, domain.Name, nil, slices.Concat(change.before, change.zones.notingSteps(&loaded), []step{writeSite, reload}, change.after)...)
	return loaded, err
}

// notingDone returns the step that also sets isDone once the step is done.
func notingDone(original step, isDone *bool) step {
	ask := original.Run
	original.Run = func(ctx context.Context) ([]string, error) {
		output, err := ask(ctx)
		*isDone = err == nil
		return output, err
	}
	return original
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

package deployments

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/deployrules"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// SaveRepository handles the form that edits the repository of a domain: its address and its
// branch. The first save makes the domain's deploy key.
func (service *Service) SaveRepository(ctx context.Context, username, domain, repository, branch string) error {
	address, err := deployrules.ParseAddress(repository)
	if err != nil {
		return refusedAt(FieldRepository, err)
	}
	if err := deployrules.CheckBranch(branch); err != nil {
		return refusedAt(FieldBranch, err)
	}
	isAdded, err := service.gitServers.IsAdded(ctx, address.Place)
	if err != nil {
		return err
	}
	if !isAdded {
		return refusedAt(FieldRepository, fmt.Errorf("The administrator has not added %s to Source control.", address.Host))
	}
	return service.alone(ctx, func(ctx context.Context) error {
		_, found, err := service.Of(ctx, domain)
		if err != nil {
			return err
		}
		if found {
			return service.exec(ctx, "change the repository of "+domain,
				"UPDATE deployments SET repository = ?, branch = ?, changed = ? WHERE domain = ?", repository, branch, service.now().UnixNano(), domain)
		}
		publicKey, err := service.makeKey(ctx, username, domain, false)
		if err != nil {
			return err
		}
		return service.exec(ctx, "store the repository of "+domain,
			"INSERT INTO deployments (domain, username, repository, branch, script, public_key, changed) VALUES (?, ?, ?, ?, '', ?, ?)",
			domain, username, repository, branch, publicKey, service.now().UnixNano())
	})
}

// MakeNewKey handles "Make a new key": the domain's deploy key is replaced.
func (service *Service) MakeNewKey(ctx context.Context, username, domain string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		if err := service.checkHasRepository(ctx, domain); err != nil {
			return err
		}
		publicKey, err := service.makeKey(ctx, username, domain, true)
		if err != nil {
			return err
		}
		return service.exec(ctx, "store the deploy key of "+domain,
			"UPDATE deployments SET public_key = ?, changed = ? WHERE domain = ?", publicKey, service.now().UnixNano(), domain)
	})
}

// SaveScript handles "Save script". A browser sends a textarea's line breaks as CR LF; the
// script that /bin/sh runs gets them as LF.
func (service *Service) SaveScript(ctx context.Context, domain, script string) error {
	script = strings.ReplaceAll(script, "\r\n", "\n")
	if err := deployrules.CheckScript(script); err != nil {
		return refusedAt(FieldScript, err)
	}
	return service.alone(ctx, func(ctx context.Context) error {
		if err := service.checkHasRepository(ctx, domain); err != nil {
			return err
		}
		return service.exec(ctx, "store the deploy script of "+domain,
			"UPDATE deployments SET script = ?, changed = ? WHERE domain = ?", script, service.now().UnixNano(), domain)
	})
}

// Remove handles "Remove deployment": the repository, the script and the history go. The deploy
// folder stays for the account to delete in the file manager.
func (service *Service) Remove(ctx context.Context, domain string) error {
	return service.alone(ctx, func(ctx context.Context) error {
		if err := service.checkHasRepository(ctx, domain); err != nil {
			return err
		}
		return service.exec(ctx, "remove the deployment of "+domain, "DELETE FROM deployments WHERE domain = ?", domain)
	})
}

// checkHasRepository refuses a change of a domain whose repository is not set: the page offers
// none.
func (service *Service) checkHasRepository(ctx context.Context, domain string) error {
	_, found, err := service.Of(ctx, domain)
	if err != nil {
		return err
	}
	if !found {
		return accounts.ErrNotAllowed
	}
	return nil
}

// makeKey has the root service make the domain's deploy key and returns its public half.
func (service *Service) makeKey(ctx context.Context, username, domain string, replace bool) (string, error) {
	var publicKey string
	step := steps.Step{Phrase: "Make the deploy key of " + domain, Run: func(ctx context.Context) ([]string, error) {
		key, output, err := service.rootService.MakeDeployKey(ctx, rootapi.DeployKeyFields{Username: username, Domain: domain, Replace: replace})
		publicKey = key.PublicKey
		return output, err
	}}
	err := sites.RunSteps(ctx, nil, "", step)
	var failed *sites.FailedError
	var refused *rootapi.RefusedError
	if errors.As(err, &failed) && errors.As(err, &refused) && refused.Reason == rootapi.CodeUnreachable {
		failed.Reason = "git is not installed on this server."
	} else if errors.As(err, &failed) {
		failed.Reason = "The root service did not make the deploy key."
	}
	return publicKey, err
}

func (service *Service) exec(ctx context.Context, what, statement string, values ...any) error {
	if _, err := service.database.ExecContext(ctx, statement, values...); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

func refusedAt(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

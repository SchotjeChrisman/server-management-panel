package sites

import (
	"context"
	"errors"
	"fmt"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/settings"
	"serverpanel/internal/siterules"
	"serverpanel/internal/steps"
)

// This file holds the PHP settings of a domain: the five of its row and its extra php.ini
// lines. A change of them goes the way every change of a finished domain goes, with the PHP
// pool in the place of the site: the rows are written, the pool is written again from them and
// PHP is reloaded, and when the server does not take it the rows are put back as they were.

// PHPVersion is the one version of PHP the server has: Ubuntu's archive holds no other.
const PHPVersion = "8.5"

// ExtraSetting is one extra php.ini line of a domain, stored as its name and its value.
type ExtraSetting = siterules.ExtraSetting

// ExtraSettingNames lists the settings an extra php.ini line may set, by name.
func ExtraSettingNames() []string {
	return siterules.ExtraSettingNames()
}

// PHPForm is the form of PHP settings: what was sent, or what is stored as the form shows it.
type PHPForm struct {
	Version     string
	MemoryLimit string
	UploadLimit string
	RunSeconds  string
	OPcache     bool
	ShowErrors  bool
	// ExtraLines is the text of "Extra php.ini lines": one "name = value" on each line.
	ExtraLines string
}

// PHPForm returns the PHP settings of a domain as the form shows them.
func (service *Service) PHPForm(ctx context.Context, domain Domain) (PHPForm, error) {
	extra, err := service.phpExtra(ctx, domain.Name)
	if err != nil {
		return PHPForm{}, err
	}
	return PHPForm{
		Version:     PHPVersion,
		MemoryLimit: siterules.MegabytesText(domain.PHP.MemoryMB),
		UploadLimit: siterules.MegabytesText(domain.PHP.UploadMB),
		RunSeconds:  strconv.Itoa(domain.PHP.RunSeconds),
		OPcache:     domain.PHP.OPcache,
		ShowErrors:  domain.PHP.ShowErrors,
		ExtraLines:  siterules.ExtraLines(extra),
	}, nil
}

// phpExtra lists the extra php.ini lines of a domain in the order they were typed.
func (service *Service) phpExtra(ctx context.Context, domain string) ([]ExtraSetting, error) {
	// The rows of one save are written together, in the order of the form, so the order they
	// were written in is that order.
	return read(ctx, service.database, scanExtraSetting, "SELECT name, value FROM php_extra WHERE domain = ? ORDER BY rowid", domain)
}

// SavePHP handles Save of PHP settings for a finished domain of an account. The extra lines
// are stored as names and values, never as the typed text.
func (service *Service) SavePHP(ctx context.Context, owner accounts.Account, name string, typed PHPForm, watcher steps.Watcher) error {
	ctx, domain, end, err := service.beginOn(ctx, owner, name)
	if err != nil {
		return err
	}
	defer end()

	php, extra, err := readPHPForm(typed)
	if err != nil {
		return err
	}
	return service.setPHP(ctx, domain, php, extra, watcher)
}

// ResetPHP handles "Reset to server defaults": the domain gets a copy of the defaults of PHP
// versions again, as a new domain does, and its extra lines go.
func (service *Service) ResetPHP(ctx context.Context, owner accounts.Account, name string, watcher steps.Watcher) error {
	ctx, domain, end, err := service.beginOn(ctx, owner, name)
	if err != nil {
		return err
	}
	defer end()

	php, err := phpOfNewDomain(service.settings.Current())
	if err != nil {
		return err
	}
	return service.setPHP(ctx, domain, php, nil, watcher)
}

// phpOfNewDomain is what a new domain starts with: a copy of the defaults of PHP versions, with
// errors not shown on the page.
func phpOfNewDomain(defaults settings.Values) (PHPSettings, error) {
	memory, err := siterules.ParseMemoryLimit(defaults.Text(settings.PHPMemoryLimit))
	if err != nil {
		return PHPSettings{}, fmt.Errorf("the default PHP memory limit: %w", err)
	}
	upload, err := siterules.ParseUploadLimit(defaults.Text(settings.PHPUploadLimit))
	if err != nil {
		return PHPSettings{}, fmt.Errorf("the default largest PHP upload: %w", err)
	}
	return PHPSettings{
		MemoryMB: memory, UploadMB: upload,
		RunSeconds: defaults.Number(settings.PHPRunSeconds), OPcache: defaults.IsOn(settings.PHPOPcache),
	}, nil
}

// readPHPForm checks the form of PHP settings, each field by its rule, and returns what it
// says. What is wrong is refused at its field.
func readPHPForm(typed PHPForm) (PHPSettings, []ExtraSetting, error) {
	if typed.Version != PHPVersion {
		return PHPSettings{}, nil, refusedAt(FieldPHPVersion, "Choose a PHP version of the list.")
	}
	memory, err := siterules.ParseMemoryLimit(typed.MemoryLimit)
	if err != nil {
		return PHPSettings{}, nil, refusedAt(FieldMemoryLimit, err.Error())
	}
	upload, err := siterules.ParseUploadLimit(typed.UploadLimit)
	if err != nil {
		return PHPSettings{}, nil, refusedAt(FieldUploadLimit, err.Error())
	}
	seconds, err := siterules.ParseRunSeconds(typed.RunSeconds)
	if err != nil {
		return PHPSettings{}, nil, refusedAt(FieldRunSeconds, err.Error())
	}
	extra, err := siterules.ParseExtraLines(typed.ExtraLines)
	if err != nil {
		return PHPSettings{}, nil, refusedAt(FieldExtraLines, err.Error())
	}
	php := PHPSettings{MemoryMB: memory, UploadMB: upload, RunSeconds: seconds, OPcache: typed.OPcache, ShowErrors: typed.ShowErrors}
	return php, extra, nil
}

// setPHP gives a domain these PHP settings and extra lines inside a job: the rows are written,
// the pool is written from them and PHP is reloaded. When the server does not take it, the rows
// are put back as they were.
func (service *Service) setPHP(ctx context.Context, domain Domain, php PHPSettings, extra []ExtraSetting, watcher steps.Watcher) error {
	extraBefore, err := service.phpExtra(ctx, domain.Name)
	if err != nil {
		return err
	}
	if err := service.writeAll(ctx, phpStatements(domain.Name, php, extra)); err != nil {
		return err
	}
	changed := domain
	changed.PHP = php
	err = run(ctx, watcher, domain.Name, nil, service.writePool(changed, extra), service.reloadPHP())
	if err == nil {
		return nil
	}
	var failed *FailedError
	if errors.As(err, &failed) {
		failed.Reason += nothingChanged
	}
	return errors.Join(err, service.writeAll(ctx, phpStatements(domain.Name, domain.PHP, extraBefore)))
}

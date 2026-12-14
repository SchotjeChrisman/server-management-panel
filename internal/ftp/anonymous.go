package ftp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"serverpanel/internal/accounts"
	"serverpanel/internal/plaintext"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds Anonymous FTP settings (106) and what the FTP server is sent. An FTP sign-in
// carries no domain name, so the server tells the anonymous visitors of two domains apart by the
// address they connect to alone: a domain has anonymous FTP only on an address its account has
// for itself, and only one domain of the account has it. The row of a domain stays when that
// stops holding, so the setting is back when it holds again; the server leaves the domain out
// meanwhile. The welcome message is the account's own file public_ftp/welcome.msg.

const (
	welcomeFileName  = "welcome.msg"
	welcomeMaxLength = 1000
	// welcomeMaxBytes is the most bytes a welcome message of the most characters takes.
	welcomeMaxBytes = welcomeMaxLength * utf8.UTFMax
	// welcomeIdleSeconds: a welcome message is one piece of content, so no transfer stands
	// still between pieces and the Timeout setting has nothing to say about it.
	welcomeIdleSeconds = 60
)

var welcomeRule = plaintext.Rule{MaxLength: welcomeMaxLength, SeveralLines: true}

// Why a domain cannot have anonymous FTP, in the order they are looked at. The domain that has
// it already comes third, as anotherDomainHasIt.
const (
	notInPackage       = "This account's package does not allow anonymous FTP."
	sharesItsAddress   = "Anonymous FTP needs an address that only this account uses. This account shares its address."
	domainNotFinished  = "This domain is not finished."
	domainIsSuspended  = "This domain is suspended, and a suspended domain has no anonymous FTP."
	accountIsSuspended = "This account is suspended, and a suspended account has no anonymous FTP."
)

func anotherDomainHasIt(domain string) string {
	return domain + " already has anonymous FTP on this address."
}

// What the page says when the root service refuses a step of a save.
const (
	homeIsBusy         = "Too many file operations are running. Try again in a moment."
	foldersNotMade     = "The folder public_ftp could not be made in the domain's folder. Nothing was changed."
	welcomeNotSaved    = "The welcome message could not be saved. Nothing was changed."
	serverDidNotTakeIt = "The FTP server did not accept the change. Nothing was changed."
	welcomeNotFromPage = "public_ftp/welcome.msg holds something not made on this page. Saving replaces it."
)

// Anonymous is the anonymous FTP of a domain as Anonymous FTP settings shows it.
type Anonymous struct {
	IsOn bool
	// Upload counts only while IsOn.
	Upload  bool
	Welcome string
	// WelcomeNote says that welcome.msg holds what the page does not take, which Welcome then
	// leaves out; empty: nothing to say.
	WelcomeNote string
	// CannotBeOn is the first reason the domain cannot have anonymous FTP; empty: it can.
	CannotBeOn string
}

// AnonymousOf returns the anonymous FTP of a finished domain, as the page checked it.
func (service *Service) AnonymousOf(ctx context.Context, domain sites.Domain) (Anonymous, error) {
	setting, err := service.anonymousOf(ctx, domain.Name)
	if err != nil {
		return Anonymous{}, err
	}
	standing, err := service.standingOf(ctx, domain)
	if err != nil {
		return Anonymous{}, err
	}
	welcome, err := service.readWelcome(ctx, domain)
	if err != nil {
		return Anonymous{}, err
	}
	shown := Anonymous{IsOn: setting.isOn, Upload: setting.upload, Welcome: welcome.text, CannotBeOn: reasonAgainst(domain, standing)}
	if !welcome.fits {
		shown.WelcomeNote = welcomeNotFromPage
	}
	return shown, nil
}

// TypedAnonymous is the form of Anonymous FTP settings as it was sent.
type TypedAnonymous struct {
	IsOn    bool
	Upload  bool
	Welcome string
}

// SaveAnonymous saves the anonymous FTP of a finished domain of the account, as one job: the
// row is written, public_ftp is made, the welcome message written or removed, and the FTP server
// is sent every domain that has anonymous FTP. When the domain cannot have anonymous FTP the
// ticks are not looked at and the row stays as it is. When a step fails the row is put back.
func (service *Service) SaveAnonymous(ctx context.Context, domain sites.Domain, typed TypedAnonymous, watcher steps.Watcher) error {
	welcome, err := welcomeRule.Check(typed.Welcome)
	if err != nil {
		return refusedAt(FieldWelcome, err)
	}
	return service.sites.RunAlone(ctx, func(ctx context.Context) error {
		current, err := service.stillFinished(ctx, domain)
		if err != nil {
			return err
		}
		before, err := service.anonymousOf(ctx, domain.Name)
		if err != nil {
			return err
		}
		standing, err := service.standingOf(ctx, current)
		if err != nil {
			return err
		}
		after := before
		if reasonAgainst(current, standing) == "" {
			after = anonymousSetting{isOn: typed.IsOn, upload: typed.IsOn && typed.Upload}
		}
		if err := service.setAnonymous(ctx, domain.Name, after); err != nil {
			return err
		}
		if err := service.runSave(ctx, watcher, current, after, welcome); err != nil {
			return errors.Join(err, service.setAnonymous(ctx, domain.Name, before))
		}
		return nil
	})
}

// runSave runs the steps of a save once the row holds after.
func (service *Service) runSave(ctx context.Context, watcher steps.Watcher, domain sites.Domain, after anonymousSetting, welcome string) error {
	list := []steps.Step{
		service.makeAnonymousFolders(domain, after.upload),
		service.saveWelcome(domain, welcome),
		service.writeServer(),
	}
	err := sites.RunSteps(ctx, watcher, domain.Name, list...)
	explainRefusal(err, foldersNotMade, welcomeNotSaved, serverDidNotTakeIt)
	return err
}

// explainRefusal gives a job that the root service refused at a step the sentence of that step,
// in the order of the steps. Its own words are a code of the account's copy or, for the FTP
// server, about the files of every account.
func explainRefusal(err error, sentences ...string) {
	var failed *sites.FailedError
	var atStep *steps.FailedError
	var refusal *rootapi.RefusedError
	if !errors.As(err, &failed) || !errors.As(err, &atStep) || !errors.As(err, &refusal) {
		return
	}
	failed.Reason = sentences[atStep.Position]
	if refusal.Reason == rootapi.CodeBusy {
		failed.Reason = homeIsBusy
	}
}

// standing is what decides, beside the domain itself, whether a domain may have anonymous FTP.
type standing struct {
	owner, creator accounts.Account
	// address is the one the account has for itself; isOwned is false when it has none.
	address string
	isOwned bool
	// otherWithIt is another domain of the account that has anonymous FTP on; empty: none.
	otherWithIt string
}

// standingOf reads what decides whether the domain may have anonymous FTP.
func (service *Service) standingOf(ctx context.Context, domain sites.Domain) (standing, error) {
	owner, found, err := service.accounts.Account(ctx, domain.Username)
	if err != nil {
		return standing{}, err
	}
	if !found {
		return standing{}, fmt.Errorf("the account %s of %s is not there", domain.Username, domain.Name)
	}
	creator, err := service.accounts.Creator(ctx, owner)
	if err != nil {
		return standing{}, err
	}
	address, isOwned, err := service.addresses.OwnedAddressOf(ctx, owner)
	if err != nil {
		return standing{}, err
	}
	otherWithIt, err := service.otherDomainWithAnonymous(ctx, domain)
	if err != nil {
		return standing{}, err
	}
	return standing{owner: owner, creator: creator, address: address, isOwned: isOwned, otherWithIt: otherWithIt}, nil
}

// otherDomainWithAnonymous returns the first domain of the account by name, other than this one,
// that has anonymous FTP on; empty: none.
func (service *Service) otherDomainWithAnonymous(ctx context.Context, domain sites.Domain) (string, error) {
	own, err := service.sites.Of(ctx, domain.Username)
	if err != nil {
		return "", err
	}
	withIt, err := service.anonymousDomains(ctx)
	if err != nil {
		return "", err
	}
	for _, other := range own {
		if _, isOn := withIt[other.Name]; isOn && other.Name != domain.Name {
			return other.Name, nil
		}
	}
	return "", nil
}

// reasonAgainst returns the first reason why the domain cannot have anonymous FTP; empty: it can.
func reasonAgainst(domain sites.Domain, standing standing) string {
	switch {
	case !standing.owner.Limits.AnonymousFTP:
		return notInPackage
	case !standing.isOwned:
		return sharesItsAddress
	case standing.otherWithIt != "":
		return anotherDomainHasIt(standing.otherWithIt)
	case domain.NotFinished:
		return domainNotFinished
	case domain.Suspended:
		return domainIsSuspended
	case accounts.KeptOut(standing.owner, standing.creator):
		return accountIsSuspended
	}
	return ""
}

// serverFields returns what the FTP server is sent: the two settings, and every domain whose
// anonymous FTP is on and that may have it now.
func (service *Service) serverFields(ctx context.Context) (rootapi.FTPServerFields, error) {
	current := service.settings.Current()
	fields := rootapi.FTPServerFields{
		StallSeconds:         current.Number(settings.TimeoutSeconds),
		AnonymousUploadBytes: int64(current.Number(settings.MaxUploadBytes)),
	}
	uploadOf, err := service.anonymousDomains(ctx)
	if err != nil {
		return rootapi.FTPServerFields{}, err
	}
	all, err := service.sites.All(ctx)
	if err != nil {
		return rootapi.FTPServerFields{}, err
	}
	for _, domain := range all {
		upload, isOn := uploadOf[domain.Name]
		if !isOn {
			continue
		}
		standing, err := service.standingOf(ctx, domain)
		if err != nil {
			return rootapi.FTPServerFields{}, err
		}
		if reasonAgainst(domain, standing) != "" {
			continue
		}
		fields.Anonymous = append(fields.Anonymous, rootapi.AnonymousFTP{
			Username: domain.Username, Domain: domain.Name, Address: standing.address, Upload: upload,
		})
	}
	return fields, nil
}

// writeServer sends the FTP server what serverFields reads when the step runs, so that it
// follows every row and mark written before it in the same job.
func (service *Service) writeServer() steps.Step {
	return steps.Step{Phrase: "Write the FTP server configuration", Run: func(ctx context.Context) ([]string, error) {
		fields, err := service.serverFields(ctx)
		if err != nil {
			return nil, err
		}
		return service.rootService.WriteFTPServer(ctx, fields)
	}}
}

// anonymousFolder is the folder of a domain's anonymous FTP, counted from its account's home.
func anonymousFolder(domain sites.Domain) string {
	return "domains/" + domain.Name + "/public_ftp"
}

// inHome names a path of the account's home as a step names it.
func inHome(domain sites.Domain, path string) string {
	return "/home/" + domain.Username + "/" + path
}

// makeAnonymousFolders makes public_ftp, where the welcome message lives also while anonymous
// FTP is off, and with upload its incoming folder.
func (service *Service) makeAnonymousFolders(domain sites.Domain, upload bool) steps.Step {
	fields := rootapi.AnonymousFoldersFields{Username: domain.Username, Domain: domain.Name, Upload: upload}
	return steps.Step{Phrase: "Create folder " + inHome(domain, anonymousFolder(domain)), Run: func(ctx context.Context) ([]string, error) {
		return nil, service.rootService.MakeAnonymousFolders(ctx, fields)
	}}
}

// saveWelcome writes the welcome message, or removes the file for an empty one.
func (service *Service) saveWelcome(domain sites.Domain, welcome string) steps.Step {
	file := inHome(domain, anonymousFolder(domain)+"/"+welcomeFileName)
	if welcome == "" {
		return steps.Step{Phrase: "Remove " + file, Run: func(ctx context.Context) ([]string, error) {
			return nil, service.removeWelcome(ctx, domain)
		}}
	}
	fields := rootapi.WriteFileFields{
		Username: domain.Username, Folder: anonymousFolder(domain), Name: welcomeFileName,
		MaxBytes: welcomeMaxBytes, IdleSeconds: welcomeIdleSeconds,
	}
	return steps.Step{Phrase: "Write " + file, Run: func(ctx context.Context) ([]string, error) {
		return nil, service.rootService.WriteFile(ctx, fields, strings.NewReader(welcome))
	}}
}

// removeWelcome removes welcome.msg when it is a file. A folder of that name is the account's,
// with whatever it holds, and stays.
func (service *Service) removeWelcome(ctx context.Context, domain sites.Domain) error {
	welcome, err := service.readWelcome(ctx, domain)
	if err != nil || !welcome.isFile {
		return err
	}
	outcome, err := service.rootService.DeleteEntries(ctx, rootapi.EntriesFields{
		Username: domain.Username, Folder: anonymousFolder(domain), Names: []string{welcomeFileName},
	})
	if err != nil {
		return err
	}
	for _, notDone := range outcome.NotDone {
		if notDone.Code != rootapi.CodeMissing {
			return &rootapi.RefusedError{Reason: notDone.Code}
		}
	}
	return nil
}

// welcomeFile is what stands where the welcome message is.
type welcomeFile struct {
	text string
	// fits says that nothing stands there, or a text the page takes, which text holds.
	fits bool
	// isFile says that a regular file stands there.
	isFile bool
}

// readWelcome reads the welcome message of a domain.
func (service *Service) readWelcome(ctx context.Context, domain sites.Domain) (welcomeFile, error) {
	_, content, err := service.rootService.ReadFile(ctx, rootapi.ReadFileFields{
		Username: domain.Username, Path: anonymousFolder(domain) + "/" + welcomeFileName,
		MaxBytes: welcomeMaxBytes, IdleSeconds: welcomeIdleSeconds,
	})
	var refusal *rootapi.RefusedError
	if errors.As(err, &refusal) {
		return welcomeRefused(refusal.Reason, err)
	}
	if err != nil {
		return welcomeFile{}, fmt.Errorf("read the welcome message of %s: %w", domain.Name, err)
	}
	defer content.Close()
	read, err := io.ReadAll(content)
	if err != nil {
		return welcomeFile{}, fmt.Errorf("read the welcome message of %s: %w", domain.Name, err)
	}
	text, err := welcomeRule.Check(string(read))
	if err != nil {
		return welcomeFile{isFile: true}, nil
	}
	return welcomeFile{text: text, fits: true, isFile: true}, nil
}

// welcomeRefused is what stands where the welcome message is when the root service refused to
// read it with this code. A code that says nothing of the file is an error.
func welcomeRefused(code string, err error) (welcomeFile, error) {
	switch code {
	case rootapi.CodeMissing, rootapi.CodeNotFolder:
		return welcomeFile{fits: true}, nil
	case rootapi.CodeTooLarge:
		return welcomeFile{isFile: true}, nil
	case rootapi.CodeNotFile, rootapi.CodeOutside, rootapi.CodeDenied:
		return welcomeFile{}, nil
	case rootapi.CodeBusy:
		return welcomeFile{}, fmt.Errorf("read the welcome message: %w (%w)", sites.ErrBusy, err)
	}
	return welcomeFile{}, fmt.Errorf("read the welcome message: %w", err)
}

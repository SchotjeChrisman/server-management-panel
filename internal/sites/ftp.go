package sites

import (
	"context"
	"errors"

	"serverpanel/internal/steps"
)

// This file holds what the domains ask of the FTP accounts. Package ftp answers it; the program
// hands it over with UseFTP, so that this package does not know ftp.

// FTP gives the steps that keep the FTP accounts and the FTP server in step with a domain.
type FTP interface {
	// DomainRemoving returns the steps that take the FTP accounts of a domain off the server.
	// They run first in the domain's delete, while the root service still has its record, on a
	// domain that is marked not finished.
	DomainRemoving(ctx context.Context, domain Domain) ([]steps.Step, error)
	// SuspensionTurned returns the steps that have the FTP server follow a domain whose
	// suspended mark was turned; none when nothing changes for the FTP server.
	SuspensionTurned(ctx context.Context, domain Domain) ([]steps.Step, error)
}

// ftpRefused is what the page says when the root service refuses a step of the FTP accounts:
// its own words can be about the files of every account.
const ftpRefused = "The FTP server did not accept the change."

// ftpDidNotFollow is what the page says when the FTP server did not follow a change of a domain
// that is made all the same.
const ftpDidNotFollow = "The domain is changed, but the FTP server did not take the change; see Activity."

// UseFTP hands over what keeps the FTP accounts. It is called once, before the first job.
func (service *Service) UseFTP(ftp FTP) {
	service.ftp = ftp
}

// ftpSteps returns steps of the FTP accounts as steps of a job of this package.
func ftpSteps(list []steps.Step) []step {
	jobSteps := make([]step, len(list))
	for position, operation := range list {
		jobSteps[position] = step{Step: operation, refusalMeans: ftpRefused}
	}
	return jobSteps
}

// followOnFTP has the FTP server follow a domain whose suspension the web server has loaded, as
// a job of its own under the domain's name. When the FTP server does not take it the domain
// stays as it is now, and the FTP server keeps what it had until its next change or the next
// start of the panel.
func (service *Service) followOnFTP(ctx context.Context, domain Domain, watcher steps.Watcher) error {
	list, err := service.ftp.SuspensionTurned(ctx, domain)
	if err != nil || len(list) == 0 {
		return err
	}
	err = run(ctx, watcher, domain.Name, nil, ftpSteps(list)...)
	var failed *FailedError
	if errors.As(err, &failed) {
		failed.Reason = ftpDidNotFollow
	}
	return err
}

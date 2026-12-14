package main

import (
	"context"
	"fmt"
	"os"

	"serverpanel/internal/settings"
)

// setHostname sets the name the panel answers under, outright: whoever can write the database
// file is on the server and cannot be shut out of the panel by a wrong name. A name a site
// answers on is refused as on the Server card: the panel would hand its session cookie to that
// site. answeredBySite says whether one does. So is a name in a domain or pointer of an account
// that is not an admin, whose zone would answer for it; liesInAccountsDomain says whether it lies
// in one. The system's own hostname is not touched. A panel that is running reads the name when
// it starts.
func setHostname(ctx context.Context, settingsStore *settings.Store, answeredBySite, liesInAccountsDomain func(ctx context.Context, name string) (bool, error), hostname string) error {
	isOfSite, err := answeredBySite(ctx, hostname)
	if err != nil {
		return err
	}
	if isOfSite {
		return fmt.Errorf("%q is not taken as the hostname: a site on this server answers on it", hostname)
	}
	isInAccountsDomain, err := liesInAccountsDomain(ctx, hostname)
	if err != nil {
		return err
	}
	if isInAccountsDomain {
		return fmt.Errorf("%q is not taken as the hostname: it lies in a domain of an account on this server, whose zone would answer for it", hostname)
	}
	if err := settingsStore.SetHostname(ctx, hostname); err != nil {
		return fmt.Errorf("%q is not taken as the hostname: %w", hostname, err)
	}
	fmt.Fprintf(os.Stderr, "The panel's hostname is %s. Restart the panel to make it answer under that name: systemctl restart panel-web\n", hostname)
	return nil
}

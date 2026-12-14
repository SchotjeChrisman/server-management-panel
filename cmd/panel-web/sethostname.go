package main

import (
	"context"
	"fmt"
	"os"

	"serverpanel/internal/settings"
)

// setHostname sets the name the panel answers under, outright: whoever can write the database
// file is on the server and cannot be shut out of the panel by a wrong name. The system's own
// hostname is not touched. A panel that is running reads the name when it starts.
func setHostname(ctx context.Context, settingsStore *settings.Store, hostname string) error {
	if err := settingsStore.SetHostname(ctx, hostname); err != nil {
		return fmt.Errorf("%q is not taken as the hostname: %w", hostname, err)
	}
	fmt.Fprintf(os.Stderr, "The panel's hostname is %s. Restart the panel to make it answer under that name: systemctl restart panel-web\n", hostname)
	return nil
}

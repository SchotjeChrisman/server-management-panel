package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"serverpanel/internal/accounts"
)

// setPassword is the way back in after a lost password: it gives the account the password that is
// the first line of input. It works for whoever can write the database file.
func setPassword(ctx context.Context, service *accounts.Service, username string, input io.Reader) error {
	fmt.Fprintf(os.Stderr, "New password for %s (one line on standard input, shown as typed):\n", username)
	password, err := readPassword(input)
	if err != nil {
		return err
	}
	if err := service.SetPasswordOnServer(ctx, username, password); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "The password of %s is set. Its sessions have ended.\n", username)
	return nil
}

// readPassword returns the first line of input without its line end.
// Nothing else is taken away: spaces at either end belong to the password.
func readPassword(input io.Reader) (string, error) {
	line, err := bufio.NewReader(input).ReadString('\n')
	if err != nil && err != io.EOF {
		return "", fmt.Errorf("read the new password: %w", err)
	}
	return strings.TrimRight(line, "\r\n"), nil
}

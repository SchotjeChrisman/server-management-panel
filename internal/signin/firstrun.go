package signin

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"serverpanel/internal/accounts"
)

// SetupCodePath is where the setup code of first run is written on the server.
const SetupCodePath = "/var/lib/server-panel/setup-code"

// FieldSetupCode is the form field a wrong setup code belongs to.
const FieldSetupCode = "setup_code"

// The file is the program's own, so only it and root can read the code.
const setupCodeFileMode = 0o600

// FirstRun is the one-time creation of the first admin, guarded by a setup code in a file
// that only someone who is already on the server can read.
type FirstRun struct {
	accounts *accounts.Store
	service  *accounts.Service
	codePath string
}

func NewFirstRun(store *accounts.Store, service *accounts.Service, codePath string) *FirstRun {
	return &FirstRun{accounts: store, service: service, codePath: codePath}
}

// IsOpen says whether first run is still to be done: no account exists.
func (firstRun *FirstRun) IsOpen(ctx context.Context) (bool, error) {
	hasAccounts, err := firstRun.accounts.HasAccounts(ctx)
	return !hasAccounts, err
}

// Start is called once when the program starts. While first run is open it writes a fresh setup
// code to the file and returns true, for the caller to name the file in the log.
// Once an account exists it removes a file that was left behind.
func (firstRun *FirstRun) Start(ctx context.Context) (isOpen bool, err error) {
	isOpen, err = firstRun.IsOpen(ctx)
	if err != nil {
		return false, err
	}
	// Removed in both cases: a file that is already there would keep the mode it has.
	if err := firstRun.removeCode(); err != nil {
		return false, err
	}
	if !isOpen {
		return false, nil
	}
	file, err := os.OpenFile(firstRun.codePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, setupCodeFileMode)
	if err != nil {
		return false, fmt.Errorf("write the setup code: %w", err)
	}
	_, err = file.WriteString(rand.Text() + "\n")
	if err := errors.Join(err, file.Close()); err != nil {
		return false, fmt.Errorf("write the setup code: %w", err)
	}
	return true, nil
}

// CreateFirstAdmin handles the first-run form. It answers accounts.ErrAccountsExist when first
// run is over, and a FieldError on FieldSetupCode for a wrong code before it looks at anything else.
// An error that comes with an account means the admin exists but the code file could not be removed.
func (firstRun *FirstRun) CreateFirstAdmin(ctx context.Context, setupCode string, form accounts.NewAccount) (accounts.Account, error) {
	isOpen, err := firstRun.IsOpen(ctx)
	if err != nil {
		return accounts.Account{}, err
	}
	if !isOpen {
		return accounts.Account{}, accounts.ErrAccountsExist
	}
	isRightCode, err := firstRun.isSetupCode(setupCode)
	if err != nil {
		return accounts.Account{}, err
	}
	if !isRightCode {
		message := "This is not the setup code in the file " + firstRun.codePath + " on the server."
		return accounts.Account{}, &accounts.FieldError{Field: FieldSetupCode, Message: message}
	}
	admin, err := firstRun.service.CreateFirstAdmin(ctx, form)
	if err != nil {
		return accounts.Account{}, err
	}
	return admin, firstRun.removeCode()
}

// isSetupCode compares with the file as it is now. Without the file, or with an empty one,
// no code is right.
func (firstRun *FirstRun) isSetupCode(setupCode string) (bool, error) {
	content, err := os.ReadFile(firstRun.codePath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read the setup code: %w", err)
	}
	written := strings.TrimSpace(string(content))
	if written == "" {
		return false, nil
	}
	return subtle.ConstantTimeCompare([]byte(written), []byte(setupCode)) == 1, nil
}

func (firstRun *FirstRun) removeCode() error {
	err := os.Remove(firstRun.codePath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the setup code: %w", err)
	}
	return nil
}

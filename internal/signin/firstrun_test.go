package signin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"serverpanel/internal/accounts"
)

func readCode(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(content))
}

func wantSetupCodeError(t *testing.T, err error, why string) {
	t.Helper()
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != FieldSetupCode {
		t.Fatalf("%s: %v, want a FieldError on %s", why, err, FieldSetupCode)
	}
}

func TestFirstRun(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	panel := newPanel(t)
	codePath := filepath.Join(t.TempDir(), "setup-code")
	firstRun := NewFirstRun(panel.store, panel.service, codePath)
	form := formFor("boss", "")

	// A file left behind with a mode that lets everyone read it is replaced, not written into.
	if err := os.WriteFile(codePath, []byte("an old code\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	isOpen, err := firstRun.Start(ctx)
	if err != nil || !isOpen {
		t.Fatalf("Start without accounts: %v, %v", isOpen, err)
	}
	info, err := os.Stat(codePath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the setup code file has mode %o, want 600", info.Mode().Perm())
	}
	code := readCode(t, codePath)
	if len(code) < 26 || code == "an old code" {
		t.Errorf("the setup code is %q", code)
	}

	// Every start writes another code.
	if _, err := firstRun.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if again := readCode(t, codePath); again == code {
		t.Error("a second start wrote the same setup code")
	}
	code = readCode(t, codePath)

	_, err = firstRun.CreateFirstAdmin(ctx, "not the code", form)
	wantSetupCodeError(t, err, "a wrong code")
	_, err = firstRun.CreateFirstAdmin(ctx, "", form)
	wantSetupCodeError(t, err, "no code")
	_, err = firstRun.CreateFirstAdmin(ctx, code+" ", form)
	wantSetupCodeError(t, err, "the code with a space after it")
	if isOpen, _ := firstRun.IsOpen(ctx); !isOpen {
		t.Fatal("a wrong code closed first run")
	}

	// The code is checked before the form: a wrong form with the right code is about the form.
	_, err = firstRun.CreateFirstAdmin(ctx, code, accounts.NewAccount{Username: "boss", Email: "boss@example.com", Password: "short"})
	var fieldError *accounts.FieldError
	if !errors.As(err, &fieldError) || fieldError.Field != accounts.FieldPassword {
		t.Fatalf("a short password with the right code: %v, want a FieldError on the password", err)
	}

	// When the root service fails, first run stays open with the same code.
	panel.systemUsers.failCreate = true
	if _, err := firstRun.CreateFirstAdmin(ctx, code, form); !errors.Is(err, errRootService) {
		t.Fatalf("with a failing root service: %v", err)
	}
	panel.systemUsers.failCreate = false
	if isOpen, _ := firstRun.IsOpen(ctx); !isOpen || readCode(t, codePath) != code {
		t.Fatal("a failed creation closed first run or changed the code")
	}

	admin, err := firstRun.CreateFirstAdmin(ctx, code, form)
	if err != nil {
		t.Fatal(err)
	}
	if admin.Username != "boss" || admin.Role != accounts.RoleAdmin || admin.NotFinished {
		t.Errorf("the first admin is %+v", admin)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the setup code file is still there: %v", err)
	}
	if isOpen, _ := firstRun.IsOpen(ctx); isOpen {
		t.Error("first run is still open")
	}

	if _, err := firstRun.CreateFirstAdmin(ctx, code, formFor("other", "")); err != accounts.ErrAccountsExist {
		t.Errorf("a second first run: %v, want ErrAccountsExist", err)
	}

	// A start with accounts writes no code and removes one that was left behind.
	if err := os.WriteFile(codePath, []byte(code+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	isOpen, err = firstRun.Start(ctx)
	if err != nil || isOpen {
		t.Fatalf("Start with an account: %v, %v", isOpen, err)
	}
	if _, err := os.Stat(codePath); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the setup code file was not removed: %v", err)
	}
}

func TestFirstRunWithoutACodeFile(t *testing.T) {
	ctx := context.Background()
	panel := newPanel(t)
	codePath := filepath.Join(t.TempDir(), "setup-code")
	firstRun := NewFirstRun(panel.store, panel.service, codePath)

	_, err := firstRun.CreateFirstAdmin(ctx, "", formFor("boss", ""))
	wantSetupCodeError(t, err, "no file and no code")

	// An empty file must not make the empty code the right one.
	if err := os.WriteFile(codePath, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = firstRun.CreateFirstAdmin(ctx, "", formFor("boss", ""))
	wantSetupCodeError(t, err, "an empty file and no code")

	// A code file that cannot be written is an error of Start, not a silent first run without a code.
	unwritable := NewFirstRun(panel.store, panel.service, filepath.Join(t.TempDir(), "no-such-folder", "setup-code"))
	if _, err := unwritable.Start(ctx); err == nil {
		t.Error("Start wrote a setup code into a folder that does not exist")
	}
}

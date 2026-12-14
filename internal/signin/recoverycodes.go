package signin

import (
	"context"
	"crypto/rand"
	"fmt"
	"strings"
)

const (
	// RecoveryCodeCount is how many recovery codes an account is given at a time.
	RecoveryCodeCount = 10

	recoveryCodeLength = 10
	recoveryCodeGroup  = recoveryCodeLength / 2
)

// replaceRecoveryCodes gives the account a fresh set of recovery codes in place of the ones it
// had, and returns them as they are shown, once: two groups of five with a hyphen. The database
// keeps only each code's SHA-256.
func replaceRecoveryCodes(ctx context.Context, database executor, username string) ([]string, error) {
	if _, err := database.ExecContext(ctx, "DELETE FROM recovery_codes WHERE username = ?", username); err != nil {
		return nil, fmt.Errorf("remove the old recovery codes: %w", err)
	}
	var shown []string
	for range RecoveryCodeCount {
		code := newRecoveryCode()
		const statement = "INSERT INTO recovery_codes (username, code_hash, used) VALUES (?, ?, 0)"
		if _, err := database.ExecContext(ctx, statement, username, hashOf(code)); err != nil {
			return nil, fmt.Errorf("write a recovery code: %w", err)
		}
		shown = append(shown, code[:recoveryCodeGroup]+"-"+code[recoveryCodeGroup:])
	}
	return shown, nil
}

// newRecoveryCode returns ten random characters of a-z and 2-7: rand.Text is base32, five
// random bits a character, in upper case.
func newRecoveryCode() string {
	return strings.ToLower(rand.Text()[:recoveryCodeLength])
}

// useRecoveryCode says whether typed is a recovery code of the account that was not used yet,
// and uses it up. The hyphen and spaces are taken out; the rest must be as it was shown. Marking
// it used is one statement, so of two requests with one code only one is taken.
func (sessions *Sessions) useRecoveryCode(ctx context.Context, username, typed string) (bool, error) {
	code := strings.NewReplacer("-", "", " ", "").Replace(typed)
	const statement = "UPDATE recovery_codes SET used = 1 WHERE username = ? AND code_hash = ? AND used = 0"
	wasUnused, err := changedARow(sessions.database.ExecContext(ctx, statement, username, hashOf(code)))
	if err != nil {
		return false, fmt.Errorf("use the recovery code: %w", err)
	}
	return wasUnused, nil
}

func (sessions *Sessions) recoveryCodesLeft(ctx context.Context, username string) (int, error) {
	const query = "SELECT COUNT(*) FROM recovery_codes WHERE username = ? AND used = 0"
	var left int
	if err := sessions.database.QueryRowContext(ctx, query, username).Scan(&left); err != nil {
		return 0, fmt.Errorf("count the recovery codes: %w", err)
	}
	return left, nil
}

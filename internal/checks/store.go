package checks

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
)

// ErrNoCheck means no check has the number.
var ErrNoCheck = errors.New("no such check")

// Add stores a new check of the owner from what its form posted, within the caps: 100 checks of
// Admin level, 5 for each domain of a user. It is due at once.
func (service *Service) Add(ctx context.Context, owner Owner, kind monitorrules.Kind, typed url.Values) (Check, error) {
	sites, err := service.reach.Sites(ctx)
	if err != nil {
		return Check{}, err
	}
	check, err := service.read(form{owner: owner, kind: kind, typed: typed, sites: sites, isNamed: true})
	if err != nil {
		return Check{}, err
	}
	check.Made = service.now()
	ofSameOwner, most, refusal := "username IS NULL", monitorrules.MaxAdminChecks, "There are %d checks of Admin level already. Delete one before you add another."
	if owner.IsUser() {
		ofSameOwner, most, refusal = "domain = ?2", monitorrules.MaxChecksPerDomain, "This site has %d checks already. Delete one before you add another."
	}
	result, err := service.database.ExecContext(ctx, `
		INSERT INTO checks (username, domain, name, kind, scheme, host, port, path, record_type, expected_answer, expected_status,
			page_text, seconds, every, failures_for_down, warns_of_certificate, made)
		SELECT ?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17
		WHERE (SELECT COUNT(*) FROM checks WHERE `+ofSameOwner+`) < ?18`,
		nullWhenEmpty(owner.Username), nullWhenEmpty(owner.Domain), check.Name, string(check.Kind), check.Address.Scheme,
		check.Address.Host, check.Address.Port, check.Address.Path, check.RecordType, check.ExpectedAnswer, check.ExpectedStatus,
		check.PageText, check.Seconds, check.Every, check.FailuresForDown, check.WarnsOfCertificate, check.Made.Unix(), most)
	if err != nil {
		return Check{}, fmt.Errorf("add check %s: %w", check.Name, err)
	}
	added, err := result.RowsAffected()
	if err != nil {
		return Check{}, err
	}
	if added == 0 {
		return Check{}, &accounts.FieldError{Message: fmt.Sprintf(refusal, most)}
	}
	check.Number, err = result.LastInsertId()
	return check, err
}

// Save changes a check from what its form posted. It keeps its owner, its kind and what the
// runner keeps of it.
func (service *Service) Save(ctx context.Context, check Check, typed url.Values) (Check, error) {
	sites, err := service.reach.Sites(ctx)
	if err != nil {
		return Check{}, err
	}
	saved, err := service.read(form{owner: check.Owner, kind: check.Kind, typed: typed, sites: sites, isNamed: true})
	if err != nil {
		return Check{}, err
	}
	_, err = service.database.ExecContext(ctx, `
		UPDATE checks SET name = ?, scheme = ?, host = ?, port = ?, path = ?, record_type = ?, expected_answer = ?, expected_status = ?,
			page_text = ?, seconds = ?, every = ?, failures_for_down = ?, warns_of_certificate = ?
		WHERE number = ?`,
		saved.Name, saved.Address.Scheme, saved.Address.Host, saved.Address.Port, saved.Address.Path, saved.RecordType,
		saved.ExpectedAnswer, saved.ExpectedStatus, saved.PageText, saved.Seconds, saved.Every, saved.FailuresForDown,
		saved.WarnsOfCertificate, check.Number)
	if err != nil {
		return Check{}, fmt.Errorf("save check %s: %w", saved.Name, err)
	}
	saved.Number, saved.Made, saved.IsPaused, saved.State = check.Number, check.Made, check.IsPaused, check.State
	return saved, nil
}

// SwitchPause pauses a check or lets it run again, and returns it as it is now. A paused check
// is not run and counts as neither up nor down, so pausing ends its outage.
func (service *Service) SwitchPause(ctx context.Context, check Check) (Check, error) {
	transaction, err := service.database.BeginTx(ctx, nil)
	if err != nil {
		return Check{}, err
	}
	defer transaction.Rollback()
	if !check.IsPaused {
		if _, err := transaction.ExecContext(ctx, "UPDATE check_outages SET ended = ? WHERE check_number = ? AND ended IS NULL", service.now().Unix(), check.Number); err != nil {
			return Check{}, fmt.Errorf("end the outage of check %s: %w", check.Name, err)
		}
	}
	if _, err := transaction.ExecContext(ctx, "UPDATE checks SET paused = NOT paused, failures_in_row = 0, down_since = 0 WHERE number = ?", check.Number); err != nil {
		return Check{}, fmt.Errorf("pause check %s: %w", check.Name, err)
	}
	if err := transaction.Commit(); err != nil {
		return Check{}, err
	}
	check.IsPaused = !check.IsPaused
	check.State.FailuresInRow, check.State.DownSince = 0, time.Time{}
	return check, nil
}

// Delete removes a check with its runs and outages.
func (service *Service) Delete(ctx context.Context, check Check) error {
	if _, err := service.database.ExecContext(ctx, "DELETE FROM checks WHERE number = ?", check.Number); err != nil {
		return fmt.Errorf("delete check %s: %w", check.Name, err)
	}
	return nil
}

// Numbered returns the check with the number, or ErrNoCheck.
func (service *Service) Numbered(ctx context.Context, number int64) (Check, error) {
	check, err := scanCheck(service.database.QueryRowContext(ctx, "SELECT "+checkColumns+" FROM checks WHERE number = ?", number))
	if errors.Is(err, sql.ErrNoRows) {
		return Check{}, ErrNoCheck
	}
	if err != nil {
		return Check{}, fmt.Errorf("read check %d: %w", number, err)
	}
	return check, nil
}

// All returns every check: those of Admin level first, then the users', each in the order they
// were made.
func (service *Service) All(ctx context.Context) ([]Check, error) {
	return service.query(ctx, "SELECT "+checkColumns+" FROM checks ORDER BY username IS NOT NULL, number")
}

// OfDomain returns the checks of a user's domain in the order they were made.
func (service *Service) OfDomain(ctx context.Context, domain string) ([]Check, error) {
	return service.query(ctx, "SELECT "+checkColumns+" FROM checks WHERE domain = ? ORDER BY number", domain)
}

func (service *Service) query(ctx context.Context, query string, values ...any) ([]Check, error) {
	rows, err := service.database.QueryContext(ctx, query, values...)
	if err != nil {
		return nil, fmt.Errorf("read the checks: %w", err)
	}
	defer rows.Close()
	var checks []Check
	for rows.Next() {
		check, err := scanCheck(rows)
		if err != nil {
			return nil, fmt.Errorf("read a check: %w", err)
		}
		checks = append(checks, check)
	}
	return checks, rows.Err()
}

// IsMailOn says whether an account gets mail when its checks go down and answer again; it does
// until it says otherwise.
func (service *Service) IsMailOn(ctx context.Context, username string) (bool, error) {
	var isOff bool
	err := service.database.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM check_mail_off WHERE username = ?)", username).Scan(&isOff)
	if err != nil {
		return false, fmt.Errorf("read whether %s gets check mail: %w", username, err)
	}
	return !isOff, nil
}

// SetMail turns an account's mail about its checks on or off.
func (service *Service) SetMail(ctx context.Context, username string, isOn bool) error {
	statement := "INSERT INTO check_mail_off (username) VALUES (?) ON CONFLICT DO NOTHING"
	if isOn {
		statement = "DELETE FROM check_mail_off WHERE username = ?"
	}
	if _, err := service.database.ExecContext(ctx, statement, username); err != nil {
		return fmt.Errorf("set the check mail of %s: %w", username, err)
	}
	return nil
}

func nullWhenEmpty(text string) any {
	if text == "" {
		return nil
	}
	return text
}

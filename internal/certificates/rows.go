package certificates

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"serverpanel/internal/rootapi"
)

// Where a domain's pair came from, as its row says.
const (
	SourceNone        = ""
	SourceLetsEncrypt = "lets_encrypt"
	SourceSelfSigned  = "self_signed"
	SourcePasted      = "pasted"
)

// Row is what the panel notes of one domain's own certificate: the pair in the store, and the
// request that waits.
type Row struct {
	Source string
	// Facts are those of the pair in the store; zero while Source is SourceNone.
	Facts rootapi.CertificateFacts
	// RequestText is the waiting request as PEM text, which is public, and RequestMade the
	// moment it was made; empty while none waits.
	RequestText string
	RequestMade time.Time
	// Try is the last request to Let's Encrypt for the domain; zero while there was none.
	Try Try
}

// Try is what the panel notes of the last request to Let's Encrypt for a domain.
type Try struct {
	Moment    time.Time
	HasFailed bool
	// Output says why a try failed: certbot's last lines, or why it was not sent.
	Output []string
	// LeftOut are the names of the domain that were not asked for, since they did not point at
	// the server.
	LeftOut []string
}

// HasPair says whether the domain has a pair of its own in the store.
func (row Row) HasPair() bool {
	return row.Source != SourceNone
}

// HasRequest says whether a certificate request of the domain waits.
func (row Row) HasRequest() bool {
	return row.RequestText != ""
}

const (
	factColumns = "fingerprint, issued_by, names, valid_from, valid_until, self_signed, authority_count"
	tryColumns  = "tried, try_failed, try_output, left_out"
)

// RowOf returns the row of a domain; one that has none has nothing of its own.
func (service *Service) RowOf(ctx context.Context, domain string) (Row, error) {
	var row Row
	var names, tryOutput, leftOut string
	var requestMade, tried int64
	err := service.database.QueryRowContext(ctx, "SELECT source, "+factColumns+", request_text, request_made, "+tryColumns+" FROM certificates WHERE domain = ?", domain).Scan(
		&row.Source, &row.Facts.Fingerprint, &row.Facts.IssuedBy, &names, &row.Facts.ValidFromUnix, &row.Facts.ValidUntilUnix,
		&row.Facts.IsSelfSigned, &row.Facts.AuthorityCount, &row.RequestText, &requestMade, &tried, &row.Try.HasFailed, &tryOutput, &leftOut)
	if errors.Is(err, sql.ErrNoRows) {
		return Row{}, nil
	}
	if err != nil {
		return Row{}, err
	}
	row.Facts.Names = namesOfColumn(names)
	if row.HasRequest() {
		row.RequestMade = time.Unix(requestMade, 0)
	}
	if tried != 0 {
		row.Try.Moment = time.Unix(tried, 0)
	}
	row.Try.Output, row.Try.LeftOut = namesOfColumn(tryOutput), namesOfColumn(leftOut)
	return row, nil
}

// joinNames writes names, or the lines of an output, as a column holds them, one per line.
func joinNames(names []string) string {
	return strings.Join(names, "\n")
}

// namesOfColumn reads the names, or the lines of an output, a column holds one per line.
func namesOfColumn(names string) []string {
	if names == "" {
		return nil
	}
	return strings.Split(names, "\n")
}

// notePair writes the source and facts of the pair the store holds for a domain now; SourceNone
// with zero facts says it holds none. A waiting request stays noted.
func (service *Service) notePair(ctx context.Context, domain, source string, facts rootapi.CertificateFacts) error {
	if err := service.ensureRow(ctx, domain); err != nil {
		return err
	}
	_, err := service.database.ExecContext(ctx, `UPDATE certificates SET source = ?, fingerprint = ?, issued_by = ?, names = ?,
		valid_from = ?, valid_until = ?, self_signed = ?, authority_count = ? WHERE domain = ?`,
		source, facts.Fingerprint, facts.IssuedBy, joinNames(facts.Names), facts.ValidFromUnix, facts.ValidUntilUnix,
		facts.IsSelfSigned, facts.AuthorityCount, domain)
	return err
}

// noteRequest writes the request that waits for a domain now; an empty text says none waits.
func (service *Service) noteRequest(ctx context.Context, domain, text string, made time.Time) error {
	if err := service.ensureRow(ctx, domain); err != nil {
		return err
	}
	var madeUnix int64
	if text != "" {
		madeUnix = made.Unix()
	}
	_, err := service.database.ExecContext(ctx, "UPDATE certificates SET request_text = ?, request_made = ? WHERE domain = ?", text, madeUnix, domain)
	return err
}

// noteTry writes the last request to Let's Encrypt for a domain.
func (service *Service) noteTry(ctx context.Context, domain string, try Try) error {
	if err := service.ensureRow(ctx, domain); err != nil {
		return err
	}
	_, err := service.database.ExecContext(ctx, "UPDATE certificates SET tried = ?, try_failed = ?, try_output = ?, left_out = ? WHERE domain = ?",
		try.Moment.Unix(), try.HasFailed, joinNames(try.Output), joinNames(try.LeftOut), domain)
	return err
}

// ensureRow gives a domain a row that holds nothing yet, unless it has one.
func (service *Service) ensureRow(ctx context.Context, domain string) error {
	_, err := service.database.ExecContext(ctx, `INSERT INTO certificates (domain, source, `+factColumns+`, request_text, request_made)
		VALUES (?, '', '', '', '', 0, 0, 0, 0, '', 0) ON CONFLICT (domain) DO NOTHING`, domain)
	return err
}

package backupfile

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
)

// Choice is what one restore may write: the ticked parts, and what the root service allowed for
// the job. Every name in it has passed its rule.
type Choice struct {
	Parts   []string
	Domains []string
	// Mailboxes are, per domain, the names in its mailboxes file at the moment of the restore.
	Mailboxes map[string][]string
	Databases []string
	// Import hands the SQL of a database's dump to the database client and answers how that
	// ended.
	Import func(ctx context.Context, database string, sql io.Reader) error
}

// RestoreResult says what a restore wrote and what it skipped, by reason.
type RestoreResult struct {
	Files, Folders, Links int
	// WrongTypes are hard links, devices, FIFOs and every other type but folder, file and link.
	WrongTypes Tally
	BadNames   Tally
	// Outside are entries outside the chosen parts.
	Outside Tally
	// Clashes are names that are a folder now and a file or link in the backup, or the other
	// way round; they are left as they are.
	Clashes Tally
	// Refused are entries that could not be written: a link or no folder on the way, a link
	// text over its cap, a sealed part over its cap, or a refusal of the system.
	Refused   Tally
	Databases []DatabaseImport
	// Sealed is the sealed part, for the root service alone; nil when the backup has none.
	Sealed []byte
	Ending Ending
}

// DatabaseImport is how the import of one database's dump ended; Err nil is well.
type DatabaseImport struct {
	Name string
	Err  error
}

// Ending says why a restore ended. A restore that ended early keeps what it wrote up to there.
type Ending int

const (
	EndedWhole Ending = iota
	EndedAtEntryCap
	EndedAtByteCap
	// EndedBroken is a gzip stream or archive that broke.
	EndedBroken
)

var (
	errAtByteCap = errors.New("the restore reached its byte cap")
	errBroken    = errors.New("the backup file broke")
)

// ManifestOf reads the manifest of a backup file: the first entry must be a regular file named
// panel.json of at most its cap.
func ManifestOf(file io.Reader) ([]byte, error) {
	_, manifest, err := openBackup(file)
	return manifest, err
}

func openBackup(file io.Reader) (*tar.Reader, []byte, error) {
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return nil, nil, ErrNotBackup
	}
	archive := tar.NewReader(compressed)
	header, err := archive.Next()
	if err != nil || header.Typeflag != tar.TypeReg || header.Name != manifestName || header.Size > MaxManifestBytes {
		return nil, nil, ErrNotBackup
	}
	manifest, err := io.ReadAll(archive)
	if err != nil {
		return nil, nil, ErrNotBackup
	}
	return archive, manifest, nil
}

type limits struct {
	entries int
	bytes   int64
}

// Restore writes the entries of a backup file that the choice takes into the home, hands each
// chosen database's dump to the import and keeps the sealed part. It checks every entry before
// it uses it; an error is a file that is no backup, or ctx that ended.
func Restore(ctx context.Context, file io.Reader, home *os.Root, choice Choice) (RestoreResult, error) {
	return restore(ctx, file, home, choice, limits{entries: MaxEntries, bytes: MaxRestoredBytes})
}

func restore(ctx context.Context, file io.Reader, home *os.Root, choice Choice, caps limits) (RestoreResult, error) {
	archive, _, err := openBackup(file)
	if err != nil {
		return RestoreResult{}, err
	}
	restorer := &restorer{
		home: home, choice: choice, parts: tickedOf(choice.Parts),
		bytesLeft: caps.bytes, knownFolders: make(map[string]bool),
	}
	const manifestEntries = 1
	for entries := manifestEntries; ; entries++ {
		header, err := archive.Next()
		if errors.Is(err, io.EOF) {
			return restorer.result, nil
		}
		if err != nil {
			return restorer.ended(EndedBroken), nil
		}
		if entries == caps.entries {
			return restorer.ended(EndedAtEntryCap), nil
		}
		err = restorer.take(ctx, archive, header)
		switch {
		case errors.Is(err, errBroken):
			return restorer.ended(EndedBroken), nil
		case errors.Is(err, errAtByteCap):
			return restorer.ended(EndedAtByteCap), nil
		case err != nil:
			return restorer.result, err
		}
	}
}

type restorer struct {
	home      *os.Root
	choice    Choice
	parts     ticked
	bytesLeft int64
	// knownFolders are folders of the home seen to be folders and no links, so an entry under
	// them is not checked again.
	knownFolders map[string]bool
	result       RestoreResult
}

func (restorer *restorer) ended(ending Ending) RestoreResult {
	restorer.result.Ending = ending
	return restorer.result
}

// take checks one entry and uses it: its type, its name, where it lies, and the way to it.
func (restorer *restorer) take(ctx context.Context, archive *tar.Reader, header *tar.Header) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	name := header.Name
	switch header.Typeflag {
	case tar.TypeDir:
		name = strings.TrimSuffix(name, nameSeparator)
	case tar.TypeReg, tar.TypeSymlink:
	default:
		restorer.result.WrongTypes.add(name)
		return nil
	}
	names, isEntryName := namesOf(name)
	if !isEntryName {
		restorer.result.BadNames.add(name)
		return nil
	}
	if header.Typeflag == tar.TypeReg {
		if name == sealedName {
			return restorer.keepSealed(archive, header)
		}
		if database, isChosen := restorer.chosenDatabase(names); isChosen {
			return restorer.importDatabase(ctx, archive, database)
		}
	}
	placing := restorer.parts.placingOf(names, restorer.isAllowed)
	if placing == outside || (placing == onTheWay && header.Typeflag != tar.TypeDir) {
		restorer.result.Outside.add(name)
		return nil
	}
	if !restorer.leadsThroughFolders(names) {
		restorer.result.Refused.add(name)
		return nil
	}
	switch header.Typeflag {
	case tar.TypeDir:
		restorer.writeFolder(name, header)
		return nil
	case tar.TypeReg:
		return restorer.writeFile(ctx, archive, name, header)
	}
	restorer.writeLink(name, header)
	return nil
}

// isAllowed says whether a domain is one of the request and a mail folder one of a mailbox.
func (restorer *restorer) isAllowed(names []string) bool {
	domain := names[1]
	if len(names) == 2 {
		return slices.Contains(restorer.choice.Domains, domain)
	}
	return slices.Contains(restorer.choice.Mailboxes[domain], names[3])
}

// chosenDatabase says whether names are databases/<database>.sql.gz of a chosen database.
func (restorer *restorer) chosenDatabase(names []string) (string, bool) {
	if len(names) != 2 || names[0] != databasesFolder || !slices.Contains(restorer.choice.Parts, PartDatabases) {
		return "", false
	}
	database, hasEnding := strings.CutSuffix(names[1], databaseEnding)
	return database, hasEnding && slices.Contains(restorer.choice.Databases, database)
}

func (restorer *restorer) keepSealed(archive *tar.Reader, header *tar.Header) error {
	if header.Size > MaxSealedBytes {
		restorer.result.Refused.add(sealedName)
		return nil
	}
	sealed, err := io.ReadAll(archive)
	if err != nil {
		return errors.Join(errBroken, err)
	}
	restorer.result.Sealed = sealed
	return nil
}

// importDatabase hands the unpacked SQL to the import, its bytes counted toward the byte cap.
// A dump that is no gzip, or that the client stops at, is that database's result; an archive
// that breaks underneath ends the restore.
func (restorer *restorer) importDatabase(ctx context.Context, archive *tar.Reader, database string) error {
	underneath := &watchedReader{reader: archive}
	budget := &budgetReader{left: restorer.bytesLeft}
	sql, err := gzip.NewReader(underneath)
	if err == nil {
		budget.reader = sql
		err = restorer.choice.Import(ctx, database, budget)
	}
	restorer.bytesLeft = budget.left
	switch {
	case underneath.err != nil:
		return errors.Join(errBroken, underneath.err)
	case budget.isSpent:
		return errAtByteCap
	case ctx.Err() != nil:
		return ctx.Err()
	}
	restorer.result.Databases = append(restorer.result.Databases, DatabaseImport{Name: database, Err: err})
	return nil
}

// watchedReader keeps the first error of its reader other than the end.
type watchedReader struct {
	reader io.Reader
	err    error
}

func (watched *watchedReader) Read(buffer []byte) (int, error) {
	count, err := watched.reader.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) && watched.err == nil {
		watched.err = err
	}
	return count, err
}

// budgetReader hands on at most left bytes and then fails.
type budgetReader struct {
	reader  io.Reader
	left    int64
	isSpent bool
}

func (budget *budgetReader) Read(buffer []byte) (int, error) {
	count, err := budget.reader.Read(buffer)
	if int64(count) > budget.left {
		count = int(budget.left)
		budget.left = 0
		budget.isSpent = true
		return count, errAtByteCap
	}
	budget.left -= int64(count)
	return count, err
}

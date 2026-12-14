package rootservice

import (
	"errors"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
)

// The account-work copy's part of the mail operations: the mail folders in the home, which Exim
// writes as the account. Each folder is counted from the home, "" being the home itself.

const (
	// maildirsizeFile is where Exim counts what a Maildir holds: a first line with the limit,
	// then a line of bytes and messages per change.
	maildirsizeFile     = "Maildir/maildirsize"
	maxMaildirsizeBytes = 65536
)

func removeMailFolders(home *os.Root, folders []string) error {
	for _, folder := range folders {
		if err := removeTree(home, folder); err != nil {
			return err
		}
	}
	return nil
}

// readMailUsage returns per folder the bytes its maildirsize file counts: 0 without the file, and
// no entry for a file that is not as Exim writes it.
func readMailUsage(home *os.Root, folders []string) map[string]int64 {
	usage := map[string]int64{}
	for _, folder := range folders {
		if bytes, isCounted := readMaildirsize(home, path.Join(folder, maildirsizeFile)); isCounted {
			usage[folder] = bytes
		}
	}
	return usage
}

// readMaildirsize reads only a regular file within the size, and nothing at all of anything else
// the account put there: a pipe would never end.
func readMaildirsize(home *os.Root, name string) (bytes int64, isCounted bool) {
	info, err := home.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, true
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxMaildirsizeBytes {
		return 0, false
	}
	file, err := home.Open(name)
	if err != nil {
		return 0, false
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxMaildirsizeBytes+1))
	if err != nil || len(content) > maxMaildirsizeBytes {
		return 0, false
	}
	return maildirsizeBytes(string(content))
}

// maildirsizeBytes sums the bytes of a maildirsize file: after the first line, each line is two
// whole numbers, bytes and messages, each with or without a minus sign.
func maildirsizeBytes(content string) (sum int64, isCounted bool) {
	if content == "" {
		return 0, false
	}
	lines := strings.Split(strings.TrimSuffix(content, "\n"), "\n")
	for _, line := range lines[1:] {
		numbers := strings.Fields(line)
		if len(numbers) != 2 || !isWholeNumber(numbers[1]) {
			return 0, false
		}
		bytes, err := strconv.ParseInt(numbers[0], 10, 64)
		if err != nil || !isWholeNumber(numbers[0]) || addOverflows(sum, bytes) {
			return 0, false
		}
		sum += bytes
	}
	return sum, true
}

// isWholeNumber says whether the text is digits with or without a minus sign in front.
func isWholeNumber(text string) bool {
	digits := strings.TrimPrefix(text, "-")
	return digits != "" && strings.Trim(digits, "0123456789") == ""
}

func addOverflows(sum, added int64) bool {
	return (added > 0 && sum > math.MaxInt64-added) || (added < 0 && sum < math.MinInt64-added)
}

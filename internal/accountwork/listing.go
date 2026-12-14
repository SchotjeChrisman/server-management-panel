package accountwork

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"syscall"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

const (
	// entriesPerRead bounds how much of a folder is in memory at a time while it is read.
	entriesPerRead = 1000
	// entriesLineOverhead is what a line of entries holds besides the entries and their commas:
	// {"entries":[]} and the newline.
	entriesLineOverhead = len(`{"entries":[]}`) + 1
)

// listFolder is the copy's side of list_folder: the answer that the folder is there, lines of
// entries each filled up to the cap, and the end with what was not listed. An entry whose name
// breaks the rule of a file name is counted instead of listed.
func listFolder(ctx context.Context, home *os.Root, fields rootapi.PathFields, lines *rootapi.Lines) error {
	folder, err := home.OpenFile(pathOrHome(fields.Path), os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	defer folder.Close()
	if err := lines.Write(rootapi.Answer{OK: true}); err != nil {
		return err
	}
	end, err := sendEntries(ctx, home, fields.Path, folder, lines)
	if err != nil {
		return errors.Join(err, refuse(lines, codeOf(err)))
	}
	return lines.Write(answerOfEnd(end))
}

func answerOfEnd(end rootapi.ListingEnd) rootapi.Answer {
	answer := answerWith(end)
	answer.End = true
	return answer
}

// sendEntries reads at most filerules.MaxListedEntries entries of the folder and sends them.
func sendEntries(ctx context.Context, home *os.Root, folderPath string, folder *os.File, lines *rootapi.Lines) (rootapi.ListingEnd, error) {
	var end rootapi.ListingEnd
	batch := entriesBatch{lines: lines}
	read := 0
	for read < filerules.MaxListedEntries {
		if err := ctx.Err(); err != nil {
			return end, err
		}
		entries, readErr := folder.ReadDir(min(entriesPerRead, filerules.MaxListedEntries-read))
		read += len(entries)
		for _, entry := range entries {
			if !filerules.IsFileName(entry.Name()) {
				end.Unshown++
				continue
			}
			info, err := home.Lstat(path.Join(folderPath, entry.Name()))
			// Removed since the folder was read.
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return end, err
			}
			if err := batch.add(entryOf(entry.Name(), info)); err != nil {
				return end, err
			}
		}
		if errors.Is(readErr, io.EOF) {
			return end, batch.send()
		}
		if readErr != nil {
			return end, readErr
		}
	}
	oneMore, err := folder.ReadDir(1)
	if err != nil && !errors.Is(err, io.EOF) {
		return end, err
	}
	end.More = len(oneMore) > 0
	return end, batch.send()
}

func entryOf(name string, info fs.FileInfo) rootapi.Entry {
	return rootapi.Entry{
		Name:         name,
		Kind:         kindOf(info.Mode()),
		Size:         info.Size(),
		Mode:         filerules.ShowPermission(info.Mode()),
		ModifiedUnix: info.ModTime().Unix(),
	}
}

func kindOf(mode fs.FileMode) string {
	switch {
	case mode.IsDir():
		return rootapi.KindFolder
	case mode.IsRegular():
		return rootapi.KindFile
	case mode&fs.ModeSymlink != 0:
		return rootapi.KindLink
	}
	return rootapi.KindSpecial
}

// entriesBatch gathers entries into a line until the next one would not fit.
type entriesBatch struct {
	lines   *rootapi.Lines
	entries []rootapi.Entry
	bytes   int
}

func (batch *entriesBatch) add(entry rootapi.Entry) error {
	encoded, err := json.Marshal(entry)
	if err != nil {
		return err
	}
	const comma = 1
	if batch.bytes+comma+len(encoded) > rootapi.MaxLineBytes-entriesLineOverhead {
		if err := batch.send(); err != nil {
			return err
		}
	}
	batch.entries = append(batch.entries, entry)
	batch.bytes += comma + len(encoded)
	return nil
}

func (batch *entriesBatch) send() error {
	if len(batch.entries) == 0 {
		return nil
	}
	err := batch.lines.Write(rootapi.Line{Entries: batch.entries})
	batch.entries = nil
	batch.bytes = 0
	return err
}

// pathOrHome is the name os.Root takes for a path; the empty path is the home itself.
func pathOrHome(path string) string {
	if path == "" {
		return "."
	}
	return path
}

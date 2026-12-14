package accountwork

import (
	"errors"
	"io/fs"
	"os"
	"path"

	"serverpanel/internal/rootapi"
)

// writeFile is the copy's side of write_file. It answers that it is ready, writes the pieces to a
// temporary file and gives it the name, over a file of that name, only after the last line. On
// anything else (a line that is no piece, a piece over the cap, more bytes than the request's
// cap, the input closed) the temporary file is removed and the name keeps what it had.
func writeFile(home *os.Root, fields rootapi.WriteFileFields, lines *rootapi.Lines) error {
	target := path.Join(fields.Folder, fields.Name)
	mode, err := modeOfReplaced(home, target)
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	file, temporary, err := createTemporary(home, fields.Folder)
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	if err := lines.Write(rootapi.Answer{OK: true}); err != nil {
		return errors.Join(err, file.Close(), home.Remove(temporary))
	}
	err = receive(file, fields.MaxBytes, lines)
	err = errors.Join(err, file.Chmod(mode), file.Close())
	if err == nil {
		err = home.Rename(temporary, target)
	}
	if err != nil {
		// The answer is written last: the root service may be gone, and then writing ends the copy.
		removeErr := home.Remove(temporary)
		return errors.Join(removeErr, refuse(lines, codeOf(err)))
	}
	return lines.Write(rootapi.Answer{OK: true})
}

// modeOfReplaced is the mode the written file gets: that of the file it replaces, or 0644. A
// name that is there must be a regular file.
func modeOfReplaced(home *os.Root, target string) (fs.FileMode, error) {
	info, err := home.Lstat(target)
	if errors.Is(err, fs.ErrNotExist) {
		return newFileMode, nil
	}
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() {
		return 0, codeError(rootapi.CodeNotFile)
	}
	return info.Mode().Perm(), nil
}

// receive writes the pieces of the lines until the last one.
func receive(file *os.File, maxBytes int64, lines *rootapi.Lines) error {
	var written int64
	for {
		var line rootapi.Line
		if err := lines.Read(&line); err != nil {
			return err
		}
		if line.IsEnd() {
			return nil
		}
		if !line.IsPiece() || len(line.Data) > rootapi.MaxPieceBytes {
			return errors.New("a line that is no piece")
		}
		written += int64(len(line.Data))
		if written > maxBytes {
			return codeError(rootapi.CodeTooLarge)
		}
		if _, err := file.Write(line.Data); err != nil {
			return err
		}
	}
}

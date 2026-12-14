package accountwork

import (
	"context"
	"errors"
	"io"
	"os"

	"serverpanel/internal/filerules"
	"serverpanel/internal/rootapi"
)

// readFile is the copy's side of read_file: the header with the size and mode, then the content in
// pieces, then the end. A file that turns out shorter than its header said ends with "changed".
func readFile(ctx context.Context, home *os.Root, fields rootapi.ReadFileFields, lines *rootapi.Lines) error {
	file, err := openRegularFile(home, pathOrHome(fields.Path))
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return refuse(lines, codeOf(err))
	}
	const noLimit = 0
	if fields.MaxBytes != noLimit && info.Size() > fields.MaxBytes {
		return refuse(lines, rootapi.CodeTooLarge)
	}
	header := rootapi.FileHeader{Size: info.Size(), Mode: filerules.ShowPermission(info.Mode())}
	if err := lines.Write(answerWith(header)); err != nil {
		return err
	}
	sent, err := send(ctx, io.LimitReader(file, header.Size), lines)
	if err != nil {
		return errors.Join(err, refuse(lines, codeOf(err)))
	}
	if sent < header.Size {
		return refuse(lines, rootapi.CodeChanged)
	}
	return lines.Write(rootapi.Answer{OK: true, End: true})
}

// send writes what the reader holds as pieces and returns how many bytes it sent.
func send(ctx context.Context, content io.Reader, lines *rootapi.Lines) (int64, error) {
	var sent int64
	piece := make([]byte, rootapi.MaxPieceBytes)
	for {
		if err := ctx.Err(); err != nil {
			return sent, err
		}
		count, readErr := io.ReadFull(content, piece)
		if count > 0 {
			if err := lines.Write(rootapi.Line{Data: piece[:count]}); err != nil {
				return sent, err
			}
			sent += int64(count)
		}
		if errors.Is(readErr, io.EOF) || errors.Is(readErr, io.ErrUnexpectedEOF) {
			return sent, nil
		}
		if readErr != nil {
			return sent, readErr
		}
	}
}

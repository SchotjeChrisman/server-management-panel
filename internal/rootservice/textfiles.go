package rootservice

import (
	"bufio"
	"errors"
	"io"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

// The files the operations of server care read text from outside in: logs, root's own key files
// and the output of a unit. Each is opened without following a link at its last part and without
// waiting for a writer, must be a regular file, and is read up to the bound its operation names.

// openTextFile opens such a file. A link at the path fails with ELOOP and a named pipe or a
// folder with errNotRegularFile.
func openTextFile(path string) (*os.File, fs.FileInfo, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errNotRegularFile
	}
	if err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, info, nil
}

// isMissing says whether an error of opening a file means there is nothing at its path.
func isMissing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// readTail reads the last maxBytes of a file. When that starts inside the file, the first line,
// which is cut, is dropped.
func readTail(path string, maxBytes int64) (string, error) {
	file, info, err := openTextFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	start := max(0, info.Size()-maxBytes)
	content, err := io.ReadAll(io.NewSectionReader(file, start, maxBytes))
	if err != nil {
		return "", err
	}
	return dropCutFirstLine(string(content), start > 0), nil
}

// readHead reads at most the first maxBytes of a file.
func readHead(path string, maxBytes int64) (string, error) {
	file, _, err := openTextFile(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxBytes))
	return string(content), err
}

// dropCutFirstLine drops the text up to and with its first line feed when the text was cut at
// its start.
func dropCutFirstLine(text string, isCut bool) string {
	if !isCut {
		return text
	}
	_, rest, _ := strings.Cut(text, "\n")
	return rest
}

// lastBytes keeps the last maxBytes of a program's output, without the line they cut.
func lastBytes(output []byte, maxBytes int) string {
	if len(output) <= maxBytes {
		return string(output)
	}
	return dropCutFirstLine(string(output[len(output)-maxBytes:]), true)
}

// eachLine calls handle with every line the reader holds, without its line feed. A line longer
// than maxBytes is not handed over; tooLong is called for it instead.
func eachLine(reader io.Reader, maxBytes int, handle func(line string) error, tooLong func()) error {
	// One byte more than a line may have holds its line feed.
	buffered := bufio.NewReaderSize(reader, maxBytes+1)
	for {
		line, err := buffered.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong()
			if err := skipRestOfLine(buffered); err != nil {
				return endOfLines(err)
			}
			continue
		}
		if len(line) > 0 {
			if err := handle(strings.TrimSuffix(string(line), "\n")); err != nil {
				return err
			}
		}
		if err != nil {
			return endOfLines(err)
		}
	}
}

func skipRestOfLine(buffered *bufio.Reader) error {
	for {
		_, err := buffered.ReadSlice('\n')
		if !errors.Is(err, bufio.ErrBufferFull) {
			return err
		}
	}
}

// endOfLines takes the end of the text as no error.
func endOfLines(err error) error {
	if errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

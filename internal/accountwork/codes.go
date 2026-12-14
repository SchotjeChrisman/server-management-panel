package accountwork

import (
	"context"
	"errors"
	"syscall"

	"serverpanel/internal/backuprules"
	"serverpanel/internal/rootapi"
)

// codeError is a refusal the work decided on itself, with the code it is answered with.
type codeError string

func (code codeError) Error() string {
	return string(code)
}

// pathEscapes is how os.Root says that a path leads out of it, by ".." or through a link that
// leads out or has an absolute target. The error is not exported, so its text is compared.
const pathEscapes = "path escapes from parent"

// codeOf turns what went wrong into the code the copy answers with.
func codeOf(err error) string {
	var code codeError
	if errors.As(err, &code) {
		return string(code)
	}
	if isOutside(err) {
		return rootapi.CodeOutside
	}
	if errors.Is(err, backuprules.ErrBelowFloor) {
		return rootapi.CodeLowSpace
	}
	// The root service stopped the operation; what the copy answers then reaches nobody.
	if errors.Is(err, context.Canceled) {
		return rootapi.CodeFailed
	}
	var errno syscall.Errno
	if errors.As(err, &errno) {
		if code, isKnown := codeOfErrno[errno]; isKnown {
			return code
		}
	}
	return rootapi.CodeFailed
}

// codeOfErrno is checked before fs.ErrExist and the like would be: Go counts ENOTEMPTY as "exists".
var codeOfErrno = map[syscall.Errno]string{
	syscall.ENOENT:    rootapi.CodeMissing,
	syscall.EEXIST:    rootapi.CodeExists,
	syscall.EACCES:    rootapi.CodeDenied,
	syscall.EPERM:     rootapi.CodeDenied,
	syscall.EROFS:     rootapi.CodeDenied,
	syscall.ENOTDIR:   rootapi.CodeNotFolder,
	syscall.EISDIR:    rootapi.CodeNotFile,
	syscall.ENOTEMPTY: rootapi.CodeNotEmpty,
	syscall.ELOOP:     rootapi.CodeOutside,
	syscall.EFBIG:     rootapi.CodeTooLarge,
	syscall.ENOSPC:    rootapi.CodeDiskFull,
	syscall.EDQUOT:    rootapi.CodeDiskFull,
}

// isOutside looks through the wrapping of fs.PathError and os.LinkError for os.Root's error.
func isOutside(err error) bool {
	for ; err != nil; err = errors.Unwrap(err) {
		if err.Error() == pathEscapes {
			return true
		}
	}
	return false
}

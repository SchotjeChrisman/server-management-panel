package filerules

import (
	"errors"
	"fmt"
	"io/fs"
	"strconv"
)

const permissionDigits = 3

var errNoPermission = errors.New("Give three digits from 0 to 7, such as 755.")

// ParsePermission reads the permission bits a person typed: exactly three octal digits. Setuid,
// setgid and sticky would take a fourth digit, so they cannot be typed.
func ParsePermission(digits string) (fs.FileMode, error) {
	if len(digits) != permissionDigits {
		return 0, errNoPermission
	}
	// ParseUint takes no sign and, with base 8, no digit but 0 to 7.
	bits, err := strconv.ParseUint(digits, 8, 9)
	if err != nil {
		return 0, errNoPermission
	}
	return fs.FileMode(bits), nil
}

// The bits of a mode beyond rwx, as chmod numbers them in the fourth digit.
const (
	setuidBit = 0o4000
	setgidBit = 0o2000
	stickyBit = 0o1000
)

// ShowPermission writes the permission bits of a mode as the panel shows them: three octal digits,
// or four when setuid, setgid or sticky is set.
func ShowPermission(mode fs.FileMode) string {
	bits := uint32(mode.Perm())
	if mode&fs.ModeSetuid != 0 {
		bits |= setuidBit
	}
	if mode&fs.ModeSetgid != 0 {
		bits |= setgidBit
	}
	if mode&fs.ModeSticky != 0 {
		bits |= stickyBit
	}
	if bits > uint32(fs.ModePerm) {
		return fmt.Sprintf("%04o", bits)
	}
	return fmt.Sprintf("%03o", bits)
}

// IsShownPermission says whether a text is a permission as ShowPermission writes it.
func IsShownPermission(text string) bool {
	if len(text) == permissionDigits+1 {
		if text[0] < '1' || text[0] > '7' {
			return false
		}
		text = text[1:]
	}
	_, err := ParsePermission(text)
	return err == nil
}

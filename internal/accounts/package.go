package accounts

import "errors"

// PackageKind says whose limits a package holds.
type PackageKind string

const (
	KindReseller PackageKind = "reseller"
	KindUser     PackageKind = "user"
)

// Package is a named set of limits. It belongs to the account that made it;
// its name is unique among that owner's packages of the same kind.
type Package struct {
	Owner  string
	Kind   PackageKind
	Name   string
	Limits Limits
}

// PackageForm is an add-package form as it was sent.
type PackageForm struct {
	Name   string
	Limits LimitsForm
}

const maxPackageNameLength = 32

// CheckPackageName says whether a package can have this name:
// 1 to 32 ASCII letters, digits, "_" or "-".
func CheckPackageName(name string) error {
	if len(name) < 1 || len(name) > maxPackageNameLength {
		return errors.New("A package name has 1 to 32 characters.")
	}
	for _, character := range []byte(name) {
		if !isPackageNameCharacter(character) {
			return errors.New("A package name has only letters, digits, _ and -.")
		}
	}
	return nil
}

func isPackageNameCharacter(character byte) bool {
	switch {
	case character >= 'a' && character <= 'z':
		return true
	case character >= 'A' && character <= 'Z':
		return true
	case character >= '0' && character <= '9':
		return true
	}
	return character == '_' || character == '-'
}

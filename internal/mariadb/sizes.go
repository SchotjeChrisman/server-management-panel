package mariadb

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"serverpanel/internal/dbrules"
)

const versionStatement = "SELECT 'version', VERSION();"

// SizesStatements ask for the server's version and, for each of the databases it has, the number
// of its tables and the bytes of their data and indexes. A database that does not exist gets no
// line. Without databases the version is asked alone, since "IN ()" is no statement.
func SizesStatements(databases []dbrules.DatabaseName) string {
	if len(databases) == 0 {
		return versionStatement
	}
	quoted := make([]string, len(databases))
	for index, database := range databases {
		quoted[index] = "'" + database.String() + "'"
	}
	return versionStatement + "\n" +
		"SELECT 'size', HEX(s.SCHEMA_NAME), COUNT(t.TABLE_NAME), COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0)\n" +
		"  FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME\n" +
		"  WHERE s.SCHEMA_NAME IN (" + strings.Join(quoted, ", ") + ") GROUP BY s.SCHEMA_NAME;"
}

// Sizes is the answer to SizesStatements.
type Sizes struct {
	// Version is the leading digits and dots of the version the server reports ("11.8.6"), or
	// empty when its text does not begin so.
	Version   string
	Databases []DatabaseSize
}

// DatabaseSize is MariaDB's estimate of what one database holds, not the space on the disk.
type DatabaseSize struct {
	Name   dbrules.DatabaseName
	Tables int64
	Bytes  int64
}

var errNoVersion = errors.New("the database server did not tell its version")

// ReadSizes reads the answer to SizesStatements for the databases that were asked about. Each size
// line must be the word, a name that was asked about in hexadecimal and two numbers of digits, and
// there must be one version line; anything else fails the whole reading.
func ReadSizes(output string, asked []dbrules.DatabaseName) (Sizes, error) {
	var sizes Sizes
	hasVersion := false
	for _, fields := range answerLines(output) {
		switch {
		case fields[0] == "version" && len(fields) == 2 && !hasVersion:
			sizes.Version = leadingVersion(fields[1])
			hasVersion = true
		case fields[0] == "size" && len(fields) == 4:
			size, err := readSize(fields[1:], asked)
			if err != nil {
				return Sizes{}, fmt.Errorf("%w: %w", unexpectedLine(fields), err)
			}
			if slices.ContainsFunc(sizes.Databases, func(known DatabaseSize) bool { return known.Name == size.Name }) {
				return Sizes{}, unexpectedLine(fields)
			}
			sizes.Databases = append(sizes.Databases, size)
		default:
			return Sizes{}, unexpectedLine(fields)
		}
	}
	if !hasVersion {
		return Sizes{}, errNoVersion
	}
	return sizes, nil
}

func readSize(fields []string, asked []dbrules.DatabaseName) (DatabaseSize, error) {
	name, err := decodeHexadecimal(fields[0])
	if err != nil {
		return DatabaseSize{}, err
	}
	index := slices.IndexFunc(asked, func(database dbrules.DatabaseName) bool { return database.String() == name })
	if index < 0 {
		return DatabaseSize{}, fmt.Errorf("the database %q was not asked about", name)
	}
	tables, err := readCount(fields[1])
	if err != nil {
		return DatabaseSize{}, err
	}
	bytes, err := readCount(fields[2])
	if err != nil {
		return DatabaseSize{}, err
	}
	return DatabaseSize{Name: asked[index], Tables: tables, Bytes: bytes}, nil
}

// readCount takes digits only: strconv alone would also take a sign.
func readCount(field string) (int64, error) {
	if field == "" || !consistsOf(field, decimalDigits) {
		return 0, fmt.Errorf("%q is not a number of digits", field)
	}
	return strconv.ParseInt(field, 10, 64)
}

func leadingVersion(text string) string {
	end := strings.IndexFunc(text, func(character rune) bool {
		return !strings.ContainsRune(decimalDigits+".", character)
	})
	if end < 0 {
		return text
	}
	return text[:end]
}

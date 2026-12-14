package mariadb

import "errors"

// PictureStatements read what MariaDB has before an operation decides anything. They have no
// variable part, and every name comes back in hexadecimal.
const PictureStatements = "SELECT 'database', HEX(SCHEMA_NAME) FROM information_schema.SCHEMATA;\n" +
	"SELECT 'user', HEX(User), HEX(Host) FROM mysql.global_priv;\n" +
	"SELECT 'grant', HEX(Db), HEX(User), HEX(Host) FROM mysql.db;"

// Picture is what MariaDB has: its databases, its users and the grants on single databases. A name
// in it is what the server holds, which somebody may have made by hand; it goes into a statement
// only after it passed the name rule.
type Picture struct {
	Databases []string
	Users     []Account
	Grants    []Grant
}

// Account is a user of MariaDB at the host it may sign in from.
type Account struct {
	User string
	Host string
}

// Grant is a row of mysql.db. Database is the name as the grant gives it, "\" and all.
type Grant struct {
	Database string
	Account  Account
}

// A server always has information_schema, so a picture without any database was not read.
var errNoDatabases = errors.New("the database server listed no database at all")

// ReadPicture reads the answer to PictureStatements. A line that is not one of the three words
// followed by its fields of upper-case hexadecimal fails the whole reading.
func ReadPicture(output string) (Picture, error) {
	var picture Picture
	for _, fields := range answerLines(output) {
		if err := picture.add(fields); err != nil {
			return Picture{}, err
		}
	}
	if len(picture.Databases) == 0 {
		return Picture{}, errNoDatabases
	}
	return picture, nil
}

func (picture *Picture) add(fields []string) error {
	names, err := decodeAll(fields[1:])
	if err != nil {
		return unexpectedLine(fields)
	}
	switch {
	case fields[0] == "database" && len(names) == 1:
		picture.Databases = append(picture.Databases, names[0])
	case fields[0] == "user" && len(names) == 2:
		picture.Users = append(picture.Users, Account{User: names[0], Host: names[1]})
	case fields[0] == "grant" && len(names) == 3:
		picture.Grants = append(picture.Grants, Grant{Database: names[0], Account: Account{User: names[1], Host: names[2]}})
	default:
		return unexpectedLine(fields)
	}
	return nil
}

func decodeAll(fields []string) ([]string, error) {
	names := make([]string, len(fields))
	for index, field := range fields {
		name, err := decodeHexadecimal(field)
		if err != nil {
			return nil, err
		}
		names[index] = name
	}
	return names, nil
}

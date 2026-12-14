// Command sql runs one statement on the panel's database and prints the rows it gives, a tab
// between the columns. The walks of the try-out container use it to put the clock of a row
// forward, which no page does; a real install has no copy of it.
package main

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"strings"

	"serverpanel/internal/accounts"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("usage: sql <database file> <statement>")
	}
	database, err := accounts.OpenDatabase(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	defer database.Close()
	if err := printRows(database, os.Args[2]); err != nil {
		log.Fatal(err)
	}
}

func printRows(database *sql.DB, statement string) error {
	rows, err := database.Query(statement)
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	for rows.Next() {
		values := make([]sql.NullString, len(columns))
		targets := make([]any, len(columns))
		for index := range values {
			targets[index] = &values[index]
		}
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		texts := make([]string, len(values))
		for index, value := range values {
			texts[index] = value.String
		}
		fmt.Println(strings.Join(texts, "\t"))
	}
	return rows.Err()
}

// Command stub-panel-web stands in for a panel-web that does not keep running, for
// walk-updates.sh: put into a signed release in place of build/panel-web, it shows that the
// update unit puts the previous version back. panel-web.service runs nothing but its own
// program, so the stand-in is a program and not a script. walk-updates.sh builds it in two
// variants with -ldflags "-X main.variant=...": "exit" ends with status 1 a few seconds after it
// starts; "schema" first raises the database's schema number and adds a table, as a newer
// panel-web would, and then ends with status 1. A real install has no copy of it.
package main

import (
	"log"
	"os"
	"time"

	"serverpanel/internal/accounts"
)

const (
	database      = "/var/lib/server-panel/panel.db"
	secondsBefore = 3 * time.Second
)

var variant = "exit"

func main() {
	if variant == "schema" {
		if err := changeSchema(); err != nil {
			log.Fatal(err)
		}
	}
	time.Sleep(secondsBefore)
	log.Printf("the stand-in panel-web (%s) ends with status 1, as planned", variant)
	os.Exit(1)
}

func changeSchema() error {
	opened, err := accounts.OpenDatabase(database)
	if err != nil {
		return err
	}
	defer opened.Close()
	for _, statement := range []string{
		"PRAGMA user_version = 99",
		"CREATE TABLE stand_in_of_a_newer_panel (number INTEGER PRIMARY KEY) STRICT",
	} {
		if _, err := opened.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

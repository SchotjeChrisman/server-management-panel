// Package mariadb holds what the root service says to MariaDB: each statement form, built only
// from names that passed the rules of dbrules and from hashes HashPassword made; the statements
// that read what the server has and the reading of their answers; and the one function that runs
// Ubuntu's client program with the statements on its standard input.
//
// Everything but Run is pure. Run reaches the machine only through the Runner it is given, so the
// package imports nothing of the root service and its callers are tested against a stand-in.
package mariadb

import (
	"fmt"
	"regexp"
	"strings"
)

// Runner runs a program with an argument list, never through a shell, with the input on its
// standard input, and kills it when it runs too long. A program that did not exit with 0 is an
// error; the output is what it printed all the same.
type Runner interface {
	RunProgram(program string, arguments []string, input string) (output []byte, err error)
}

// The client comes in as MariaDB's root through the socket, which asks the kernel who is at the
// other end: no password of MariaDB's root exists. --no-defaults keeps every option file out,
// --binary-mode turns the client's own commands off, and --skip-print-query-on-error keeps a
// failing statement, and the hash in it, out of the output. Nothing goes in an argument but these,
// because every user of the machine can read arguments in /proc.
const clientProgram = "/usr/bin/mariadb"

var clientArguments = []string{
	"--no-defaults",
	"--protocol=socket",
	"--socket=/run/mysqld/mysqld.sock",
	"--user=root",
	"--batch",
	"--skip-column-names",
	"--binary-mode",
	"--connect-timeout=10",
	"--skip-print-query-on-error",
}

const errorLineStart = "ERROR "

// An error line can quote a piece of the statement, a hash with it.
var hashShape = regexp.MustCompile(`\*[0-9A-F]{40}`)

const hiddenHash = "*(hash)"

// FailedRun is a run of the client that did not exit with 0. The client stops at the first
// statement that fails, so the ones before it ran and the ones after it did not.
type FailedRun struct {
	// ErrorLines are the client's lines that begin with "ERROR ", one per line, with every hash
	// written as "*(hash)". Nothing else of what the client printed is kept.
	ErrorLines string
	cause      error
}

func (failed *FailedRun) Error() string {
	if failed.ErrorLines == "" {
		return failed.cause.Error()
	}
	return fmt.Sprintf("%v: %s", failed.cause, strings.ReplaceAll(failed.ErrorLines, "\n", "; "))
}

func (failed *FailedRun) Unwrap() error {
	return failed.cause
}

// Run sends the statements to the client in one run and returns what it printed. A run that did
// not exit with 0 is a *FailedRun.
func Run(runner Runner, statements ...string) (string, error) {
	output, err := runner.RunProgram(clientProgram, clientArguments, clientInput(statements))
	if err != nil {
		return "", &FailedRun{ErrorLines: keptErrorLines(string(output)), cause: err}
	}
	return string(output), nil
}

func clientInput(statements []string) string {
	return strings.Join(statements, "\n") + "\n"
}

func keptErrorLines(output string) string {
	var kept []string
	for line := range strings.SplitSeq(output, "\n") {
		if strings.HasPrefix(line, errorLineStart) {
			kept = append(kept, hashShape.ReplaceAllLiteralString(line, hiddenHash))
		}
	}
	return strings.Join(kept, "\n")
}

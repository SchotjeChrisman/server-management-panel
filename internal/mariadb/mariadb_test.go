package mariadb

import (
	"errors"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// standInClient plays the client: it keeps what it was started with and answers as it is told.
type standInClient struct {
	program   string
	arguments []string
	input     string
	output    string
	err       error
}

func (client *standInClient) RunProgram(program string, arguments []string, input string) ([]byte, error) {
	client.program, client.arguments, client.input = program, arguments, input
	return []byte(client.output), client.err
}

var errExitStatus1 = errors.New("/usr/bin/mariadb: exit status 1")

var hashShapeAnywhere = regexp.MustCompile(`\*[0-9A-F]{40}`)

func TestRunStartsTheClientAsThePlanSays(t *testing.T) {
	client := &standInClient{output: "version\t11.8.6-MariaDB-5ubuntu0.1 from Ubuntu\n"}
	output, err := Run(client, "SELECT 1;", "SELECT 2;")
	if err != nil {
		t.Fatal(err)
	}
	if output != client.output {
		t.Errorf("Run gave %q, want what the client printed, %q", output, client.output)
	}
	wantArguments := []string{
		"--no-defaults", "--protocol=socket", "--socket=/run/mysqld/mysqld.sock", "--user=root", "--batch",
		"--skip-column-names", "--binary-mode", "--connect-timeout=10", "--skip-print-query-on-error",
	}
	if client.program != "/usr/bin/mariadb" || !slices.Equal(client.arguments, wantArguments) {
		t.Errorf("Run started %s %q, want /usr/bin/mariadb %q", client.program, client.arguments, wantArguments)
	}
	if client.input != "SELECT 1;\nSELECT 2;\n" {
		t.Errorf("the client got %q on its input, want one statement per line", client.input)
	}
}

// The output of failed runs as MariaDB 11.8's client printed it.
const (
	statementPrinted = "--------------\n" +
		"CREATE USER 'abcd_x_y'@'localhost' IDENTIFIED VIA mysql_native_password USING '" + knownHash + "' WITH MAX_USER_CONNECTIONS 30\n" +
		"--------------\n" +
		"\n" +
		"ERROR 1396 (HY000) at line 2: Operation CREATE USER failed for 'abcd_x_y'@'localhost'\n"
	errorLineAlone = "ERROR 1396 (HY000) at line 2: Operation CREATE USER failed for 'abcd_x_y'@'localhost'\n"
	hashQuoted     = "ERROR 1064 (42000) at line 1: You have an error in your SQL syntax; check the manual that " +
		"corresponds to your MariaDB server version for the right syntax to use near 'USINGX '" + knownHash +
		"' WITH MAX_USER_CONNECTIONS 30' at line 1\n"
)

func TestAFailedRunKeepsItsErrorLinesAlone(t *testing.T) {
	tests := []struct {
		name   string
		output string
		want   string
	}{
		{"the statement between its dashes", statementPrinted, strings.TrimSuffix(errorLineAlone, "\n")},
		{"the error line alone", errorLineAlone, strings.TrimSuffix(errorLineAlone, "\n")},
		{"an error line that quotes the hash", hashQuoted,
			"ERROR 1064 (42000) at line 1: You have an error in your SQL syntax; check the manual that " +
				"corresponds to your MariaDB server version for the right syntax to use near 'USINGX '*(hash)" +
				"' WITH MAX_USER_CONNECTIONS 30' at line 1"},
		{"two error lines", errorLineAlone + "Bye\n" + hashQuoted,
			strings.TrimSuffix(errorLineAlone, "\n") + "\n" + strings.TrimSuffix(strings.ReplaceAll(hashQuoted, knownHash, "*(hash)"), "\n")},
		{"no server", "ERROR 2002 (HY000): Can't connect to local server through socket '/run/mysqld/mysqld.sock' (2)\n",
			"ERROR 2002 (HY000): Can't connect to local server through socket '/run/mysqld/mysqld.sock' (2)"},
		{"nothing printed", "", ""},
	}
	for _, test := range tests {
		output, err := Run(&standInClient{output: test.output, err: errExitStatus1}, "SELECT 1;")
		var failed *FailedRun
		if !errors.As(err, &failed) {
			t.Fatalf("%s: Run gave %v, want a *FailedRun", test.name, err)
		}
		if output != "" {
			t.Errorf("%s: Run gave the output %q, want none", test.name, output)
		}
		if failed.ErrorLines != test.want {
			t.Errorf("%s: kept\n%q\nwant\n%q", test.name, failed.ErrorLines, test.want)
		}
		if hashShapeAnywhere.MatchString(failed.ErrorLines) || hashShapeAnywhere.MatchString(err.Error()) {
			t.Errorf("%s: a hash was kept: %v", test.name, err)
		}
		if !errors.Is(err, errExitStatus1) {
			t.Errorf("%s: the error %v does not carry how the client ended", test.name, err)
		}
	}
}

func TestAFailedRunSaysWhy(t *testing.T) {
	err := failedRunError(t, errorLineAlone+hashQuoted)
	want := "/usr/bin/mariadb: exit status 1: " + strings.TrimSuffix(errorLineAlone, "\n") + "; ERROR 1064"
	if !strings.HasPrefix(err.Error(), want) || strings.Contains(err.Error(), "\n") {
		t.Errorf("the error is %q, want one line beginning %q", err, want)
	}
	if err := failedRunError(t, ""); err.Error() != errExitStatus1.Error() {
		t.Errorf("the error of a run without error lines is %q, want %q", err, errExitStatus1)
	}
}

// failedRunError runs one statement against a client that fails with the output and returns the error.
func failedRunError(t *testing.T, output string) error {
	t.Helper()
	_, err := Run(&standInClient{output: output, err: errExitStatus1}, "SELECT 1;")
	if err == nil {
		t.Fatal("Run gave no error for a client that failed")
	}
	return err
}

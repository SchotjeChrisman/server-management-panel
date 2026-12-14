package rootservice

import (
	"encoding/json/v2"
	"fmt"
	"strings"
	"testing"

	"serverpanel/internal/mariadb"
	"serverpanel/internal/rootapi"
)

// figureOutput is the client's answer to the six figures.
const figureOutput = "Questions\t5021\nSlow_queries\t1\nThreads_connected\t14\nUptime\t3600\nlong_query_time\t2.000000\nmax_connections\t151\n"

func queryLine(id int64, user, database string, seconds int64, text string) string {
	return fmt.Sprintf("query\t%d\t%s\t%s\t%d\t%s\n", id, hexOf(user), hexOf(database), seconds, hexOf(text))
}

func sizeLine(name string, tables, bytes int64) string {
	return fmt.Sprintf("size\t%s\t%d\t%d\n", hexOf(name), tables, bytes)
}

// readDatabaseStatusOf asks a server on a machine whose MariaDB answers output.
func readDatabaseStatusOf(t *testing.T, output string, withSizes bool) (rootapi.Answer, *fakeSystem) {
	t.Helper()
	job, system := databaseSystem(t, &playedDatabaseServer{output: output})
	server, _ := newTestServer(t, system)
	server.fileRoot = job.fileRoot
	request := requestFor(t, rootapi.ReadDatabaseStatus, rootapi.DatabaseStatusFields{Sizes: withSizes})
	return server.operateBeside(request, besideOperations[rootapi.ReadDatabaseStatus]), system
}

func databaseStatusIn(t *testing.T, answer rootapi.Answer) rootapi.DatabaseStatus {
	t.Helper()
	wantAnswerOK(t, answer)
	var status rootapi.DatabaseStatus
	if err := json.Unmarshal(answer.Result, &status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestReadDatabaseStatusAnswersTheLongestQueriesFirst(t *testing.T) {
	answer, system := readDatabaseStatusOf(t, figureOutput+
		queryLine(9, "alice1_web", "alice1_shop", 2, "SELECT 1")+
		queryLine(10, "root", "", 30, "SELECT\n\x01'é'"), false)

	status := databaseStatusIn(t, answer)
	wantRuns(t, system, run(mariadb.StatusStatements(false)))
	if status.ThreadsConnected != 14 || status.Questions != 5021 || status.SlowQueries != 1 || status.UptimeSeconds != 3600 ||
		status.MaxConnections != 151 || status.LongQueryMicroseconds != 2000000 {
		t.Errorf("answered the figures %+v", status)
	}
	want := []rootapi.RunningQuery{
		{ID: 10, User: "root", Seconds: 30, Query: "SELECT??'??'"},
		{ID: 9, User: "alice1_web", Database: "alice1_shop", Seconds: 2, Query: "SELECT 1"},
	}
	if fmt.Sprint(status.Queries) != fmt.Sprint(want) || status.QueriesRunning != 2 || len(status.Sizes) != 0 {
		t.Errorf("answered %+v, want the queries %+v", status, want)
	}
}

func TestReadDatabaseStatusAnswersOnlyThePanelsDatabasesLargestFirst(t *testing.T) {
	answer, system := readDatabaseStatusOf(t, figureOutput+
		sizeLine("mysql", 30, 900000)+sizeLine("information_schema", 80, 0)+sizeLine("Alice1_Shop", 1, 5)+
		sizeLine("alice1_shop", 2, 16384)+sizeLine("bob12_blog", 4, 65536), true)

	status := databaseStatusIn(t, answer)
	wantRuns(t, system, run(mariadb.StatusStatements(true)))
	want := []rootapi.SchemaSize{{Name: "bob12_blog", Tables: 4, Bytes: 65536}, {Name: "alice1_shop", Tables: 2, Bytes: 16384}}
	if fmt.Sprint(status.Sizes) != fmt.Sprint(want) {
		t.Errorf("answered %+v, want %+v", status.Sizes, want)
	}
}

// Rule: the answer stays under what one answer may be, whatever the queries hold and however many
// databases there are.
func TestReadDatabaseStatusStaysUnderOneAnswer(t *testing.T) {
	var output strings.Builder
	output.WriteString(figureOutput)
	for number := range 600 {
		output.WriteString(sizeLine(fmt.Sprintf("alice1_%059d", number), 9, int64(number)))
	}
	for number := range 250 {
		output.WriteString(queryLine(int64(number+1), "alice1_"+strings.Repeat("w", 73), "alice1_"+strings.Repeat("d", 57), int64(number), strings.Repeat("😀", 200)))
	}

	answer, _ := readDatabaseStatusOf(t, output.String(), true)

	status := databaseStatusIn(t, answer)
	if len(answer.Result) > 104000 {
		t.Errorf("the result takes %d bytes", len(answer.Result))
	}
	if len(status.Queries) > rootapi.MaxRunningQueries || len(status.Sizes) > rootapi.MaxDatabaseSizes || status.QueriesRunning != 250 {
		t.Errorf("answered %d queries of %d and %d sizes", len(status.Queries), status.QueriesRunning, len(status.Sizes))
	}
	if len(status.Queries) == 0 || status.Queries[0].Seconds != 249 {
		t.Errorf("the longest query was not kept first: %+v", status.Queries[:min(1, len(status.Queries))])
	}
}

func TestReadDatabaseStatusWithoutMariaDBIsUnreachable(t *testing.T) {
	system := twoAccounts()
	server, _ := newTestServer(t, system)
	answer := server.operateBeside(requestFor(t, rootapi.ReadDatabaseStatus, rootapi.DatabaseStatusFields{}), besideOperations[rootapi.ReadDatabaseStatus])
	if answer.OK || answer.Error != rootapi.CodeUnreachable || len(system.commandsRun()) != 0 {
		t.Errorf("answered %+v and ran %q", answer, system.commandsRun())
	}
}

func TestReadDatabaseStatusIsRefusedBusyBesideAnother(t *testing.T) {
	system := twoAccounts()
	server, _ := newTestServer(t, system)
	release, err := server.takePlaceBeside(rootapi.ReadDatabaseStatus)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	answer := server.operateBeside(requestFor(t, rootapi.ReadDatabaseStatus, rootapi.DatabaseStatusFields{}), besideOperations[rootapi.ReadDatabaseStatus])
	if answer.Error != rootapi.CodeBusy {
		t.Errorf("answered %+v, want busy", answer)
	}
}

func TestStopDatabaseQueryEndsAListedQueryOfAPanelUser(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{output: queryLine(9, "alice1_web", "alice1_shop", 2, "SELECT 1")})

	ask(t, job, rootapi.StopDatabaseQuery, rootapi.StopDatabaseQueryFields{ID: 9})

	wantRuns(t, system, run(mariadb.QueriesStatement), run(mariadb.KillQuery(9)))
}

// Rule: stop_database_query ends only a statement that runs at this moment for a database user the
// panel made: never one of root's or of MariaDB's own.
func TestStopDatabaseQueryRefusesWhatIsNotAPanelUsersQuery(t *testing.T) {
	output := queryLine(9, "alice1_web", "alice1_shop", 2, "SELECT 1") + queryLine(10, "root", "", 5, "") + queryLine(11, "Alice1_web", "", 5, "")
	for _, id := range []int64{12, 10, 11} {
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{output: output})
			wantCode(t, job, rootapi.StopDatabaseQuery, rootapi.StopDatabaseQueryFields{ID: id}, rootapi.CodeMissing)
			wantRuns(t, system, run(mariadb.QueriesStatement))
		})
	}
	job, system := databaseSystem(t, &playedDatabaseServer{output: output})
	wantCode(t, job, rootapi.StopDatabaseQuery, rootapi.StopDatabaseQueryFields{ID: 0}, rootapi.CodeInvalid)
	wantRuns(t, system)
}

// Rule: a user whose name passes the name rule but whose prefix is no panel account, such as one
// made by plain SQL or MariaDB's event_scheduler, is not the panel's, and its query is not stopped.
func TestStopDatabaseQueryRefusesAUserOfNoPanelAccount(t *testing.T) {
	output := queryLine(9, "m11r7_other", "", 2, "SELECT SLEEP(300)") + queryLine(10, "event_scheduler", "", 5, "")
	for _, id := range []int64{9, 10} {
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			job, system := databaseSystem(t, &playedDatabaseServer{output: output})
			wantCode(t, job, rootapi.StopDatabaseQuery, rootapi.StopDatabaseQueryFields{ID: id}, rootapi.CodeInvalid)
			wantRuns(t, system, run(mariadb.QueriesStatement))
		})
	}
}

func TestStopDatabaseQueryOfAQueryThatJustEndedIsMissing(t *testing.T) {
	job, system := databaseSystem(t, &playedDatabaseServer{})
	system.answerCommand = func(command Command) ([]byte, error) {
		if command.Input == run(mariadb.QueriesStatement) {
			return []byte(queryLine(9, "alice1_web", "", 2, "")), nil
		}
		return []byte("ERROR 1094 (HY000) at line 1: Unknown thread id: 9\n"), exitedWith(1)
	}
	wantCode(t, job, rootapi.StopDatabaseQuery, rootapi.StopDatabaseQueryFields{ID: 9}, rootapi.CodeMissing)
}

package mariadb

import (
	"reflect"
	"strings"
	"testing"
)

func TestStatusStatementsAgainstGoldenText(t *testing.T) {
	checkGolden(t, "status-with-queries.sql", inputOf(t, StatusStatements(false)))
	checkGolden(t, "status-with-sizes.sql", inputOf(t, StatusStatements(true)))
	checkGolden(t, "kill-query.sql", inputOf(t, QueriesStatement, KillQuery(9)))
}

// figureLines are the six figures as stage 1 saw them, tabs between the fields.
var figureLines = []string{
	"Questions\t5021", "Slow_queries\t1", "Threads_connected\t14", "Uptime\t3600",
	"long_query_time\t2.000000", "max_connections\t151",
}

func TestReadStatus(t *testing.T) {
	output := answer(append(figureLines,
		"query\t9\t"+hexOf("shopco_web")+"\t"+hexOf("shopco_shop")+"\t2\t"+hexOf("SELECT SLEEP(3)"),
		// A connection without a database has an empty field, as stage 1 saw.
		"query\t10\t"+hexOf("root")+"\t\t0\t",
		"size\t"+hexOf("shopco_shop")+"\t1\t16384",
	)...)
	status, err := ReadStatus(output)
	if err != nil {
		t.Fatal(err)
	}
	want := Status{
		ThreadsConnected: 14, Questions: 5021, SlowQueries: 1, UptimeSeconds: 3600, MaxConnections: 151, LongQueryMicroseconds: 2000000,
		Queries: []Query{
			{ID: 9, User: "shopco_web", Database: "shopco_shop", Seconds: 2, Text: "SELECT SLEEP(3)"},
			{ID: 10, User: "root"},
		},
		Sizes: []SchemaSize{{Name: "shopco_shop", Tables: 1, Bytes: 16384}},
	}
	if !reflect.DeepEqual(status, want) {
		t.Errorf("read %+v, want %+v", status, want)
	}
}

// Rule: a line that is not one of the six figures with a number, or a query or size line of
// digits and upper-case hexadecimal, fails the reading; so does a figure twice or missing.
func TestReadStatusRefusesWhatIsNotItsAnswer(t *testing.T) {
	refused := map[string][]string{
		"a figure missing":         figureLines[1:],
		"a figure twice":           append([]string{"Questions\t1"}, figureLines...),
		"an unknown name":          append([]string{"Aborted_clients\t1"}, figureLines...),
		"a negative figure":        append([]string{"Questions\t-1"}, figureLines[1:]...),
		"a fraction of a count":    append([]string{"Questions\t1.5"}, figureLines[1:]...),
		"lower-case hexadecimal":   append(figureLines, "query\t9\t"+strings.ToLower(hexOf("root"))+"\t\t0\t"),
		"a query of five fields":   append(figureLines, "query\t9\t"+hexOf("root")+"\t\t0"),
		"a size of letters":        append(figureLines, "size\t"+hexOf("x_y")+"\tone\t1"),
		"long_query_time of words": append(figureLines[:4], "long_query_time\tten", "max_connections\t151"),
	}
	for what, lines := range refused {
		if status, err := ReadStatus(answer(lines...)); err == nil {
			t.Errorf("%s: read as %+v, want an error", what, status)
		}
	}
}

func TestReadQueries(t *testing.T) {
	queries, err := ReadQueries(answer("query\t9\t" + hexOf("shopco_web") + "\t\t3\t" + hexOf("SELECT 1")))
	if err != nil || len(queries) != 1 || queries[0] != (Query{ID: 9, User: "shopco_web", Seconds: 3, Text: "SELECT 1"}) {
		t.Errorf("read %+v, %v", queries, err)
	}
	if queries, err := ReadQueries(answer("Uptime\t1")); err == nil {
		t.Errorf("a figure line read as %+v", queries)
	}
	if queries, err := ReadQueries(""); err != nil || len(queries) != 0 {
		t.Errorf("no statement runs: %+v, %v", queries, err)
	}
}

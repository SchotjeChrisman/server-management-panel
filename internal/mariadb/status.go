package mariadb

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// The statements of read_database_status. None has a variable part; every name and the text of a
// query come back in hexadecimal.
const (
	figuresStatements = "SHOW GLOBAL STATUS WHERE Variable_name IN ('Threads_connected', 'Questions', 'Slow_queries', 'Uptime');\n" +
		"SHOW GLOBAL VARIABLES WHERE Variable_name IN ('max_connections', 'long_query_time');"
	// QueriesStatement lists the statements that run, leaving out the client's own.
	QueriesStatement = "SELECT 'query', ID, HEX(USER), HEX(COALESCE(DB, '')), TIME, HEX(LEFT(COALESCE(INFO, ''), 200))\n" +
		"  FROM information_schema.PROCESSLIST WHERE COMMAND <> 'Sleep' AND ID <> CONNECTION_ID();"
	allSizesStatement = "SELECT 'size', HEX(s.SCHEMA_NAME), COUNT(t.TABLE_NAME), COALESCE(SUM(t.DATA_LENGTH + t.INDEX_LENGTH), 0)\n" +
		"  FROM information_schema.SCHEMATA s LEFT JOIN information_schema.TABLES t ON t.TABLE_SCHEMA = s.SCHEMA_NAME\n" +
		"  GROUP BY s.SCHEMA_NAME;"
)

// StatusStatements ask for the server's figures and either the statements that run or the sizes
// of all databases: both would not fit one answer of the root service.
func StatusStatements(withSizes bool) string {
	if withSizes {
		return figuresStatements + "\n" + allSizesStatement
	}
	return figuresStatements + "\n" + QueriesStatement
}

// KillQuery ends a running statement and leaves its connection. The ID is a number the caller
// found among the answer to QueriesStatement.
func KillQuery(id int64) string {
	return fmt.Sprintf("KILL QUERY %d;", id)
}

// Status is the answer to StatusStatements: the six figures, and the queries or the sizes.
type Status struct {
	ThreadsConnected      int64
	Questions             int64
	SlowQueries           int64
	UptimeSeconds         int64
	MaxConnections        int64
	LongQueryMicroseconds int64
	Queries               []Query
	Sizes                 []SchemaSize
}

// Query is a statement that runs. User, Database and Text are what the server holds, decoded from
// hexadecimal: text of the accounts' programs and their visitors.
type Query struct {
	ID       int64
	User     string
	Database string
	Seconds  int64
	Text     string
}

// SchemaSize is the server's estimate of one database by its name as the server holds it.
type SchemaSize struct {
	Name   string
	Tables int64
	Bytes  int64
}

const longQueryTimeName = "long_query_time"

// figureNames are the six figures each answer has once, with where each goes.
var figureNames = map[string]func(*Status) *int64{
	"Threads_connected": func(status *Status) *int64 { return &status.ThreadsConnected },
	"Questions":         func(status *Status) *int64 { return &status.Questions },
	"Slow_queries":      func(status *Status) *int64 { return &status.SlowQueries },
	"Uptime":            func(status *Status) *int64 { return &status.UptimeSeconds },
	"max_connections":   func(status *Status) *int64 { return &status.MaxConnections },
	longQueryTimeName:   func(status *Status) *int64 { return &status.LongQueryMicroseconds },
}

var errMissingFigure = errors.New("the database server did not answer each of its figures")

// ReadStatus reads the answer to StatusStatements. A line that is not one of the six figures with
// its number, or a query or size line of digits and upper-case hexadecimal, fails the whole
// reading, as does a figure given twice or not at all.
func ReadStatus(output string) (Status, error) {
	var status Status
	isGiven := map[string]bool{}
	for _, fields := range answerLines(output) {
		var err error
		switch {
		case fields[0] == "query" && len(fields) == 6:
			err = status.addQuery(fields[1:])
		case fields[0] == "size" && len(fields) == 4:
			err = status.addSize(fields[1:])
		case len(fields) == 2 && figureNames[fields[0]] != nil && !isGiven[fields[0]]:
			isGiven[fields[0]] = true
			err = status.setFigure(fields[0], fields[1])
		default:
			err = errors.New("no such line")
		}
		if err != nil {
			return Status{}, fmt.Errorf("%w: %w", unexpectedLine(fields), err)
		}
	}
	if len(isGiven) != len(figureNames) {
		return Status{}, errMissingFigure
	}
	return status, nil
}

func (status *Status) setFigure(name, value string) error {
	if name == longQueryTimeName {
		microseconds, err := readSecondsAsMicroseconds(value)
		status.LongQueryMicroseconds = microseconds
		return err
	}
	count, err := readCount(value)
	*figureNames[name](status) = count
	return err
}

// readSecondsAsMicroseconds reads seconds with up to six decimals, as long_query_time is shown:
// 2.000000.
func readSecondsAsMicroseconds(text string) (int64, error) {
	const decimals = 6
	whole, fraction, _ := strings.Cut(text, ".")
	seconds, err := readCount(whole)
	if err != nil || len(fraction) > decimals || !consistsOf(fraction, decimalDigits) {
		return 0, fmt.Errorf("%q is not a number of seconds", text)
	}
	micro, _ := strconv.ParseInt(fraction+strings.Repeat("0", decimals-len(fraction)), 10, 64)
	return seconds*1000000 + micro, nil
}

func (status *Status) addQuery(fields []string) error {
	id, err := readCount(fields[0])
	if err != nil {
		return err
	}
	texts, err := decodeAll([]string{fields[1], fields[2], fields[4]})
	if err != nil {
		return err
	}
	seconds, err := readCount(fields[3])
	if err != nil {
		return err
	}
	status.Queries = append(status.Queries, Query{ID: id, User: texts[0], Database: texts[1], Seconds: seconds, Text: texts[2]})
	return nil
}

func (status *Status) addSize(fields []string) error {
	name, err := decodeHexadecimal(fields[0])
	if err != nil {
		return err
	}
	tables, err := readCount(fields[1])
	if err != nil {
		return err
	}
	bytes, err := readCount(fields[2])
	if err != nil {
		return err
	}
	status.Sizes = append(status.Sizes, SchemaSize{Name: name, Tables: tables, Bytes: bytes})
	return nil
}

// ReadQueries reads the answer to QueriesStatement alone; any other line fails the reading.
func ReadQueries(output string) ([]Query, error) {
	var status Status
	for _, fields := range answerLines(output) {
		if fields[0] != "query" || len(fields) != 6 {
			return nil, unexpectedLine(fields)
		}
		if err := status.addQuery(fields[1:]); err != nil {
			return nil, fmt.Errorf("%w: %w", unexpectedLine(fields), err)
		}
	}
	return status.Queries, nil
}

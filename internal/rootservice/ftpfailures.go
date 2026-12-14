package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"strings"
	"time"

	"serverpanel/internal/logparse"
	"serverpanel/internal/monitorrules"
	"serverpanel/internal/rootapi"
)

// This file holds read_ftp_sign_in_failures: the failed sign-ins in ProFTPD's own log, which the
// panel blocks an address after. The log is text from outside: the name a client typed stands in
// it and is passed on only when it passes monitorrules.IsKeptSignInName.

const (
	ftpServerLog = "/var/log/proftpd/proftpd.log"
	// ftpServerLogBefore is the log before the last rotation, which logrotate leaves uncompressed.
	ftpServerLogBefore = ftpServerLog + ".1"
	maxFTPLogBytes     = 4194304
)

var errNegativeSince = errors.New("since is a number of seconds since 1970")

// readFTPSignInFailures answers the failures after since, oldest first: the older log is read
// before the newer. A log that is not there holds none.
func (job *job) readFTPSignInFailures(fields rootapi.FTPSignInFailuresFields) (jsontext.Value, error) {
	if fields.Since < 0 {
		return nil, errNegativeSince
	}
	result := rootapi.FTPSignInFailures{Failures: []rootapi.FTPSignInFailure{}}
	for _, file := range []string{ftpServerLogBefore, ftpServerLog} {
		text, err := readTail(job.path(file), maxFTPLogBytes)
		if isMissing(err) {
			continue
		}
		if err != nil {
			return nil, withCode(rootapi.CodeFailed, err)
		}
		if result.HasMore = addFailuresAfter(&result.Failures, text, fields.Since); result.HasMore {
			break
		}
	}
	return marshalResult(result)
}

// addFailuresAfter adds the failures in the text after since, up to the cap, and says whether the
// text held more.
func addFailuresAfter(failures *[]rootapi.FTPSignInFailure, text string, since int64) (hasMore bool) {
	for line := range strings.Lines(text) {
		failure, isFailure := logparse.ParseFTPSignInFailure(strings.TrimSuffix(line, "\n"), time.Local)
		if !isFailure || failure.Moment.Unix() <= since {
			continue
		}
		if len(*failures) == rootapi.MaxFTPSignInFailures {
			return true
		}
		entry := rootapi.FTPSignInFailure{MomentUnix: failure.Moment.Unix(), Address: failure.Address.Unmap().String()}
		if monitorrules.IsKeptSignInName(failure.Name) {
			entry.Name = failure.Name
		}
		*failures = append(*failures, entry)
	}
	return false
}

// marshalResult makes the result of an operation that reads; a result that cannot be marshaled
// is the root service's own fault.
func marshalResult(result any) (jsontext.Value, error) {
	content, err := json.Marshal(result)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	return content, nil
}

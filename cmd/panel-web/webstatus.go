package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"serverpanel/internal/logparse"
)

// The web server's status listener, which install-monitoring.sh sets up: loopback only, under a
// secret path that root and panel-web alone may read.
const (
	webStatusAddress  = "127.0.0.1:81"
	webStatusPathFile = "/etc/server-panel/web-status-path"
	webStatusWait     = 5 * time.Second
	maxWebStatusBytes = 65536
)

// webStatusPath is what the install step writes: "/" and 32 hexadecimal digits.
var webStatusPath = regexp.MustCompile(`^/[0-9a-f]{32}$`)

var errNoWebStatus = errors.New("the web server's status page did not answer with its workers")

// webWorkersReader asks the web server's status listener for its workers.
type webWorkersReader struct {
	address  string
	pathFile string
	client   *http.Client
}

// newWebWorkersReader asks the listener directly: through no proxy, and without following a
// redirect.
func newWebWorkersReader(address, pathFile string) webWorkersReader {
	return webWorkersReader{address: address, pathFile: pathFile, client: &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// read asks the status page with "?auto" and reads its busy and idle workers.
func (reader webWorkersReader) read(ctx context.Context) (logparse.WebWorkers, error) {
	content, err := os.ReadFile(reader.pathFile)
	if err != nil {
		return logparse.WebWorkers{}, err
	}
	path := strings.TrimSuffix(string(content), "\n")
	if !webStatusPath.MatchString(path) {
		return logparse.WebWorkers{}, fmt.Errorf("%s does not hold / and 32 hexadecimal digits", reader.pathFile)
	}
	ctx, cancel := context.WithTimeout(ctx, webStatusWait)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+reader.address+path+"?auto", nil)
	if err != nil {
		return logparse.WebWorkers{}, err
	}
	response, err := reader.client.Do(request)
	if err != nil {
		return logparse.WebWorkers{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return logparse.WebWorkers{}, fmt.Errorf("%w: status %d", errNoWebStatus, response.StatusCode)
	}
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxWebStatusBytes))
	if err != nil {
		return logparse.WebWorkers{}, err
	}
	workers, isAnswer := logparse.ParseServerStatus(string(answer))
	if !isAnswer {
		return logparse.WebWorkers{}, errNoWebStatus
	}
	return workers, nil
}

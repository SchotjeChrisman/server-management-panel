// Package rootservice is the part of the panel that runs as root: it takes the operations of
// package rootapi from the web part over a Unix socket, checks each one again and runs it.
package rootservice

import (
	"bufio"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/rootapi"
)

const requestTimeout = 5 * time.Second

var errCallerNotAllowed = errors.New("caller not allowed")

// Server answers the requests that arrive on the root service's socket.
type Server struct {
	allowedUid     uint32
	system         System
	logger         *log.Logger
	requestTimeout time.Duration
	// operationLock lets one operation run at a time, so two requests cannot both pass the checks
	// for the same name before either has changed the system.
	operationLock sync.Mutex
}

// NewServer makes a server that takes requests from the user with allowedUid and from nobody else.
func NewServer(allowedUid uint32, system System, logger *log.Logger) *Server {
	return &Server{
		allowedUid:     allowedUid,
		system:         system,
		logger:         logger,
		requestTimeout: requestTimeout,
	}
}

// Serve answers connections until the listener fails or is closed, and returns that error.
func (server *Server) Serve(listener *net.UnixListener) error {
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			return err
		}
		go server.handle(conn)
	}
}

// handle takes the one request of a connection and answers it with one line.
func (server *Server) handle(conn *net.UnixConn) {
	defer conn.Close()
	answer := rootapi.Answer{OK: true}
	if err := server.serveRequest(conn); err != nil {
		// An error text can quote bytes the caller sent, and JSON takes only valid UTF-8.
		answer = rootapi.Answer{Error: strings.ToValidUTF8(err.Error(), "?")}
	}
	line, err := json.Marshal(answer)
	if err != nil {
		server.logger.Printf("answer not sent: %v", err)
		return
	}
	conn.SetWriteDeadline(time.Now().Add(server.requestTimeout))
	if _, err := conn.Write(append(line, '\n')); err != nil {
		server.logger.Printf("answer not sent: %v", err)
	}
}

func (server *Server) serveRequest(conn *net.UnixConn) error {
	callerUid, err := server.system.PeerUid(conn)
	if err != nil {
		server.logger.Printf("refused a caller whose uid could not be read: %v", err)
		return errCallerNotAllowed
	}
	if callerUid != server.allowedUid {
		server.logger.Printf("refused a caller with uid %d", callerUid)
		return errCallerNotAllowed
	}
	conn.SetReadDeadline(time.Now().Add(server.requestTimeout))
	request, err := readRequest(conn)
	if err != nil {
		// %q keeps what the caller sent from writing log lines of its own.
		server.logger.Printf("refused a request: %q", err)
		return err
	}
	return server.operateOneAtATime(request)
}

func (server *Server) operateOneAtATime(request rootapi.Request) error {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	err := operate(server.system, request)
	// %q keeps what the caller sent, and a command's output of several lines, on one log line.
	if err != nil {
		server.logger.Printf("%q %q: failed: %q", request.Operation, request.Username, err)
		return err
	}
	server.logger.Printf("%q %q: ok", request.Operation, request.Username)
	return nil
}

func readRequest(conn io.Reader) (rootapi.Request, error) {
	var request rootapi.Request
	line, err := readOneLine(conn)
	if err != nil {
		return request, err
	}
	// json/v2 refuses what encoding/json lets through: a key given twice, a key in other
	// capitals, anything after the object. RejectUnknownMembers adds unknown keys to that.
	if err := json.Unmarshal(line, &request, json.RejectUnknownMembers(true)); err != nil {
		return request, fmt.Errorf("request is not valid: %w", err)
	}
	return request, nil
}

// readOneLine reads a line of at most rootapi.MaxRequestBytes, newline included,
// and refuses a caller whose line arrived with more behind it. What is sent later is never read.
func readOneLine(conn io.Reader) ([]byte, error) {
	// One byte more than allowed is read, so a line that is too long can be told from one that just fits.
	const readLimit = rootapi.MaxRequestBytes + 1
	reader := bufio.NewReaderSize(io.LimitReader(conn, readLimit), readLimit)
	line, err := reader.ReadBytes('\n')
	if len(line) > rootapi.MaxRequestBytes {
		return nil, fmt.Errorf("request is longer than %d bytes", rootapi.MaxRequestBytes)
	}
	if errors.Is(err, os.ErrDeadlineExceeded) {
		return nil, errors.New("request was not sent in time")
	}
	if err != nil {
		return nil, errors.New("request does not end with a newline")
	}
	if reader.Buffered() > 0 {
		return nil, errors.New("request is more than one line")
	}
	return line, nil
}

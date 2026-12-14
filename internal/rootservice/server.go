// Package rootservice is the part of the panel that runs as root: it takes the operations of
// package rootapi from the web part over a Unix socket, checks each one again and runs it.
package rootservice

import (
	"bufio"
	"encoding/json/jsontext"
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
	// fileRoot and userdelPause are a job's: see there. Only tests give them other values.
	fileRoot     string
	userdelPause time.Duration
	// operationLock lets one operation run at a time, so two requests cannot both pass the checks
	// for the same name before either has changed the system. A home operation holds it only while
	// it is checked and its copy started, an operation that starts certbot not while certbot runs.
	operationLock sync.Mutex
	// certbotLock lets one operation that starts certbot run at a time (certbot.go), and
	// keep_server_certificate run only between them.
	certbotLock sync.Mutex
	// siteCertbotStarts and hostnameCertbotStarts count the runs of certbot in the last hour for
	// sites and, apart, for the hostname, so that no account can use up the hostname's.
	siteCertbotStarts     *startCount
	hostnameCertbotStarts *startCount
	// transferLock lets one transfer to a backup storage run at a time (transfer.go).
	transferLock sync.Mutex
	// room counts the copies of home operations that run, deployRoom the deployments and
	// longJobRoom the long jobs.
	room        *room
	deployRoom  *room
	longJobRoom *room
	// panelMail counts the messages of the panel that send_mail handed to Exim.
	panelMail *panelMailCount
	// homeWorkLimit and killGrace are a home operation's: see there. Only tests give them other values.
	homeWorkLimit time.Duration
	killGrace     time.Duration
	// longJobSilence and longJobLimit are a long job's: see there. Only tests give them other values.
	longJobSilence time.Duration
	longJobLimit   time.Duration
	// freeBlocks asks the filesystem of a run's folder for its free space; only tests give
	// another.
	freeBlocks func(path string) (available, total uint64, err error)
	// firewallLock lets one write_firewall run at a time (firewall.go), aptLock one of the two
	// operations that start an apt unit (osupdates.go).
	firewallLock sync.Mutex
	aptLock      sync.Mutex
	// placesBeside are the places of the operations that read beside the others (beside.go).
	placesBeside map[rootapi.Operation]chan struct{}
	// updates is what stage_panel_update checks a release against (panelupdate.go).
	updates updateReach
}

// NewServer makes a server that takes requests from the user with allowedUid and from nobody else.
func NewServer(allowedUid uint32, system System, logger *log.Logger) *Server {
	return &Server{
		allowedUid:        allowedUid,
		system:            system,
		logger:            logger,
		requestTimeout:    requestTimeout,
		userdelPause:      userdelPause,
		room:              newRoom(maxHomeOperationsPerAccount, maxHomeOperations),
		deployRoom:        newRoom(maxDeploysPerAccount, maxDeploys),
		longJobRoom:       newRoom(maxLongJobsPerAccount, maxLongJobs),
		longJobSilence:    longJobSilence,
		longJobLimit:      longJobLimit,
		freeBlocks:        statfsBlocks,
		panelMail:         &panelMailCount{},
		homeWorkLimit:     homeWorkLimit,
		siteCertbotStarts: newStartCount(maxSiteCertbotStartsCount),
		killGrace:         killGrace,

		hostnameCertbotStarts: newStartCount(maxHostnameCertbotStartsCount),
		placesBeside:          newBesidePlaces(),
		updates:               ownUpdateReach(logger),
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

// handle takes the one request of a connection and answers it with one line, or, for a home
// operation that is a conversation, with the last line of it. An operation with a step after its
// answer has it run once the answer is written or could not be.
func (server *Server) handle(conn *net.UnixConn) {
	defer conn.Close()
	answer, afterAnswer := server.serveRequest(conn)
	isWritten := server.writeAnswer(conn, answer)
	if afterAnswer != nil {
		afterAnswer(isWritten)
	}
}

// afterAnswer is the step of an operation that runs once its answer is written, told whether it
// was.
type afterAnswer func(isWritten bool)

// writeAnswer sends the answer's line and says whether it was written whole.
func (server *Server) writeAnswer(conn *net.UnixConn, answer rootapi.Answer) bool {
	line, err := lineOfAnswer(answer)
	if err != nil {
		server.logger.Printf("answer not sent: %v", err)
		return false
	}
	conn.SetWriteDeadline(time.Now().Add(server.requestTimeout))
	if _, err := conn.Write(line); err != nil {
		server.logger.Printf("answer not sent: %v", err)
		return false
	}
	return true
}

// lineOfAnswer makes the one line of an answer. The parts of an answer are bounded each, so the
// line fits; one that does not is replaced by an error that does.
func lineOfAnswer(answer rootapi.Answer) ([]byte, error) {
	line, err := json.Marshal(answer)
	if err == nil && len(line) >= rootapi.MaxAnswerBytes {
		line, err = json.Marshal(rootapi.Answer{Error: "the answer does not fit one line"})
	}
	return append(line, '\n'), err
}

// serveRequest reads the caller's uid first: any but panel-web's and the update unit's is refused
// before a byte is read. From the update unit, which runs as root, it takes read_root_version
// alone, before any check or lock of an operation runs.
func (server *Server) serveRequest(conn *net.UnixConn) (rootapi.Answer, afterAnswer) {
	callerUid, err := server.system.PeerUid(conn)
	if err != nil {
		server.logger.Printf("refused a caller whose uid could not be read: %v", err)
		return refusal(errCallerNotAllowed), nil
	}
	isUpdateUnit := callerUid == rootUid
	if callerUid != server.allowedUid && !isUpdateUnit {
		server.logger.Printf("refused a caller with uid %d", callerUid)
		return refusal(errCallerNotAllowed), nil
	}
	conn.SetReadDeadline(time.Now().Add(server.requestTimeout))
	request, err := readRequest(conn)
	if err != nil {
		// %q keeps what the caller sent from writing log lines of its own.
		server.logger.Printf("refused a request: %q", err)
		return refusal(err), nil
	}
	if isUpdateUnit && request.Operation != rootapi.ReadRootVersion {
		server.logger.Printf("refused %q from uid %d", request.Operation, callerUid)
		return refusal(errCallerNotAllowed), nil
	}
	if request.Operation == rootapi.StagePanelUpdate {
		return server.operateStagePanelUpdate(request)
	}
	return server.serveOperation(conn, request), nil
}

// serveOperation runs a request whose caller and line were taken.
func (server *Server) serveOperation(conn *net.UnixConn, request rootapi.Request) rootapi.Answer {
	if check, isHomeOperation := homeChecks[request.Operation]; isHomeOperation {
		return server.serveHomeOperation(conn, request, check)
	}
	if order, startsCertbot := certbotOperations[request.Operation]; startsCertbot {
		return server.operateWithCertbot(request, order)
	}
	if request.Operation == rootapi.Deploy {
		return server.operateDeploy(request)
	}
	if order, isTransfer := transferOperations[request.Operation]; isTransfer {
		return server.operateTransfer(request, order)
	}
	if request.Operation == rootapi.CreateBackup {
		return server.serveCreateBackup(conn, request)
	}
	if request.Operation == rootapi.RestoreBackup {
		return server.serveRestoreBackup(conn, request)
	}
	if request.Operation == rootapi.ExportDatabase || request.Operation == rootapi.ImportDatabase {
		return server.serveDatabaseJob(conn, request)
	}
	if request.Operation == rootapi.KeepServerCertificate {
		return server.operateAfterCertbot(request)
	}
	if request.Operation == rootapi.WriteFirewall {
		return server.operateFirewall(request)
	}
	if unit, startsAptUnit := aptUnitOperations[request.Operation]; startsAptUnit {
		return server.operateAptUnit(request, unit)
	}
	if prepare, readsBeside := besideOperations[request.Operation]; readsBeside {
		return server.operateBeside(request, prepare)
	}
	if request.Operation == rootapi.ReadBandwidth {
		return server.serveReadBandwidth(conn, request)
	}
	if request.Operation == rootapi.ReadProcesses {
		return server.serveReadProcesses(conn, request)
	}
	if request.Operation == rootapi.ReadMailQueue {
		return server.serveReadMailQueue(conn, request)
	}
	return server.operateOneAtATime(request)
}

// operateAfterCertbot runs keep_server_certificate once no run of certbot is under way. A run
// stores what it got also when the web part that asked for it is gone, restarted halfway, and
// keep_server_certificate is what the web part sends first when it starts: what the web part
// reads of the store after it is then what that run stored. It also keeps the two pairs of the
// hostname from being written by both at once.
func (server *Server) operateAfterCertbot(request rootapi.Request) rootapi.Answer {
	server.certbotLock.Lock()
	defer server.certbotLock.Unlock()
	return server.operateOneAtATime(request)
}

// refusal is the answer to a request that was not done. An error text can quote bytes the caller
// sent, and JSON takes only valid UTF-8.
func refusal(err error) rootapi.Answer {
	return rootapi.Answer{Error: cutAfter(strings.ToValidUTF8(err.Error(), "?"), maxErrorBytes)}
}

func (server *Server) operateOneAtATime(request rootapi.Request) rootapi.Answer {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	job := server.newJob()
	result, err := operate(job, request)
	return server.answerOf(job, request, result, err)
}

func (server *Server) newJob() *job {
	return &job{
		system: server.system, fileRoot: server.fileRoot, userdelPause: server.userdelPause, panelMail: server.panelMail,
		siteCertbotStarts: server.siteCertbotStarts, hostnameCertbotStarts: server.hostnameCertbotStarts,
		ownPid: int64(os.Getpid()),
	}
}

// answerOf logs how an operation ended and makes its answer.
func (server *Server) answerOf(job *job, request rootapi.Request, result jsontext.Value, err error) rootapi.Answer {
	// The log line names the operation, the account, the domain, the database's names and the
	// mail names, and nothing else of the fields: a password and an error page's text are among
	// them. %q keeps what the caller sent, and a command's output of several lines, on one log
	// line.
	names := namesIn(request.Fields)
	if err != nil {
		server.logger.Printf("%q %s: failed: %q", request.Operation, names, err)
		return refusalOf(job, err)
	}
	server.logger.Printf("%q %s: ok", request.Operation, names)
	return rootapi.Answer{OK: true, Output: job.output, Result: result}
}

// refusalOf is the answer to an operation that was not done, with what the job did before. A
// database operation's answer carries its code alone as the error, and the reason in the output.
func refusalOf(job *job, err error) rootapi.Answer {
	var coded *codedError
	if errors.As(err, &coded) {
		job.say("%v", coded.reason)
		return rootapi.Answer{Error: coded.code, Output: job.output}
	}
	answer := refusal(err)
	answer.Output = job.output
	return answer
}

// loggedNames are the names in the fields of any operation that its log line holds.
type loggedNames struct {
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Database string   `json:"database"`
	User     string   `json:"user"`
	Users    []string `json:"users"`
	Mailbox  string   `json:"mailbox"`
	Names    []string `json:"names"`
	Version  string   `json:"version"`
}

// namesIn reads the names for the log line out of the fields of any operation. Fields that
// cannot be read name nobody.
func namesIn(fields jsontext.Value) loggedNames {
	var names loggedNames
	if len(fields) == 0 || json.Unmarshal(fields, &names) != nil {
		return loggedNames{}
	}
	return names
}

// String gives the account and the domain always, and the other names where there are any.
func (names loggedNames) String() string {
	text := fmt.Sprintf("%q %q", names.Username, names.Domain)
	if names.Database != "" {
		text += fmt.Sprintf(" database %q", names.Database)
	}
	if names.User != "" {
		text += fmt.Sprintf(" user %q", names.User)
	}
	if len(names.Users) > 0 {
		text += fmt.Sprintf(" users %q", names.Users)
	}
	if names.Mailbox != "" {
		text += fmt.Sprintf(" mailbox %q", names.Mailbox)
	}
	if len(names.Names) > 0 {
		text += fmt.Sprintf(" names %q", names.Names)
	}
	if names.Version != "" {
		text += fmt.Sprintf(" version %q", names.Version)
	}
	return text
}

func readRequest(conn io.Reader) (rootapi.Request, error) {
	var request rootapi.Request
	line, err := readOneLine(conn)
	if err != nil {
		return request, err
	}
	// The line is read into the operation's name and its raw fields; readFields reads those
	// into the struct of that operation, as strictly as here.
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

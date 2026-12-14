package rootservice

import (
	"crypto"
	"crypto/rand"
	"crypto/x509/pkix"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"serverpanel/internal/certrules"
	"serverpanel/internal/rootapi"
)

// This file holds the run of certbot, which asks Let's Encrypt for a certificate. certbot runs as
// panel-acme in a unit of its own, which has the network the root service's unit lacks. It is
// handed a request for a key only the root service has, and hands back the certificates in a
// folder panel-acme can write, so what lies there is text from outside: it is taken only when it
// fits that key and the names asked for.
//
// An operation that starts certbot takes the certbot lock first and holds it from before the
// folder is emptied until the answer is stored or refused, so a second one cannot touch the
// folder under a run. Inside it takes the one-operation lock twice, once to check and prepare and
// once to take the answer, and gives it back while certbot runs, so the other operations are
// served meanwhile. Nothing takes the certbot lock while it holds the one-operation lock. The one
// other operation that takes the certbot lock, keep_server_certificate, takes it first as well.

const (
	// certbotRunLimit is how long systemctl start may wait for certbot's unit, which gives
	// certbot 180 seconds.
	certbotRunLimit           = 200 * time.Second
	certbotRequestMode        = 0o640
	maxCertbotOutputBytes     = 65536
	certbotStartsCountedOver  = time.Hour
	maxSiteCertbotStartsCount = 60
	// maxHostnameCertbotStartsCount is counted apart, so that no account can use it up.
	maxHostnameCertbotStartsCount = 6
	// certbotUnitLookPause is how long a request waits between two looks at a run of certbot's
	// unit that it did not start.
	certbotUnitLookPause = time.Second
)

// certbotUnitRunningStates are what systemctl is-active says of a oneshot unit while its program
// runs and while it is being stopped.
var certbotUnitRunningStates = []string{"activating", "deactivating"}

var (
	errCertbotNotInstalled = errors.New("Let's Encrypt is not installed on this server")
	errTooManyStarts       = errors.New("certbot was started too often in the last hour")
	errNotRegularFile      = errors.New("it is no regular file")
	errAnswerTooLarge      = fmt.Errorf("it is larger than %d bytes", certrules.MaxIssuedBytes)
	errCertbotUnitRuns     = fmt.Errorf("certbot's unit still runs a request after %s", certbotRunLimit)
)

// certbotOperation checks a request of an operation that starts certbot and returns the order
// certbot is to carry out for it.
type certbotOperation func(job *job, fields jsontext.Value) (certbotOrder, error)

// certbotOperations are the operations that start certbot. The server serves them beside
// operateOneAtATime.
var certbotOperations = map[rootapi.Operation]certbotOperation{
	rootapi.RequestCertificate:       ordering((*job).orderSiteCertificate),
	rootapi.RequestServerCertificate: ordering((*job).orderServerCertificate),
}

func ordering[Fields any](order func(*job, Fields) (certbotOrder, error)) certbotOperation {
	return func(job *job, rawFields jsontext.Value) (certbotOrder, error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return certbotOrder{}, err
		}
		return order(job, fields)
	}
}

// certbotOrder is what one run of certbot is for.
type certbotOrder struct {
	// names are what the certificate is to be for, the first being its subject's.
	names []string
	// starts counts the runs of the kind this one is.
	starts *startCount
	// store stores the pair of the order's key and the certificate that came back, once it has
	// looked again whether it still may, and returns the operation's result.
	store func(pairFile []byte) (jsontext.Value, error)
}

// operateWithCertbot runs an operation that starts certbot under the certbot lock, as its lines at
// the top of this file say.
func (server *Server) operateWithCertbot(request rootapi.Request, order certbotOperation) rootapi.Answer {
	server.certbotLock.Lock()
	defer server.certbotLock.Unlock()
	job := server.newJob()
	result, err := server.runCertbotFor(job, request, order)
	return server.answerOf(job, request, result, err)
}

func (server *Server) runCertbotFor(job *job, request rootapi.Request, order certbotOperation) (jsontext.Value, error) {
	var ordered certbotOrder
	var key crypto.Signer
	var err error
	server.alone(func() {
		if ordered, err = order(job, request.Fields); err != nil {
			err = invalidUnlessCoded(err)
			return
		}
		err = job.checkCertbotMayStart(ordered)
	})
	if err != nil {
		return nil, err
	}
	if err := job.waitForCertbotUnit(); err != nil {
		return nil, err
	}
	server.alone(func() { key, err = job.handToCertbot(ordered) })
	if err != nil {
		return nil, err
	}
	// What systemctl says of a failed run points at the server's journal; certbot's own output
	// is what the answer gives.
	_, runErr := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"start", certbotUnit}, Timeout: certbotRunLimit})
	var result jsontext.Value
	server.alone(func() { result, err = job.takeCertbotAnswer(ordered, key, runErr) })
	return result, err
}

// invalidUnlessCoded gives a refusal of the checks the code invalid, unless they gave it one.
func invalidUnlessCoded(err error) error {
	var alreadyCoded *codedError
	if errors.As(err, &alreadyCoded) {
		return err
	}
	return withCode(rootapi.CodeInvalid, err)
}

// alone runs part of an operation under the one-operation lock.
func (server *Server) alone(part func()) {
	server.operationLock.Lock()
	defer server.operationLock.Unlock()
	part()
}

// checkCertbotMayStart refuses a run of certbot on a server without Let's Encrypt, and one more
// run of the order's kind than an hour may have.
func (job *job) checkCertbotMayStart(order certbotOrder) error {
	if err := job.checkCertbotIsInstalled(); err != nil {
		return err
	}
	if !order.starts.hasRoom(time.Now()) {
		return withCode(rootapi.CodeTooMany, errTooManyStarts)
	}
	return nil
}

// waitForCertbotUnit waits while certbot's unit still runs, before anything of its folder is
// touched. The certbot lock keeps out the runs of this root service, but not one that a root
// service before a restart started: systemd lets that run go on, and its request.pem must stay.
func (job *job) waitForCertbotUnit() error {
	deadline := time.Now().Add(certbotRunLimit)
	for {
		// systemctl is-active exits with 3 for every state but active, so its exit says nothing here.
		state, _ := job.system.Run(Command{Program: systemctlProgram, Arguments: []string{"is-active", certbotUnit}})
		if !slices.Contains(certbotUnitRunningStates, strings.TrimSpace(string(state))) {
			return nil
		}
		if time.Now().After(deadline) {
			return withCode(rootapi.CodeFailed, errCertbotUnitRuns)
		}
		time.Sleep(certbotUnitLookPause)
	}
}

// handToCertbot makes a key and a request without a subject for the order's names, and leaves the
// request alone in certbot's folder. It returns the key.
func (job *job) handToCertbot(order certbotOrder) (crypto.Signer, error) {
	now := time.Now()
	key, err := certrules.NewKey(rand.Reader)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	request, err := certrules.NewRequest(key, pkix.Name{}, order.names, rand.Reader)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	if err := job.emptyCertbotAnswers(); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	if err := job.replaceGroupFile(certbotRequestFile, request, certbotRequestMode, certbotGroup); err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	order.starts.note(now)
	job.say("requesting certificate for %s", strings.Join(order.names, ", "))
	return key, nil
}

func (job *job) checkCertbotIsInstalled() error {
	for _, path := range []string{certbotProgram, certbotSettings, certbotUnitFile, certbotFolder} {
		isThere, err := exists(job.path(path))
		if err != nil {
			return withCode(rootapi.CodeUnreachable, err)
		}
		if !isThere {
			return withCode(rootapi.CodeUnreachable, errCertbotNotInstalled)
		}
	}
	return nil
}

// emptyCertbotAnswers removes everything in the folder certbot writes its answer into: certbot
// writes only where nothing is. What panel-acme left there is removed through a root of the
// folder, and a link is removed, not followed.
func (job *job) emptyCertbotAnswers() error {
	folder, err := os.OpenRoot(job.path(certbotFolder))
	if err != nil {
		return err
	}
	defer folder.Close()
	answers, err := folder.OpenRoot(certbotAnswers)
	if err != nil {
		return err
	}
	defer answers.Close()
	entries, err := fs.ReadDir(answers.FS(), ".")
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := answers.RemoveAll(entry.Name()); err != nil {
			return err
		}
	}
	return nil
}

// takeCertbotAnswer says the last lines of certbot's output and, when certbot ended well, stores
// the pair of the key and the certificate it handed back, when that fits the order.
func (job *job) takeCertbotAnswer(order certbotOrder, key crypto.Signer, runErr error) (jsontext.Value, error) {
	folder, err := os.OpenRoot(job.path(certbotFolder))
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	defer folder.Close()
	if err := job.sayCertbotOutput(folder); err != nil {
		job.say("certbot's output was not read: %v", err)
	}
	if runErr != nil {
		return nil, withCode(rootapi.CodeFailed, fmt.Errorf("certbot got no certificate: %w", runErr))
	}
	pairFile, err := pairFileOfAnswer(folder, order, key)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, fmt.Errorf("the answer does not fit the request: %w", err))
	}
	result, err := order.store(pairFile)
	return result, failedUnlessCoded(err)
}

// pairFileOfAnswer reads the certificates certbot handed back and returns the bytes of the pair
// file they make with the key, when they fit the order.
func pairFileOfAnswer(folder *os.Root, order certbotOrder, key crypto.Signer) ([]byte, error) {
	answer, info, err := openCertbotFile(folder, certbotAnswerFile)
	if err != nil {
		return nil, err
	}
	defer answer.Close()
	if info.Size() > certrules.MaxIssuedBytes {
		return nil, errAnswerTooLarge
	}
	text, err := io.ReadAll(io.LimitReader(answer, certrules.MaxIssuedBytes+1))
	if err != nil {
		return nil, err
	}
	issued, err := certrules.ReadIssued(string(text), key.Public(), order.names, time.Now())
	if err != nil {
		return nil, err
	}
	return certrules.PairFile(key, issued.Certificate.Raw, issued.Authorities)
}

// sayCertbotOutput adds the last lines of what certbot wrote to the output.
func (job *job) sayCertbotOutput(folder *os.Root) error {
	output, info, err := openCertbotFile(folder, certbotOutputFile)
	if err != nil {
		return err
	}
	defer output.Close()
	if _, err := output.Seek(max(0, info.Size()-maxCertbotOutputBytes), io.SeekStart); err != nil {
		return err
	}
	text, err := io.ReadAll(io.LimitReader(output, maxCertbotOutputBytes))
	if err != nil {
		return err
	}
	job.sayOutputOf(text)
	return nil
}

// openCertbotFile opens a file of certbot's folder and returns it only when it is a regular file.
// It does not wait for a writer, which a named pipe panel-acme left there would make it do, and
// the root refuses a link that leads out of the folder.
func openCertbotFile(folder *os.Root, name string) (*os.File, fs.FileInfo, error) {
	file, err := folder.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = errNotRegularFile
	}
	if err != nil {
		return nil, nil, errors.Join(err, file.Close())
	}
	return file, info, nil
}

// startCount holds the moments certbot was started for one kind of request within the last hour.
// It lives in memory, so a restart of the root service starts it again, and it is used under the
// certbot lock alone.
type startCount struct {
	limit   int
	moments []time.Time
}

func newStartCount(limit int) *startCount {
	return &startCount{limit: limit}
}

// hasRoom says whether the hour before now holds fewer starts than the limit.
func (count *startCount) hasRoom(now time.Time) bool {
	count.moments = momentsAfter(count.moments, now.Add(-certbotStartsCountedOver))
	return len(count.moments) < count.limit
}

func (count *startCount) note(now time.Time) {
	count.moments = append(count.moments, now)
}

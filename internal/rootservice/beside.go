package rootservice

import (
	"encoding/json/jsontext"
	"errors"

	"serverpanel/internal/rootapi"
)

// read_log, read_bandwidth, count_disk_usage and the six reads of monitoring read for long, so
// they hold the one-operation lock only while their fields are checked and then read beside the
// other operations. Each kind has a few places; a request that finds them taken is answered busy.

// besidePlaces is how many of each kind read at one moment.
var besidePlaces = map[rootapi.Operation]int{
	rootapi.ReadLog:            2,
	rootapi.ReadBandwidth:      1,
	rootapi.CountDiskUsage:     1,
	rootapi.ReadProcesses:      1,
	rootapi.ReadDatabaseStatus: 1,
	rootapi.ReadMailQueue:      1,
	rootapi.ReadMailLog:        1,
	rootapi.ReadSignIns:        1,
	rootapi.ReadDiskHealth:     1,
}

var errNoPlaceBeside = errors.New("as many reads of this kind run as may run at one moment")

// readingOperation checks a request and returns the reading it is to do.
type readingOperation func(job *job, fields jsontext.Value) (reading func() (jsontext.Value, error), err error)

// besideOperations are the operations that read beside the others with one answer.
// read_bandwidth, read_processes and read_mail_queue answer with several lines (bandwidth.go,
// processes.go, mailqueue.go).
var besideOperations = map[rootapi.Operation]readingOperation{
	rootapi.ReadLog:            preparing((*job).prepareLogRead),
	rootapi.CountDiskUsage:     preparing((*job).prepareDiskCount),
	rootapi.ReadDatabaseStatus: preparing((*job).prepareDatabaseStatus),
	rootapi.ReadMailLog:        preparing((*job).prepareMailLogRead),
	rootapi.ReadSignIns:        preparing((*job).prepareSignInsRead),
	rootapi.ReadDiskHealth:     preparing((*job).prepareDiskHealth),
}

func preparing[Fields any](prepare func(*job, Fields) (func() (jsontext.Value, error), error)) readingOperation {
	return func(job *job, rawFields jsontext.Value) (func() (jsontext.Value, error), error) {
		fields, err := readFields[Fields](rawFields)
		if err != nil {
			return nil, withCode(rootapi.CodeInvalid, err)
		}
		reading, err := prepare(job, fields)
		if err != nil {
			return nil, invalidUnlessCoded(err)
		}
		return reading, nil
	}
}

// newBesidePlaces makes the places of every kind.
func newBesidePlaces() map[rootapi.Operation]chan struct{} {
	places := map[rootapi.Operation]chan struct{}{}
	for operation, count := range besidePlaces {
		places[operation] = make(chan struct{}, count)
	}
	return places
}

// operateBeside checks the request under the one-operation lock and reads in a place of its kind.
func (server *Server) operateBeside(request rootapi.Request, prepare readingOperation) rootapi.Answer {
	job := server.newJob()
	var reading func() (jsontext.Value, error)
	var err error
	server.alone(func() { reading, err = prepare(job, request.Fields) })
	if err != nil {
		return server.answerOf(job, request, nil, err)
	}
	release, err := server.takePlaceBeside(request.Operation)
	if err != nil {
		return server.answerOf(job, request, nil, err)
	}
	defer release()
	result, err := reading()
	return server.answerOf(job, request, result, failedUnlessCoded(err))
}

// takePlaceBeside takes a place of the operation's kind and returns how to give it back.
func (server *Server) takePlaceBeside(operation rootapi.Operation) (release func(), err error) {
	places := server.placesBeside[operation]
	select {
	case places <- struct{}{}:
		return func() { <-places }, nil
	default:
		return nil, withCode(rootapi.CodeBusy, errNoPlaceBeside)
	}
}

package rootapi

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"time"
)

// Client asks the root service for operations over its Unix socket (operations.go has one method
// per operation).
//
// Its methods fail in two ways. A *RefusedError means the root service was reached and answered
// that it will not do this. Any other error means no answer came: the name is not a username,
// the socket could not be reached, the conversation broke off or took longer than AnswerWait.
type Client struct {
	SocketPath string
	// answerWait stands in for AnswerWait in the tests of this package.
	answerWait time.Duration
}

// RefusedError is the root service's answer that it will not do what was asked.
type RefusedError struct {
	// Reason is the text the root service gave, such as "the system already has a user of that name".
	Reason string
}

func (refused *RefusedError) Error() string {
	return refused.Reason
}

// RootServiceRefused marks the error for packages that do not import this one:
// they look for an error with this method (errors.As with an interface).
func (refused *RefusedError) RootServiceRefused() bool {
	return true
}

// DatabaseServerMayHold says whether delete_user was refused by its look at the database server,
// which still holds something under the username (CodeExists) or could not be asked whether it
// does (CodeUnreachable). The mail server still holding a domain of the username is CodeExists
// too: either way the system user stays. Packages that do not import this one look for this
// method too.
func (refused *RefusedError) DatabaseServerMayHold() bool {
	return refused.Reason == CodeExists || refused.Reason == CodeUnreachable
}

// change asks for an operation that answers with nothing but what it did.
func (client Client) change(ctx context.Context, operation Operation, fields any) (output []string, err error) {
	answer, err := client.ask(ctx, operation, fields)
	return answer.Output, err
}

// read asks for an operation that answers with a result.
func read[Result any](ctx context.Context, client Client, operation Operation, fields any) (Result, error) {
	var result Result
	answer, err := client.ask(ctx, operation, fields)
	if err != nil {
		return result, err
	}
	if err := json.Unmarshal(answer.Result, &result); err != nil {
		return result, fmt.Errorf("read the root service's result: %w", err)
	}
	return result, nil
}

// changeAndRead asks for an operation that changes the system and answers with a result, and
// returns what it did beside the result, also beside an error.
func changeAndRead[Result any](ctx context.Context, client Client, operation Operation, fields any) (Result, []string, error) {
	var result Result
	answer, err := client.ask(ctx, operation, fields)
	if err != nil {
		return result, answer.Output, err
	}
	if err := json.Unmarshal(answer.Result, &result); err != nil {
		return result, answer.Output, fmt.Errorf("read the root service's result: %w", err)
	}
	return result, answer.Output, nil
}

// ask returns the root service's answer, also beside a *RefusedError: a refusal has output too.
func (client Client) ask(ctx context.Context, operation Operation, fields any) (Answer, error) {
	line, err := requestLine(operation, fields)
	if err != nil {
		return Answer{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, client.wait())
	defer cancel()
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", client.SocketPath)
	if err != nil {
		return Answer{}, fmt.Errorf("reach the root service: %w", err)
	}
	defer conn.Close()
	// A read or write that waits on the root service only returns early when the connection is closed.
	stopWatching := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopWatching()

	answer, err := exchange(conn, line)
	if err != nil && ctx.Err() != nil {
		return Answer{}, ctx.Err()
	}
	if err != nil {
		return Answer{}, fmt.Errorf("talk to the root service: %w", err)
	}
	if !answer.OK {
		return answer, &RefusedError{Reason: answer.Error}
	}
	return answer, nil
}

func (client Client) wait() time.Duration {
	if client.answerWait != 0 {
		return client.answerWait
	}
	return AnswerWait
}

// RequestBytes is how many bytes the request for an operation with these fields is on the
// socket, its newline included, which is what MaxRequestBytes bounds.
func RequestBytes(operation Operation, fields any) (int, error) {
	line, err := requestLine(operation, fields)
	return len(line), err
}

// requestLine is the request as it is sent: one line of JSON with its newline.
func requestLine(operation Operation, fields any) ([]byte, error) {
	rawFields, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	line, err := json.Marshal(Request{Operation: operation, Fields: rawFields})
	if err != nil {
		return nil, err
	}
	return append(line, '\n'), nil
}

// exchange sends the request line and reads the one line the root service answers with.
func exchange(conn net.Conn, line []byte) (Answer, error) {
	var answer Answer
	// A root service that refuses the caller answers and closes without reading the request.
	// The write then fails, but the answer is still there to read and says why.
	_, writeErr := conn.Write(line)
	answerLine, err := bufio.NewReader(io.LimitReader(conn, MaxAnswerBytes)).ReadBytes('\n')
	if err != nil {
		return answer, errors.Join(writeErr, err)
	}
	err = json.Unmarshal(answerLine, &answer)
	return answer, err
}

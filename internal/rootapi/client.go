package rootapi

import (
	"bufio"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net"
)

// Client asks the root service for operations over its Unix socket.
//
// Its methods fail in two ways. A *RefusedError means the root service was reached and answered
// that it will not do this. Any other error means no answer came: the name is not a username,
// the socket could not be reached, or the conversation broke off.
type Client struct {
	SocketPath string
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

// CreateUser makes the system user with its home folder.
func (client Client) CreateUser(ctx context.Context, username string) error {
	return client.ask(ctx, Request{Operation: CreateUser, Username: username})
}

// DeleteUser removes the system user with its home folder; a user that is already gone is no error.
func (client Client) DeleteUser(ctx context.Context, username string) error {
	return client.ask(ctx, Request{Operation: DeleteUser, Username: username})
}

func (client Client) ask(ctx context.Context, request Request) error {
	if err := ValidUsername(request.Username); err != nil {
		return err
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", client.SocketPath)
	if err != nil {
		return fmt.Errorf("reach the root service: %w", err)
	}
	defer conn.Close()
	// A read or write that waits on the root service only returns early when the connection is closed.
	stopWatching := context.AfterFunc(ctx, func() { conn.Close() })
	defer stopWatching()

	answer, err := exchange(conn, request)
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("talk to the root service: %w", err)
	}
	if !answer.OK {
		return &RefusedError{Reason: answer.Error}
	}
	return nil
}

// exchange sends the request as one line and reads the one line the root service answers with.
func exchange(conn net.Conn, request Request) (Answer, error) {
	var answer Answer
	line, err := json.Marshal(request)
	if err != nil {
		return answer, err
	}
	// A root service that refuses the caller answers and closes without reading the request.
	// The write then fails, but the answer is still there to read and says why.
	_, writeErr := conn.Write(append(line, '\n'))
	answerLine, err := bufio.NewReader(conn).ReadBytes('\n')
	if err != nil {
		return answer, errors.Join(writeErr, err)
	}
	err = json.Unmarshal(answerLine, &answer)
	return answer, err
}

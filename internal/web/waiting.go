package web

import (
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
)

// This file holds the count in the top bar: how many messages and tickets wait for the
// account, as a link to its Message system.

// waitingKey is the key under which at keeps how to count what waits for the account.
type waitingKey struct{}

// waitingCount counts what waits for the account of one request.
type waitingCount func() (int, error)

// waitingCountOf returns the count for the account of a request. It is taken when the page is
// put together and not when the request comes in, so a message this request opens no longer
// waits on the page that shows it.
func (site *site) waitingCountOf(r *http.Request, account accounts.Account) waitingCount {
	return func() (int, error) {
		return site.messages.Waiting(r.Context(), account)
	}
}

// waitingFor counts what waits for the account of a request that passed at.
func waitingFor(r *http.Request) (int, error) {
	count, _ := r.Context().Value(waitingKey{}).(waitingCount)
	if count == nil {
		return 0, nil
	}
	return count()
}

// waitingText is the count as the top bar says it: "3 messages waiting".
func waitingText(count int) string {
	if count == 1 {
		return "1 message waiting"
	}
	return strconv.Itoa(count) + " messages waiting"
}

// messageSystemPath is the address of the Message system of a level.
func messageSystemPath(level accounts.Level) string {
	return levelLink(level).Path + "/messages"
}

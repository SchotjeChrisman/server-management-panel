package web

import (
	"fmt"
	"net/http"
	"strconv"
)

// This file holds the number of a message or a ticket: how an address names it and how a page
// shows it.

// maxNumberDigits is how many digits a number has in an address, and how many a page shows.
const maxNumberDigits = 9

// numberInPath reads the {number} of a route. Anything but a number names no message and no
// ticket, so it answers such a request itself, as an address that is no page.
func numberInPath(w http.ResponseWriter, r *http.Request) (number int64, isNumber bool) {
	number, isNumber = parseNumber(r.PathValue("number"))
	if !isNumber {
		http.NotFound(w, r)
	}
	return number, isNumber
}

// parseNumber takes 1 to 9 ASCII digits without a leading zero, so every message and ticket
// has one address only.
func parseNumber(text string) (number int64, isNumber bool) {
	if text == "" || len(text) > maxNumberDigits || text[0] == '0' {
		return 0, false
	}
	for _, character := range []byte(text) {
		if character < '0' || character > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseInt(text, 10, 64)
	return number, err == nil
}

// numberText is a number as a page shows it: "000000091".
func numberText(number int64) string {
	return fmt.Sprintf("%0*d", maxNumberDigits, number)
}

// pathNumber stands for the number of a message or a ticket in the pattern of a route.
const pathNumber = "{number}"

// addressNumber is a number as an address names it: "91".
func addressNumber(number int64) string {
	return strconv.FormatInt(number, 10)
}

// numberPath is the address of a message or ticket below its list; number is addressNumber
// of it, or pathNumber for the pattern of the route.
func numberPath(listPath, number string) string {
	return listPath + "/" + number
}

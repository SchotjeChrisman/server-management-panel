package siterules

import (
	"errors"
	"slices"
)

// The two handlers a row can name. The choice is fixed because a handler can also be
// "proxy:unix:<socket>|fcgi://...", which would send a file to another account's PHP pool.
const (
	HandlerCGIScript    = "cgi-script"
	HandlerServerParsed = "server-parsed"

	// The site's own rule sends .php files to the domain's pool; a handler row may not take them.
	phpExtension = "php"
)

var (
	errNoHandler           = errors.New("Choose one from the list.")
	errCGINotAllowed       = errors.New("CGI is switched off for this account.")
	errPHPExtensionHandler = errors.New("Leave out php: PHP files are run by PHP.")
)

// CheckHandler is the rule of a handler: "cgi-script" or "server-parsed", and "cgi-script" only
// for an account whose limits have CGI ticked.
func CheckHandler(handler string, accountHasCGI bool) error {
	switch handler {
	case HandlerServerParsed:
		return nil
	case HandlerCGIScript:
		if !accountHasCGI {
			return errCGINotAllowed
		}
		return nil
	}
	return errNoHandler
}

// CheckHandlerExtensions is CheckExtensions for a handler's row, which may not hold "php".
func CheckHandlerExtensions(extensions []string) error {
	if err := CheckExtensions(extensions); err != nil {
		return err
	}
	if slices.Contains(extensions, phpExtension) {
		return errPHPExtensionHandler
	}
	return nil
}

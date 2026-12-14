package web

import (
	"fmt"
	"net/http"

	"serverpanel/internal/accounts"
	"serverpanel/internal/usage"
)

// This file holds the guard of an account over its disk space limit. While the count of usage
// has the account marked, every route of it that adds data through the panel is refused. The
// table names every POST route at User level and every API route that changes something, each
// as adding data or not; a route it does not name answers with a failure before its handler
// runs, so a route added later cannot stay open by being forgotten. What the account's own
// programs, FTP and its incoming mail write is not the panel's to stop.

// dataUse says whether a route adds data to an account's home or databases.
type dataUse int

const (
	addsNoData dataUse = iota + 1
	addsData
)

// dataUseOfRoutes is the table of routes, by the pattern each is registered with.
var dataUseOfRoutes = map[string]dataUse{
	"POST /user/files/upload":                                addsData,
	"POST /user/files/file":                                  addsData,
	"POST /user/files/folder":                                addsData,
	"POST /user/files/edit":                                  addsData,
	"POST /user/files/duplicate":                             addsData,
	"POST /user/files/copy":                                  addsData,
	"POST /user/backups/create":                              addsData,
	"POST /user/backups/restore":                             addsData,
	"POST /user/databases/{database}/import":                 addsData,
	"POST /user/domains/{domain}/deployments/deploy":         addsData,
	"POST /user/domains/{domain}/deployments/{number}/again": addsData,
	"POST /api/v1/domains/{domain}/deployments":              addsData,
	// They make folders or write files in the home, a database export its dump among them, or make
	// an empty database, as a new folder does.
	"POST /user/domains/add":                         addsData,
	"POST /user/domains/{domain}/subdomains/create":  addsData,
	"POST /user/domains/{domain}/deployments/key":    addsData,
	"POST /user/domains/{domain}/error-pages/{code}": addsData,
	"POST /user/domains/{domain}/ftp/create":         addsData,
	"POST /user/domains/{domain}/ftp/anonymous":      addsData,
	"POST /user/databases/create":                    addsData,
	"POST /user/databases/{database}/export":         addsData,

	"POST /sign-out":   addsNoData,
	"POST /appearance": addsNoData,

	"POST /user/domains/suspend":                                      addsNoData,
	"POST /user/domains/delete":                                       addsNoData,
	"POST /user/domains/{domain}/subdomains/delete":                   addsNoData,
	"POST /user/domains/{domain}/pointers/add":                        addsNoData,
	"POST /user/domains/{domain}/pointers/delete":                     addsNoData,
	"POST /user/domains/{domain}/redirects/add":                       addsNoData,
	"POST /user/domains/{domain}/redirects/delete":                    addsNoData,
	"POST /user/domains/{domain}/mime-types/add":                      addsNoData,
	"POST /user/domains/{domain}/mime-types/delete":                   addsNoData,
	"POST /user/domains/{domain}/handlers/add":                        addsNoData,
	"POST /user/domains/{domain}/handlers/delete":                     addsNoData,
	"POST /user/domains/{domain}/cron-jobs/add":                       addsNoData,
	"POST /user/domains/{domain}/cron-jobs/delete":                    addsNoData,
	"POST /user/domains/{domain}/monitoring/checks/add":               addsNoData,
	"POST /user/domains/{domain}/monitoring/checks/{number}/edit":     addsNoData,
	"POST /user/domains/{domain}/monitoring/checks/test":              addsNoData,
	"POST /user/domains/{domain}/monitoring/checks/pause":             addsNoData,
	"POST /user/domains/{domain}/monitoring/checks/delete":            addsNoData,
	"POST /user/domains/{domain}/monitoring/mail":                     addsNoData,
	"POST /user/domains/{domain}/deployments/edit":                    addsNoData,
	"POST /user/domains/{domain}/deployments/script":                  addsNoData,
	"POST /user/domains/{domain}/deployments/remove":                  addsNoData,
	"POST /user/domains/{domain}/dns/add":                             addsNoData,
	"POST /user/domains/{domain}/dns/delete":                          addsNoData,
	"POST /user/domains/{domain}/mx/add":                              addsNoData,
	"POST /user/domains/{domain}/mx/delete":                           addsNoData,
	"POST /user/domains/{domain}/protected-directories/protect":       addsNoData,
	"POST /user/domains/{domain}/protected-directories/users/delete":  addsNoData,
	"POST /user/domains/{domain}/error-pages/{code}/reset":            addsNoData,
	"POST /user/domains/{domain}/ssl":                                 addsNoData,
	"POST /user/domains/{domain}/ssl/renew":                           addsNoData,
	"POST /user/domains/{domain}/ssl/create":                          addsNoData,
	"POST /user/domains/{domain}/ssl/paste":                           addsNoData,
	"POST /user/domains/{domain}/ssl/ca":                              addsNoData,
	"POST /user/domains/{domain}/php":                                 addsNoData,
	"POST /user/domains/{domain}/php/reset":                           addsNoData,
	"POST /user/domains/{domain}/statistics/email":                    addsNoData,
	"POST /user/backups/delete":                                       addsNoData,
	"POST /user/files/rename":                                         addsNoData,
	"POST /user/files/permission":                                     addsNoData,
	"POST /user/files/move":                                           addsNoData,
	"POST /user/files/delete":                                         addsNoData,
	"POST /user/domains/{domain}/ftp/accounts/{local}":                addsNoData,
	"POST /user/domains/{domain}/ftp/delete":                          addsNoData,
	"POST /user/ftp/main":                                             addsNoData,
	"POST /user/databases/delete":                                     addsNoData,
	"POST /user/databases/{database}/users/create":                    addsNoData,
	"POST /user/databases/{database}/users/{user}/password":           addsNoData,
	"POST /user/databases/{database}/users/delete":                    addsNoData,
	"POST /user/domains/{domain}/mail/accounts/create":                addsNoData,
	"POST /user/domains/{domain}/mail/accounts/{mailbox}":             addsNoData,
	"POST /user/domains/{domain}/mail/accounts/delete":                addsNoData,
	"POST /user/mail/main":                                            addsNoData,
	"POST /user/domains/{domain}/mail/catch-all":                      addsNoData,
	"POST /user/domains/{domain}/mail/forwarders/create":              addsNoData,
	"POST /user/domains/{domain}/mail/forwarders/{forwarder}":         addsNoData,
	"POST /user/domains/{domain}/mail/forwarders/delete":              addsNoData,
	"POST /user/domains/{domain}/mail/autoresponders/create":          addsNoData,
	"POST /user/domains/{domain}/mail/autoresponders/{autoresponder}": addsNoData,
	"POST /user/domains/{domain}/mail/autoresponders/delete":          addsNoData,
	"POST /user/domains/{domain}/mail/vacations/create":               addsNoData,
	"POST /user/domains/{domain}/mail/vacations/{mailbox}":            addsNoData,
	"POST /user/domains/{domain}/mail/vacations/delete":               addsNoData,
	"POST /user/domains/{domain}/mail/spam/blocks/create":             addsNoData,
	"POST /user/domains/{domain}/mail/spam/blocks/delete":             addsNoData,
	"POST /user/domains/{domain}/mail/spam/adult":                     addsNoData,
	"POST /user/messages/create":                                      addsNoData,
	"POST /user/messages/delete":                                      addsNoData,
	"POST /user/messages/copy-address":                                addsNoData,
	"POST /user/messages/{number}/reply":                              addsNoData,
	"POST /user/password":                                             addsNoData,
	"POST /user/resources/stop":                                       addsNoData,
	"POST /user/devices/sign-out":                                     addsNoData,
	"POST /user/devices/sign-out-others":                              addsNoData,
	"POST /user/two-step/start":                                       addsNoData,
	"POST /user/two-step/recovery-codes":                              addsNoData,
	"POST /user/two-step":                                             addsNoData,
	"POST /user/two-step/off":                                         addsNoData,

	"POST /api/v1/accounts/{username}/suspend":   addsNoData,
	"POST /api/v1/accounts/{username}/unsuspend": addsNoData,
}

// RouteAddsData says of a route's pattern whether it adds data, and whether the table names it
// at all. The API asks it for its own routes.
func RouteAddsData(pattern string) (isAddingData, isNamed bool) {
	use, isNamed := dataUseOfRoutes[pattern]
	return use == addsData, isNamed
}

// isRefusedForDisk answers a POST route at User level that the table does not name, or that
// adds data to an account over its disk space limit, and says whether it did. The account is
// the one the session works as.
func (site *site) isRefusedForDisk(w http.ResponseWriter, r *http.Request, account accounts.Account) bool {
	isAddingData, isNamed := RouteAddsData(r.Pattern)
	if !isNamed {
		fail(w, fmt.Errorf("the route %q is not in the table of routes that add data", r.Pattern))
		return true
	}
	if !isAddingData {
		return false
	}
	isOver, err := site.usage.IsOverDiskLimit(r.Context(), account.Username)
	if err != nil {
		fail(w, err)
		return true
	}
	if isOver {
		showProblem(w, http.StatusUnprocessableEntity, Problem{Title: "Over the disk space limit", Text: usage.OverDiskLimitText})
	}
	return isOver
}

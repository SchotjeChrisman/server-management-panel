package api

import (
	"errors"
	"net/http"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/ips"
)

// This file holds the server's addresses and the name servers that stand on them:
//
//	GET    /api/v1/admin/ips                    the IP manager: every address
//	POST   /api/v1/admin/ips                    add one the server carries
//	PUT    /api/v1/admin/ips/{address}/reseller give it to a reseller
//	DELETE /api/v1/admin/ips/{address}/reseller take it back from its reseller
//	DELETE /api/v1/admin/ips/{address}          delete a free one
//	GET    /api/v1/reseller/ips                 IP assignment: the caller's addresses
//	PATCH  /api/v1/reseller/ips/{address}       share or free one
//	GET    /api/v1/reseller/name-servers        the pairs on the caller's addresses, and the domains a pair can be made for
//	POST   /api/v1/reseller/name-servers        make ns1 and ns2 of a domain on two of its addresses
//	DELETE /api/v1/reseller/name-servers/{domain}  delete the pair of a domain
//
// An address the caller does not have at the level answers as the address service refuses it.

func (api *handler) addIPRoutes() {
	const manager, assignment = "/api/v1/admin/ips", "/api/v1/reseller/ips"
	api.add(route{
		method: http.MethodGet, path: manager, level: accounts.LevelAdmin,
		summary: "List every address of the IP manager, the server's own first.",
		status:  http.StatusOK, answer: IPAddressList{}, serve: plain(api.listAllAddresses),
	})
	api.add(route{
		method: http.MethodPost, path: manager, level: accounts.LevelAdmin,
		activity: activityPhrase{what: "Add an IP address", when: asNoted, isAboutServer: true},
		summary:  "Add an address the server carries, with its netmask.",
		status:   http.StatusCreated, answer: IPAddress{}, serve: takes(api.addAddress),
	})
	api.add(route{
		method: http.MethodPut, path: manager + "/{address}/reseller", level: accounts.LevelAdmin,
		activity: activityPhrase{what: "Assign an IP address", when: asNoted, isAboutServer: true},
		summary:  "Give an address to an account with Reseller level.",
		status:   http.StatusOK, answer: IPAddress{}, serve: takes(api.assignAddress),
	})
	api.add(route{
		method: http.MethodDelete, path: manager + "/{address}/reseller", level: accounts.LevelAdmin,
		activity: activityPhrase{what: "Take an IP address back from a reseller", when: asNoted, isAboutServer: true},
		summary:  "Take an address back from its reseller.",
		status:   http.StatusOK, answer: IPAddress{}, serve: plain(api.unassignAddress),
	})
	api.add(route{
		method: http.MethodDelete, path: manager + "/{address}", level: accounts.LevelAdmin,
		activity: activityPhrase{what: "Delete an IP address", when: asNoted, isAboutServer: true},
		summary:  "Delete a free address from the list. Nothing on the server's network changes.",
		status:   http.StatusNoContent, serve: plain(api.deleteAddress),
	})
	api.add(route{
		method: http.MethodGet, path: assignment, level: accounts.LevelReseller,
		summary: "List the addresses the caller has, with who uses each and the name server it carries.",
		status:  http.StatusOK, answer: IPAddressList{}, serve: plain(api.listOwnAddresses),
	})
	api.add(route{
		method: http.MethodPatch, path: assignment + "/{address}", level: accounts.LevelReseller,
		activity: activityPhrase{what: "Change an IP address", when: asNoted},
		summary:  "Share one of the caller's addresses among its accounts, or free it: status is shared or free.",
		status:   http.StatusOK, answer: IPAddress{}, serve: takes(api.turnAddress),
	})
	api.add(route{
		method: http.MethodGet, path: "/api/v1/reseller/name-servers", level: accounts.LevelReseller,
		summary: "List the name server pairs on the caller's addresses, and the domains of the caller and its users a pair can be made for.",
		status:  http.StatusOK, answer: NameServers{}, serve: plain(api.listNameServers),
	})
	api.add(route{
		method: http.MethodPost, path: "/api/v1/reseller/name-servers", level: accounts.LevelReseller,
		activity: activityPhrase{what: "Create name servers", when: asNoted},
		summary:  "Make ns1 and ns2 of a domain on two of the caller's addresses that carry none: ns1 on the lower one.",
		status:   http.StatusCreated, answer: NameServerPair{}, serve: takes(api.createNameServers),
	})
	api.add(route{
		method: http.MethodDelete, path: "/api/v1/reseller/name-servers/{domain}", level: accounts.LevelReseller,
		activity: activityPhrase{what: "Delete name servers", when: asNoted},
		summary:  "Delete the name server pair of a domain. It touches no file.",
		status:   http.StatusNoContent, serve: plain(api.deleteNameServers),
	})
}

// IPAddress is one address. Status is server, free, shared or owned; Reseller the account with
// Reseller level it is assigned to, "" for none; Accounts the resellers and users whose address it
// is; NameServer the name server it carries, "" for none.
type IPAddress struct {
	Address    string   `json:"address"`
	Netmask    string   `json:"netmask"`
	Status     string   `json:"status"`
	Reseller   string   `json:"reseller"`
	Accounts   []string `json:"accounts"`
	NameServer string   `json:"name_server"`
}

// IPAddressList is the answer of a list of addresses.
type IPAddressList struct {
	Addresses []IPAddress `json:"addresses"`
}

// Stored returns the address as the address service holds it, which the pages show.
func (address IPAddress) Stored() ips.Address {
	return ips.Address{
		Address: address.Address, Netmask: address.Netmask, Status: ips.Status(address.Status),
		Reseller: address.Reseller, Accounts: address.Accounts, NameServer: address.NameServer,
	}
}

func ipAddressOf(stored ips.Address) IPAddress {
	return IPAddress{
		Address: stored.Address, Netmask: stored.Netmask, Status: string(stored.Status),
		Reseller: stored.Reseller, Accounts: append([]string{}, stored.Accounts...), NameServer: stored.NameServer,
	}
}

// NewIPAddress is the body that adds an address.
type NewIPAddress struct {
	Address string `json:"address"`
	Netmask string `json:"netmask"`
}

// IPAssignment is the body that gives an address to a reseller.
type IPAssignment struct {
	Reseller string `json:"reseller"`
}

// IPStatus is the body that shares or frees one of the caller's addresses.
type IPStatus struct {
	Status string `json:"status"`
}

// NameServers is the pairs on the caller's addresses, and the domains a pair can be made for.
type NameServers struct {
	Pairs   []NameServerPair `json:"pairs"`
	Domains []string         `json:"domains"`
}

// NameServerPair is ns1 and ns2 of a domain, each by the address it stands on.
type NameServerPair struct {
	Domain string `json:"domain"`
	NS1    string `json:"ns1"`
	NS2    string `json:"ns2"`
}

// NewNameServerPair is the body that makes a pair of a domain on two addresses.
type NewNameServerPair struct {
	Domain    string   `json:"domain"`
	Addresses []string `json:"addresses"`
}

func answerAddresses(w http.ResponseWriter, stored []ips.Address, err error) {
	if err != nil {
		answerServiceError(w, err)
		return
	}
	list := IPAddressList{Addresses: []IPAddress{}}
	for _, address := range stored {
		list.Addresses = append(list.Addresses, ipAddressOf(address))
	}
	answer(w, http.StatusOK, list)
}

func (api *handler) listAllAddresses(w http.ResponseWriter, r *http.Request, from caller) {
	stored, err := api.ips.All(r.Context(), from.account)
	answerAddresses(w, stored, err)
}

func (api *handler) listOwnAddresses(w http.ResponseWriter, r *http.Request, from caller) {
	stored, err := api.ips.Of(r.Context(), from.account)
	answerAddresses(w, stored, err)
}

// answerAddress answers with one address of a list as it stands now.
func answerAddress(w http.ResponseWriter, status int, address string, stored []ips.Address, err error) {
	if err != nil {
		fail(w, err)
		return
	}
	for _, listed := range stored {
		if listed.Address == address {
			answer(w, status, ipAddressOf(listed))
			return
		}
	}
	answerServiceError(w, accounts.ErrNotAllowed)
}

func (api *handler) addAddress(w http.ResponseWriter, r *http.Request, from caller, body NewIPAddress) {
	watcher := api.watchJobs(r, activity.ForServer, func(added string) string { return "Add the IP address " + added })
	if err := api.ips.Add(r.Context(), from.account, body.Address, body.Netmask, watcher); err != nil {
		answerServiceError(w, err)
		return
	}
	stored, err := api.ips.All(r.Context(), from.account)
	answerAddress(w, http.StatusCreated, body.Address, stored, err)
}

func (api *handler) assignAddress(w http.ResponseWriter, r *http.Request, from caller, body IPAssignment) {
	address := r.PathValue("address")
	if err := api.ips.Assign(r.Context(), from.account, body.Reseller, []string{address}); err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Assign the IP address "+address+" to "+body.Reseller, body.Reseller)
	stored, err := api.ips.All(r.Context(), from.account)
	answerAddress(w, http.StatusOK, address, stored, err)
}

func (api *handler) unassignAddress(w http.ResponseWriter, r *http.Request, from caller) {
	address := r.PathValue("address")
	if err := api.ips.Unassign(r.Context(), from.account, []string{address}); err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Take the IP address "+address+" back from its reseller", activity.ForServer)
	stored, err := api.ips.All(r.Context(), from.account)
	answerAddress(w, http.StatusOK, address, stored, err)
}

func (api *handler) deleteAddress(w http.ResponseWriter, r *http.Request, from caller) {
	watcher := api.watchJobs(r, activity.ForServer, func(deleted string) string { return "Delete the IP address " + deleted })
	if err := api.ips.Delete(r.Context(), from.account, []string{r.PathValue("address")}, watcher); err != nil {
		answerServiceError(w, err)
		return
	}
	answerNothing(w)
}

func (api *handler) turnAddress(w http.ResponseWriter, r *http.Request, from caller, body IPStatus) {
	address := r.PathValue("address")
	var err error
	switch ips.Status(body.Status) {
	case ips.Shared:
		err = api.ips.Share(r.Context(), from.account, []string{address})
	case ips.Free:
		err = api.ips.Free(r.Context(), from.account, []string{address})
	default:
		err = &accounts.FieldError{Field: fieldStatus, Message: messageSharedOrFree}
	}
	if err != nil {
		answerServiceError(w, err)
		return
	}
	verb := "Share"
	if ips.Status(body.Status) == ips.Free {
		verb = "Free"
	}
	noteActivity(r, verb+" the IP address "+address, from.account.Username)
	stored, err := api.ips.Of(r.Context(), from.account)
	answerAddress(w, http.StatusOK, address, stored, err)
}

const (
	fieldStatus         = "status"
	messageSharedOrFree = "Choose shared or free."
)

// pairsOn returns the name server pairs that stand on these addresses, by domain.
func pairsOn(addresses []ips.Address) []NameServerPair {
	var pairs []NameServerPair
	for _, address := range addresses {
		label, domain, hasPair := strings.Cut(address.NameServer, ".")
		if !hasPair {
			continue
		}
		at := len(pairs)
		for position, pair := range pairs {
			if pair.Domain == domain {
				at = position
			}
		}
		if at == len(pairs) {
			pairs = append(pairs, NameServerPair{Domain: domain})
		}
		if label == "ns1" {
			pairs[at].NS1 = address.Address
		} else {
			pairs[at].NS2 = address.Address
		}
	}
	return pairs
}

func (api *handler) listNameServers(w http.ResponseWriter, r *http.Request, from caller) {
	addresses, err := api.ips.Of(r.Context(), from.account)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	domains, err := api.dns.PairDomains(r.Context(), from.account)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	answer(w, http.StatusOK, NameServers{Pairs: append([]NameServerPair{}, pairsOn(addresses)...), Domains: domainNames(domains)})
}

func (api *handler) createNameServers(w http.ResponseWriter, r *http.Request, from caller, body NewNameServerPair) {
	watcher := api.watchJobs(r, from.account.Username, func(domain string) string { return "Create name servers of " + domain })
	if err := api.dns.CreatePair(r.Context(), from.account, body.Addresses, body.Domain, watcher); err != nil {
		answerServiceError(w, err)
		return
	}
	addresses, err := api.ips.Of(r.Context(), from.account)
	if err != nil {
		fail(w, err)
		return
	}
	for _, pair := range pairsOn(addresses) {
		if pair.Domain == body.Domain {
			answer(w, http.StatusCreated, pair)
			return
		}
	}
	fail(w, errors.New("the name servers of "+body.Domain+" were made but are not on the caller's addresses"))
}

func (api *handler) deleteNameServers(w http.ResponseWriter, r *http.Request, from caller) {
	addresses, err := api.ips.Of(r.Context(), from.account)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	domain := r.PathValue("domain")
	var standsOn []string
	for _, pair := range pairsOn(addresses) {
		if pair.Domain == domain {
			standsOn = append(standsOn, pair.NS1, pair.NS2)
		}
	}
	if len(standsOn) == 0 {
		answerServiceError(w, accounts.ErrNotAllowed)
		return
	}
	deleted, err := api.dns.DeletePairs(r.Context(), from.account, standsOn)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	for _, name := range deleted {
		noteActivity(r, "Delete the name servers of "+name, from.account.Username)
	}
	answerNothing(w)
}

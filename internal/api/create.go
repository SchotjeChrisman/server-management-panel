package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"

	"serverpanel/internal/accounts"
	"serverpanel/internal/ips"
	"serverpanel/internal/mail"
	"serverpanel/internal/settings"
	"serverpanel/internal/sites"
	"serverpanel/internal/welcome"
)

// This file holds creating an account: POST on the base of its role, as on the create forms.
// A reseller or a user is created with its first domain and the address its sites answer on;
// both are checked with the rest of the body, so a refused domain leaves no account behind. Once
// the account exists, what fails beside it (its address, its domain, its name servers, its
// welcome message) is no refusal: the answer is 201 and its warnings say what did not work.

// createsAccounts says whether accounts are created under the base of a set: not the users at
// Admin level, which are created at Reseller level.
func (set accountSet) createsAccounts() bool {
	return !(set.level == accounts.LevelAdmin && set.role == accounts.RoleUser)
}

func (api *handler) addCreateRoute(set accountSet) {
	role := string(set.role)
	entry := route{
		method: http.MethodPost, path: set.base, level: set.level,
		activity: activityPhrase{what: "Create a " + role, when: asNoted},
		status:   http.StatusCreated, answer: CreatedAccount{},
	}
	switch set.role {
	case accounts.RoleAdmin:
		entry.summary = "Create an admin. send_email also mails it the welcome message."
		entry.serve = takes(handleBody(set, func(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body NewAdmin) {
			api.createAccount(w, r, from, set, creation{typed: accounts.NewAccount{Username: body.Username, Email: body.Email, Password: body.Password}, sendEmail: body.SendEmail})
		}))
	case accounts.RoleReseller:
		entry.summary = "Create a reseller with one of the caller's reseller packages and its first domain; domain_ip is shared_server or assigned. send_email also mails it the welcome message."
		entry.serve = takes(handleBody(set, func(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body NewReseller) {
			typed := accounts.NewAccount{Username: body.Username, Email: body.Email, Password: body.Password, PackageName: body.Package}
			api.createAccount(w, r, from, set, creation{typed: typed, domain: body.Domain, address: body.DomainIP, sendEmail: body.SendEmail})
		}))
	default:
		entry.summary = "Create a user with one of the caller's user packages, its first domain and one of the caller's addresses. send_email also mails it the welcome message."
		entry.serve = takes(handleBody(set, func(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body NewUser) {
			typed := accounts.NewAccount{Username: body.Username, Email: body.Email, Password: body.Password, PackageName: body.Package}
			api.createAccount(w, r, from, set, creation{typed: typed, domain: body.Domain, address: body.IP, sendEmail: body.SendEmail})
		}))
	}
	api.add(entry)
}

// NewAdmin is the body that creates an admin.
type NewAdmin struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	SendEmail bool   `json:"send_email"`
}

// NewReseller is the body that creates a reseller. DomainIP is how it gets its address.
type NewReseller struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Package   string `json:"package"`
	Domain    string `json:"domain"`
	DomainIP  string `json:"domain_ip"`
	SendEmail bool   `json:"send_email"`
}

// NewUser is the body that creates a user. IP is one of the caller's addresses.
type NewUser struct {
	Username  string `json:"username"`
	Email     string `json:"email"`
	Password  string `json:"password"`
	Package   string `json:"package"`
	Domain    string `json:"domain"`
	IP        string `json:"ip"`
	SendEmail bool   `json:"send_email"`
}

// CreatedAccount is what creating an account did. Steps are what was done, in order; warnings
// what did not work although the account exists. WelcomeStored says the welcome message is in the
// account's Message system, WelcomeMailed that the mail server took it.
type CreatedAccount struct {
	Account       ManagedAccount `json:"account"`
	Steps         []string       `json:"steps"`
	Warnings      []Warning      `json:"warnings"`
	WelcomeStored bool           `json:"welcome_stored"`
	WelcomeMailed bool           `json:"welcome_mailed"`
}

// Warning is one thing that did not work, in words to show as they are.
type Warning struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// creation is a body that creates an account, whichever its role.
type creation struct {
	typed     accounts.NewAccount
	domain    string
	address   string
	sendEmail bool
}

func (api *handler) createAccount(w http.ResponseWriter, r *http.Request, from caller, set accountSet, body creation) {
	created, made, err := api.createChecked(r.Context(), from.account, set, body)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	noteActivity(r, "Create "+string(created.Role)+" "+created.Username, created.Username)
	if made.hasAddress {
		made = api.addFirstDomain(r, set, created, made)
	}
	result := CreatedAccount{
		Steps:    []string{"System user " + created.Username + " created", "Home folder /home/" + created.Username + " created"},
		Warnings: made.warnings,
	}
	result.Steps = append(result.Steps, made.steps...)
	if created.PackageName != "" {
		result.Steps = append(result.Steps, "Package "+created.PackageName+" given")
	}
	api.welcome(r, from.account, set, created, made, body.sendEmail, &result)
	figures, err := api.figuresFor(r.Context(), from, set)
	if err != nil {
		fail(w, err)
		return
	}
	result.Account = figures.managed(created)
	answer(w, http.StatusCreated, result)
}

// createChecked creates the account after the whole body is checked: where it also makes a
// domain, the domain and the address are checked before anything is made, and the new account
// then gets its address. The IP manager holds the address from its check until then: one that an
// admin took back meanwhile would leave the account without an address.
func (api *handler) createChecked(ctx context.Context, actor accounts.Account, set accountSet, body creation) (accounts.Account, madeWithAccount, error) {
	if set.role == accounts.RoleAdmin {
		created, err := api.accounts.CreateAdmin(ctx, actor, body.typed)
		return created, madeWithAccount{}, err
	}
	release := api.ips.HoldForNewAccount()
	defer release()
	if err := api.checkFirstDomain(ctx, actor, set, body); err != nil {
		return accounts.Account{}, madeWithAccount{}, err
	}
	create := api.accounts.CreateUser
	if set.role == accounts.RoleReseller {
		create = api.accounts.CreateReseller
	}
	created, err := create(ctx, actor, body.typed)
	if err != nil {
		return accounts.Account{}, madeWithAccount{}, err
	}
	return created, api.giveFirstAddress(ctx, actor, created, body), nil
}

// checkFirstDomain says whether the account can be created with its domain and its address: the
// account's own fields first, then the domain against the limits the account would get, then the
// address. Nothing is made.
func (api *handler) checkFirstDomain(ctx context.Context, actor accounts.Account, set accountSet, body creation) error {
	limits, err := api.accounts.CheckNew(ctx, actor, set.level, set.role, body.typed)
	if err != nil {
		return err
	}
	owner := accounts.Account{Username: body.typed.Username, Role: set.role, Creator: actor.Username, Limits: limits}
	if err := api.sites.CheckFirst(ctx, owner, body.domain); err != nil {
		return err
	}
	if set.role == accounts.RoleReseller {
		return api.ips.CheckResellerAddress(ctx, limits, ips.DomainIP(body.address))
	}
	return api.ips.CheckUserAddress(ctx, actor, body.address)
}

// madeWithAccount is what a new account got beside itself: its address and its first domain.
type madeWithAccount struct {
	// domain is the domain of the body, also when it could not be finished; address is the
	// account's address, empty when none was stored or it could not be read. The welcome message
	// names both.
	domain  string
	address string
	// hasAddress says whether the address was stored; without it the domain is not added.
	hasAddress bool
	steps      []string
	warnings   []Warning
}

// giveFirstAddress stores the address of an account that was just created. The account exists by
// now and stays whatever happens here: what fails goes to the log and into a warning.
func (api *handler) giveFirstAddress(ctx context.Context, actor, created accounts.Account, body creation) madeWithAccount {
	made := madeWithAccount{domain: body.domain}
	warning, err := api.giveAddress(ctx, actor, created, body.address)
	if warning.Title != "" {
		made.warnings = append(made.warnings, warning)
	}
	if err != nil {
		log.Printf("the address of the new account %s was not stored: %v", created.Username, err)
		made.warnings = append(made.warnings, couldNotCreate(body.domain, "The account's IP address could not be stored. The log on the server says why."))
		return made
	}
	made.hasAddress = true
	address, _, err := api.ips.AddressOf(ctx, created)
	if err != nil {
		log.Printf("the address of the new account %s was not read: %v", created.Username, err)
	}
	made.address = address
	return made
}

// giveAddress gives a new account its address. warning is set when a reseller got fewer addresses
// than its package names.
func (api *handler) giveAddress(ctx context.Context, actor, created accounts.Account, chosen string) (Warning, error) {
	if created.Role != accounts.RoleReseller {
		return Warning{}, api.ips.GiveUserAddress(ctx, actor, created.Username, chosen)
	}
	missing, err := api.ips.GiveResellerAddresses(ctx, created, ips.DomainIP(chosen))
	if err != nil || missing == 0 {
		return Warning{}, err
	}
	title := "The reseller did not get every IP address it was to get"
	if limit := created.Limits.IPs; !limit.Unlimited {
		got := min(limit.Value, ips.MaxAddresses) - int64(missing)
		title = fmt.Sprintf("The reseller only got %d of its %d IPs", got, limit.Value)
	}
	return Warning{Title: title, Text: "No free addresses are left in the IP manager."}, nil
}

// addFirstDomain adds the domain of the body to an account that was just created and has its
// address. What fails goes to the log and into a warning, and a domain that could not be finished
// is listed as such in that account.
func (api *handler) addFirstDomain(r *http.Request, set accountSet, created accounts.Account, made madeWithAccount) madeWithAccount {
	pairAddresses, warning := api.nameServerAddresses(r.Context(), set, created)
	if warning.Title != "" {
		made.warnings = append(made.warnings, warning)
	}
	watcher := api.watchJobs(r, created.Username, WhatAddsDomain)
	if err := api.sites.AddWithNameServers(r.Context(), created, made.domain, pairAddresses, watcher); err != nil {
		log.Printf("the domain %s of the new account %s was not created: %v", made.domain, created.Username, err)
		made.warnings = append(made.warnings, couldNotCreate(made.domain, reasonToShow(err)+" The domain is listed as not finished in that account."))
		return made
	}
	made.steps = []string{
		"Folder /home/" + created.Username + "/domains/" + made.domain + " created",
		"Domain " + made.domain + " created",
	}
	if pairAddresses != nil {
		made.steps = append(made.steps, "Name servers ns1."+made.domain+" and ns2."+made.domain+" created")
	}
	return made
}

// WhatAddsDomain names the Activity entry of the job that adds a domain.
func WhatAddsDomain(domain string) string {
	return "Add domain " + domain
}

// nameServerAddresses returns the two addresses the name servers of a new reseller stand on, by
// its package's choice: "Uses 2 IPs" the first and second of its new addresses, "Uses 3 IPs" the
// second and third, so that the domain has the first to itself. They are nil when the choice is
// none, and also when the reseller got fewer addresses than it needs, which warning then says.
func (api *handler) nameServerAddresses(ctx context.Context, set accountSet, created accounts.Account) ([]string, Warning) {
	needed := created.Limits.NameServers.IPsNeeded()
	if set.role != accounts.RoleReseller || needed == 0 {
		return nil, Warning{}
	}
	listed, err := api.ips.Of(ctx, created)
	if err != nil {
		log.Printf("the addresses of the new account %s were not read: %v", created.Username, err)
		return nil, nameServersNotMade("The log on the server says why.")
	}
	var got []string
	for _, address := range listed {
		if address.Reseller == created.Username {
			got = append(got, address.Address)
		}
	}
	if len(got) < needed {
		return nil, nameServersNotMade(fmt.Sprintf("The reseller got %d of the %d addresses they need.", len(got), needed))
	}
	return got[needed-2 : needed], Warning{}
}

func nameServersNotMade(reason string) Warning {
	return Warning{Title: "Name servers were not made", Text: reason}
}

func couldNotCreate(domain, reason string) Warning {
	return Warning{Title: "Domain " + domain + " could not be created", Text: reason}
}

// BusyText is said when another change held the server for the whole wait.
const BusyText = "The server is busy with another change. Try again in a moment."

// reasonToShow is why a job of the sites did not do what was asked, in words that may be shown.
// The root service's output is not among them: it can name files of other accounts.
func reasonToShow(err error) string {
	var fieldError *accounts.FieldError
	var failed *sites.FailedError
	switch {
	case errors.As(err, &fieldError):
		return fieldError.Message
	case errors.As(err, &failed):
		return failed.Reason
	case errors.Is(err, sites.ErrBusy):
		return BusyText
	}
	return "The log on the server says why."
}

const (
	// WelcomeNotStoredText says the welcome message of a new account was not stored.
	WelcomeNotStoredText = "The welcome message was not stored in the new account's Message system. The log on the server says why."
	welcomeNotMailed     = "The mail server did not take the welcome message. The log on the server says why."
	// welcomeCannotBeMailed is said while the server cannot send mail at all.
	welcomeCannotBeMailed = "The server cannot send e-mail yet, so the welcome message was not mailed."
)

// welcome puts the creator's welcome message, with the new account's details in it, into the
// Message system of the account that was just created, and with sendEmail also mails it to the
// account's address. The account exists by now and stays whatever happens here, so a failure goes
// to the log and into a warning of result.
func (api *handler) welcome(r *http.Request, actor accounts.Account, set accountSet, created accounts.Account, made madeWithAccount, sendEmail bool, result *CreatedAccount) {
	filled, err := api.filledWelcome(r, actor, set, created, made)
	if err != nil {
		log.Printf("the welcome message of %s was not stored: %v", created.Username, err)
		result.Warnings = append(result.Warnings, Warning{Title: "The welcome message was not stored", Text: WelcomeNotStoredText})
		if sendEmail {
			result.Warnings = append(result.Warnings, Warning{Title: "The welcome message was not sent by e-mail", Text: welcomeNotMailed})
		}
		return
	}
	if err := api.messages.SendWelcome(r.Context(), actor, created, filled.Subject, filled.Message); err != nil {
		log.Printf("the welcome message of %s was not stored: %v", created.Username, err)
		result.Warnings = append(result.Warnings, Warning{Title: "The welcome message was not stored", Text: WelcomeNotStoredText})
	} else {
		result.WelcomeStored = true
		result.Steps = append(result.Steps, "Welcome message put into the Message system of "+created.Username)
	}
	if !sendEmail {
		return
	}
	err = api.mail.Send(r.Context(), created.Email, filled.Subject, filled.Message)
	if err == nil {
		result.WelcomeMailed = true
		result.Steps = append(result.Steps, "Welcome message handed to the mail server for "+created.Email)
		return
	}
	log.Printf("the welcome message of %s was not mailed: %v", created.Username, err)
	text := welcomeNotMailed
	if errors.Is(err, mail.ErrCannotSend) {
		text = welcomeCannotBeMailed
	}
	result.Warnings = append(result.Warnings, Warning{Title: "The welcome message was not sent by e-mail", Text: text})
}

// filledWelcome returns the creator's welcome message with the new account's details in it.
func (api *handler) filledWelcome(r *http.Request, actor accounts.Account, set accountSet, created accounts.Account, made madeWithAccount) (welcome.Text, error) {
	text, err := api.welcomes.Text(r.Context(), actor.Username, set.role)
	if err != nil {
		return welcome.Text{}, err
	}
	details := welcome.Details{PanelAddress: PanelAddress(api.settings.Current().Text(settings.Hostname), r), Domain: made.domain, IP: made.address}
	return text.For(created, details), nil
}

// PanelAddress is where an account signs in: the panel's hostname with the port this request came
// in on, which is the port the panel listens on. It is empty while the panel has no hostname.
func PanelAddress(hostname string, r *http.Request) string {
	if hostname == "" {
		return ""
	}
	local, isTCP := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !isTCP {
		return "https://" + hostname
	}
	return "https://" + net.JoinHostPort(hostname, strconv.Itoa(local.Port))
}

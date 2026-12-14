package web

import (
	"net/http"
	"strconv"
	"strings"

	"serverpanel/internal/accounts"
	"serverpanel/internal/mailrules"
	"serverpanel/internal/sites"
)

// This file holds Statistics / logs of User level (082): what the chosen domain and the whole
// account have of what the account's limits count, the account itself, and the account's own
// e-mail address, which is saved here. It also leads to the logs of the domain's site.

var statisticsPage = domainPage{name: "Statistics / logs", segment: "statistics"}

func ownEmailPath(domain string) string {
	return statisticsPage.path(domain) + "/email"
}

// addStatisticsRoutes registers the page.
//
//	GET  /user/domains/{domain}/statistics         the figures, the account and its e-mail address
//	POST /user/domains/{domain}/statistics/email   save the e-mail address
func (site *site) addStatisticsRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+domainPagesPath+statisticsPage.segment, site.atDomain(site.showStatistics))
	mux.Handle("POST "+domainPagesPath+statisticsPage.segment+"/email", site.atDomain(site.saveOwnEmail))
}

// Statistics is the data of the page "statistics".
type Statistics struct {
	// Logs leads to the logs of the domain's site, as links above the table.
	Logs    Toolbar
	Usage   Table
	Account []Detail
	// Email is the form of the account's own e-mail address: its Action, its one field, the
	// Submit and the Error.
	Email Form
}

// notCounted stands in a cell of the table that has no number: a domain has no domains, and a
// switch has no limit.
const notCounted = "-"

func (site *site) showStatistics(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showStatisticsWith(w, r, actor, domain, http.StatusOK, ownEmailForm(domain.Name, actor.Email))
}

// showStatisticsWith shows the page with this form of the e-mail address: the stored address,
// or after a refused request what was typed and what was wrong with it.
func (site *site) showStatisticsWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, status int, email Form) {
	own, err := site.sites.Of(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	subdomains, err := site.sites.SubdomainCounts(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	pointers, err := site.sites.PointerCounts(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	address, hasAddress, err := site.ips.AddressOf(r.Context(), actor)
	if err != nil {
		fail(w, err)
		return
	}
	if !hasAddress {
		address = "None"
	}
	ftpCounts, err := site.ftp.CountsOf(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	databaseCount, err := site.databases.Count(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	mailCounts, err := site.mail.CountsOf(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	nameServers, err := site.dns.NameServersOf(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	figures, err := site.usage.Figures(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	domainFigures, err := site.usage.DomainFigures(r.Context(), actor.Username)
	if err != nil {
		fail(w, err)
		return
	}
	ofAccount, ofDomain := figures.Of(actor.Username), domainFigures[domain.Name]
	limits := actor.Limits
	usage := Table{
		Label:   "Usage and limits",
		Columns: []Column{{Title: "Setting"}, {Title: domain.Name}, {Title: "Whole account"}, {Title: "Maximum usage"}},
		Rows: []Row{
			textRow("Disk space", ofDomain.Disk.Text(), ofAccount.Disk.Text(), sizeLimitText(limits.DiskSpaceMB)),
			textRow("Bandwidth", ofDomain.Bandwidth.Text(), ofAccount.Bandwidth.Text(), sizeLimitText(limits.BandwidthMB)),
			countedRow("Domains", notCounted, len(own), limits.Domains),
			countedRow("Subdomains", strconv.Itoa(subdomains[domain.Name]), total(subdomains), limits.Subdomains),
			countedRow("E-mail accounts", strconv.Itoa(mailCounts.Mailboxes.OfDomain(domain.Name)), mailCounts.Mailboxes.Whole(), limits.EmailAccounts),
			countedRow("E-mail forwarders", strconv.Itoa(mailCounts.Forwarders.OfDomain(domain.Name)), mailCounts.Forwarders.Whole(), limits.Forwarders),
			countedRow("Autoresponders", strconv.Itoa(mailCounts.Autoresponders.OfDomain(domain.Name)), mailCounts.Autoresponders.Whole(), limits.Autoresponders),
			countedRow("MySQL databases", notCounted, databaseCount, limits.MySQLDatabases),
			countedRow("Domain pointers", strconv.Itoa(pointers[domain.Name]), total(pointers), limits.DomainPointers),
			countedRow("FTP accounts", strconv.Itoa(ftpCounts.OfDomain(domain.Name)), ftpCounts.Whole(), limits.FTPAccounts),
			switchRow("Shell access (SSH)", limits.SSH),
			switchRow("Secure socket layer (SSL)", limits.SSL),
			switchRow("CGI-bin", limits.CGI),
			switchRow("Anonymous FTP", limits.AnonymousFTP),
			switchRow("DNS control", limits.DNSControl),
		},
	}
	showInFrame(w, r, status, actor, accounts.LevelUser, "statistics", Page{
		Title:       statisticsPage.name,
		Description: "The limits count the whole account, not one domain. Over the bandwidth limit the site stops until next month.",
		Breadcrumb:  domainBreadcrumb(domain.Name),
		Content: Statistics{
			Logs: Toolbar{Links: []Link{
				{Name: "Apache usage log", Path: siteLogPath(domain.Name, "", logOfVisits)},
				{Name: "Apache error log", Path: siteLogPath(domain.Name, "", logOfErrors)},
				logBackupsPage.link(domain.Name),
			}},
			Usage:   usage,
			Account: []Detail{figure("Username", actor.Username), figure("Package", packageText(actor.PackageName)), figure("IP", address), figure("Name servers", strings.Join(nameServers, ", "))},
			Email:   email,
		},
	})
}

// countedRow is a row of something a limit counts: what the chosen domain has of it, what the
// whole account has, and the limit.
func countedRow(setting, ofDomain string, ofAccount int, limit accounts.Limit) Row {
	return Row{Cells: []Cell{{Text: setting}, {Text: ofDomain}, {Text: strconv.Itoa(ofAccount)}, {Text: limitText(limit)}}}
}

// switchRow is a row of something the account's limits turn on or off.
func switchRow(setting string, isOn bool) Row {
	status := Off
	if isOn {
		status = On
	}
	return Row{Cells: []Cell{{Text: setting}, {Text: notCounted}, {Status: status}, {Text: notCounted}}}
}

func ownEmailForm(domain, email string) Form {
	help := "Where warnings about this account's limits go."
	if email != "" && mailrules.CheckOutsideAddress(email) != nil {
		help += " " + noMailToAddressText
	}
	return Form{
		Action: ownEmailPath(domain),
		Submit: "Save",
		Fields: []Field{{
			Kind: Text, Name: accounts.FieldEmail, Label: "E-mail", Value: email, Required: true, Autocomplete: "email",
			Help: help,
		}},
	}
}

// saveOwnEmail handles Save of the e-mail address. An address that is refused is shown again
// as it was typed.
func (site *site) saveOwnEmail(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := r.PostFormValue(accounts.FieldEmail)
	err := site.accounts.SetOwnEmail(r.Context(), actor, typed)
	if err == nil {
		sendOnWithNotice(w, r, statisticsPage.path(domain.Name), noticeEmailSaved)
		return
	}
	if fieldError := errorForForm(w, err); fieldError != nil {
		site.showStatisticsWith(w, r, actor, domain, statusRefusedForm, ownEmailForm(domain.Name, typed).withError(fieldError))
	}
}

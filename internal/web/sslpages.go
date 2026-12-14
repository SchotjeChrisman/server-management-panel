package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/certificates"
	"serverpanel/internal/certrules"
	"serverpanel/internal/sites"
)

// This file holds SSL certificates of User level (130) and the pages behind its choices: Create
// a certificate (131), Certificate request (132), Paste a certificate and key (133) and CA root
// certificate (134). Every route is for an account with the SSL limit. No page shows a key, and
// no answer to a paste holds the text that was sent.

const (
	sslTitle = "SSL certificates"
	// coversShown is how many names "Covers" lists before "and N more".
	coversShown = 10
	// fieldChoice is the choice of SSL certificates, fieldKind the one of Create a certificate,
	// and fieldUseAuthorities the tick of CA root certificate.
	fieldChoice         = "choice"
	fieldKind           = "kind"
	fieldUseAuthorities = "use"
	kindSelfSigned      = "self-signed"
	kindRequest         = "request"
)

func sslPath(domain string) string {
	return "/user/domains/" + domain + "/ssl"
}

func sslBreadcrumb(domain string) []Link {
	return domainBreadcrumb(domain, Link{Name: sslTitle, Path: sslPath(domain)})
}

func (site *site) addSSLRoutes(mux *http.ServeMux) {
	const pages = domainPagesPath + "ssl"
	mux.Handle("GET "+pages, site.atSSLDomain(site.showSSL))
	mux.Handle("POST "+pages, site.atSSLDomain(site.saveSSLChoice))
	mux.Handle("POST "+pages+"/renew", site.atSSLDomain(site.renewCertificate))
	mux.Handle("GET "+pages+"/create", site.atSSLDomain(site.certificateForm))
	mux.Handle("POST "+pages+"/create", site.atSSLDomain(site.createCertificate))
	mux.Handle("GET "+pages+"/request", site.atSSLDomain(site.showCertificateRequest))
	mux.Handle("GET "+pages+"/paste", site.atSSLDomain(site.pasteForm))
	mux.Handle("POST "+pages+"/paste", site.atSSLDomain(site.storePasted))
	mux.Handle("GET "+pages+"/ca", site.atSSLDomain(site.authoritiesForm))
	mux.Handle("POST "+pages+"/ca", site.atSSLDomain(site.storeAuthorities))
}

// atSSLDomain guards a route of the certificate pages: atDomain's guard, for an account with the
// SSL limit.
func (site *site) atSSLDomain(handler domainHandler) http.Handler {
	return site.atDomain(func(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
		if !actor.Limits.SSL {
			refuse(w)
			return
		}
		handler(w, r, actor, domain)
	})
}

// SSLPage is the data of the page "ssl-certificates".
type SSLPage struct {
	Details []Detail
	// RenewPath is where "Renew now" posts to; empty: the domain serves no Let's Encrypt
	// certificate, and the card has no such action.
	RenewPath string
	// Lines are said under the details: the names not covered.
	Lines []string
	// TryFailure says why the last try of Let's Encrypt failed, with certbot's last lines in
	// TryOutput; empty: it did not fail.
	TryFailure string
	TryOutput  string
	// RequestDay is the day of the request that waits, with the pages that show it and take its
	// certificate; empty: none waits.
	RequestDay  string
	RequestPath string
	PastePath   string
	Form        Form
}

func (site *site) showSSL(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showSSLWith(w, r, actor, domain, notDone{status: http.StatusOK})
}

// showSSLWith shows SSL certificates; why is the answer's status and, after a request that was
// refused or failed, the reason.
func (site *site) showSSLWith(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, why notDone) {
	current, err := site.certificates.CurrentOf(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	page := SSLPage{Details: certificateDetails(current, site.now()), Form: sslChoiceForm(domain.Name, current)}
	if len(current.NotCovered) > 0 {
		page.Lines = append(page.Lines, notCoveredLine(current.NotCovered, domain.HTTPSRedirect != 0))
	}
	if current.Choice == certificates.ChoiceLetsEncrypt {
		page.RenewPath = sslPath(domain.Name) + "/renew"
	}
	if current.Row.Try.HasFailed {
		page.TryFailure, page.TryOutput = certificates.ErrNotIssued.Message, shownOutput(current.Row.Try.Output)
	}
	if current.Row.HasRequest() {
		page.RequestDay = dateText(current.Row.RequestMade)
		page.RequestPath, page.PastePath = sslPath(domain.Name)+"/request", sslPath(domain.Name)+"/paste"
	}
	if why.fieldError != nil {
		page.Form = page.Form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "ssl-certificates", Page{
		Title:      sslTitle,
		Breadcrumb: domainBreadcrumb(domain.Name),
		Message:    why.message,
		Content:    page,
	})
}

// notCoveredLine names the names the served certificate lacks, and says that the redirect to https
// leaves them alone when the domain has it.
func notCoveredLine(names []string, hasHTTPSRedirect bool) string {
	line := "Not covered: " + strings.Join(names, ", ") + "."
	if hasHTTPSRedirect {
		line += " These names are not sent to https."
	}
	return line
}

// shownOutput writes the lines of an output as one text, every byte outside 0x20 to 0x7E as "?".
func shownOutput(lines []string) string {
	shown := make([]string, len(lines))
	for index, line := range lines {
		shown[index] = certrules.PrintableASCII(line)
	}
	return strings.Join(shown, "\n")
}

// certificateDetails are the lines of the card "Current certificate".
func certificateDetails(current certificates.Current, now time.Time) []Detail {
	if !current.IsKnown {
		return []Detail{{Term: "Status", Value: Cell{Text: "Not known yet: the server's certificate was not looked at since the panel started."}}}
	}
	issuedBy := current.Served.IssuedBy
	if current.IsByThisServer {
		issuedBy = "This server"
	}
	return []Detail{
		{Term: "Status", Value: Cell{Status: Status(current.Status)}},
		{Term: "Issued by", Value: Cell{Text: issuedBy}},
		{Term: "Covers", Value: Cell{Text: coversText(current.Served.Names)}},
		{Term: "Expires", Value: Cell{Text: dayWithDistance(time.Unix(current.Served.ValidUntilUnix, 0), now)}},
	}
}

// coversText lists the first names of a certificate, then how many more it has.
func coversText(names []string) string {
	if len(names) <= coversShown {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(names[:coversShown], ", "), len(names)-coversShown)
}

// dayWithDistance writes a day as "14 February 2027, in 66 days" in the server's time zone:
// whole days until it, "today" under one day, "3 days ago" after it.
func dayWithDistance(moment, now time.Time) string {
	const day = 24 * time.Hour
	distance := moment.Sub(now)
	switch {
	case distance < 0:
		return fmt.Sprintf("%s, %s ago", dateText(moment), daysText(int(-distance/day)))
	case distance < day:
		return dateText(moment) + ", today"
	}
	return fmt.Sprintf("%s, in %s", dateText(moment), daysText(int(distance/day)))
}

func daysText(count int) string {
	if count == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", count)
}

// sslChoiceForm is the card "Certificate for this site", with the choice in use marked.
func sslChoiceForm(domain string, current certificates.Current) Form {
	servers := Option{Value: certificates.ChoiceServers, Label: "Use the server's certificate"}
	if current.Choice != certificates.ChoiceServers {
		servers.Help = "This removes the certificate now in use and its key from the server."
	}
	return Form{
		Action: sslPath(domain),
		Submit: "Save",
		Fields: []Field{{
			Kind: Radios, Name: fieldChoice, Label: "Certificate for this site", Value: current.Choice,
			Options: []Option{
				servers,
				{Value: certificates.ChoiceLetsEncrypt, Label: "Get a free Let's Encrypt certificate and renew it automatically"},
				{Value: certificates.ChoiceSelfSigned, Label: "Create your own self-signed certificate"},
				{Value: certificates.ChoiceRequest, Label: "Create a certificate request"},
				{Value: certificates.ChoicePasted, Label: "Paste a pre-generated certificate and key"},
			},
		}},
		Links: []Link{{Name: "Paste a CA root certificate", Path: sslPath(domain) + "/ca"}},
	}
}

// saveSSLChoice handles Save of SSL certificates. The server's certificate and Let's Encrypt are
// jobs; the last three choices lead to their page and change nothing.
func (site *site) saveSSLChoice(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	if _, err := site.sites.Finished(r.Context(), actor, domain.Name); err != nil {
		site.answerSSLChoice(w, r, actor, domain, err)
		return
	}
	switch r.PostFormValue(fieldChoice) {
	case certificates.ChoiceServers:
		watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Use the server's certificate for " + domain })
		err := site.certificates.UseServersCertificate(r.Context(), actor, domain.Name, watcher)
		site.answerSSLChoice(w, r, actor, domain, err)
	case certificates.ChoiceLetsEncrypt:
		site.requestLetsEncrypt(w, r, actor, domain)
	case certificates.ChoiceSelfSigned:
		http.Redirect(w, r, sslPath(domain.Name)+"/create?kind="+kindSelfSigned, http.StatusSeeOther)
	case certificates.ChoiceRequest:
		http.Redirect(w, r, sslPath(domain.Name)+"/create?kind="+kindRequest, http.StatusSeeOther)
	case certificates.ChoicePasted:
		http.Redirect(w, r, sslPath(domain.Name)+"/paste", http.StatusSeeOther)
	default:
		site.answerSSLChoice(w, r, actor, domain, &accounts.FieldError{Field: fieldChoice, Message: "Choose one of these."})
	}
}

func (site *site) answerSSLChoice(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, err error) {
	if err == nil {
		sendOnWithNotice(w, r, sslPath(domain.Name), noticeServersCertificateUsed)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showSSLWith(w, r, actor, domain, why)
	}
}

// renewCertificate handles "Renew now", the job of Let's Encrypt as Save with that choice runs it.
func (site *site) renewCertificate(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.requestLetsEncrypt(w, r, actor, domain)
}

// requestLetsEncrypt runs the job of Let's Encrypt for the domain and shows SSL certificates
// after it: with a notice when the certificate was issued, else with the reason.
func (site *site) requestLetsEncrypt(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	current, err := site.certificates.CurrentOf(r.Context(), domain)
	if err != nil {
		fail(w, err)
		return
	}
	what := whatRequestsCertificate
	if current.Choice == certificates.ChoiceLetsEncrypt {
		what = func(domain string) string { return "Renew certificate for " + domain }
	}
	err = site.certificates.RequestLetsEncrypt(r.Context(), actor, domain.Name, site.watchJobs(r, actor.Username, what))
	if err == nil {
		sendOnWithNotice(w, r, sslPath(domain.Name), noticeCertificateIssued)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showSSLWith(w, r, actor, domain, why)
	}
}

// whatRequestsCertificate names the Activity entry of a job of Let's Encrypt for a domain that
// serves no certificate from it yet.
func whatRequestsCertificate(domain string) string {
	return "Request certificate for " + domain
}

// certificateForm shows Create a certificate, with the kind the address names marked.
func (site *site) certificateForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	kind := kindSelfSigned
	if r.URL.Query().Get(fieldKind) == kindRequest {
		kind = kindRequest
	}
	typed := certrules.Subject{CommonName: "www." + domain.Name}
	site.showCertificateForm(w, r, actor, domain, kind, typed, notDone{status: http.StatusOK})
}

func (site *site) showCertificateForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, kind string, typed certrules.Subject, why notDone) {
	row, err := site.certificates.RowOf(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	requestHelp := "The text a certificate authority asks for when you buy a certificate."
	if row.HasRequest() {
		requestHelp += " This replaces the request of " + dateText(row.RequestMade) + ". A certificate signed for that one can then no longer be used."
	}
	form := Form{
		Action:     sslPath(domain.Name) + "/create",
		Columns:    5,
		Submit:     "Save",
		CancelPath: sslPath(domain.Name),
		Fields: []Field{
			{Kind: Radios, Name: fieldKind, Label: "Create", Value: kind, Wide: true, Options: []Option{
				{Value: kindSelfSigned, Label: "Your own self-signed certificate", Help: "Free, but visitors get a warning because nobody vouches for it."},
				{Value: kindRequest, Label: "A certificate request", Help: requestHelp},
			}},
			{Kind: Text, Name: certificates.FieldCountry, Label: "2-letter country code", Value: typed.Country, Required: true},
			{Kind: Text, Name: certificates.FieldState, Label: "State / province", Span: 2, Value: typed.State, Required: true},
			{Kind: Text, Name: certificates.FieldCity, Label: "City", Span: 2, Value: typed.City, Required: true},
			{Kind: Text, Name: certificates.FieldCompany, Label: "Company", Span: 3, Value: typed.Company, Required: true},
			{Kind: Text, Name: certificates.FieldDivision, Label: "Company division", Span: 2, Value: typed.Division},
			{Kind: Text, Name: certificates.FieldCommonName, Label: "Common name", Span: 3, IsCode: true, Value: typed.CommonName, Required: true, Help: "The exact address the certificate is for."},
			{Kind: Text, Name: certificates.FieldEmail, Label: "E-mail", Span: 2, Value: typed.Email, Required: true},
		},
	}
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "one-form", Page{
		Title:      "Create a certificate",
		Breadcrumb: sslBreadcrumb(domain.Name),
		Message:    why.message,
		Content:    form,
	})
}

// createCertificate handles Save of Create a certificate: a self-signed certificate is made and
// served, or a request made and shown.
func (site *site) createCertificate(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	typed := certrules.Subject{
		Country: r.PostFormValue(certificates.FieldCountry), State: r.PostFormValue(certificates.FieldState),
		City: r.PostFormValue(certificates.FieldCity), Company: r.PostFormValue(certificates.FieldCompany),
		Division: r.PostFormValue(certificates.FieldDivision), CommonName: r.PostFormValue(certificates.FieldCommonName),
		Email: r.PostFormValue(certificates.FieldEmail),
	}
	kind := r.PostFormValue(fieldKind)
	var err error
	switch kind {
	case kindSelfSigned:
		watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Create certificate for " + domain })
		err = site.certificates.CreateSelfSigned(r.Context(), actor, domain.Name, typed, watcher)
		if err == nil {
			sendOnWithNotice(w, r, sslPath(domain.Name), noticeCertificateCreated)
			return
		}
	case kindRequest:
		watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Create certificate request for " + domain })
		err = site.certificates.CreateRequest(r.Context(), actor, domain.Name, typed, watcher)
		if err == nil {
			sendOnWithNotice(w, r, sslPath(domain.Name)+"/request", noticeCertificateRequestCreated)
			return
		}
	default:
		kind = kindSelfSigned
		err = &accounts.FieldError{Field: fieldKind, Message: "Choose one of these."}
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showCertificateForm(w, r, actor, domain, kind, typed, why)
	}
}

// CertificateRequestPage is the data of the page "certificate-request".
type CertificateRequestPage struct {
	Text     string
	BackPath string
}

// showCertificateRequest shows the waiting request's text, which is public; while none waits
// there is no such page.
func (site *site) showCertificateRequest(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	row, err := site.certificates.RowOf(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	if !row.HasRequest() {
		http.NotFound(w, r)
		return
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelUser, "certificate-request", Page{
		Title: "Certificate request",
		Description: "Send this text to the certificate authority. Paste the signed certificate they return on Paste a certificate and key. " +
			"The key stays on this server and is not shown.",
		Breadcrumb: sslBreadcrumb(domain.Name),
		Content:    CertificateRequestPage{Text: row.RequestText, BackPath: sslPath(domain.Name)},
	})
}

func (site *site) pasteForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	site.showPasteForm(w, r, actor, domain, notDone{status: http.StatusOK})
}

// showPasteForm shows Paste a certificate and key. Its box is always empty: a refused paste is
// not sent back.
func (site *site) showPasteForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, why notDone) {
	row, err := site.certificates.RowOf(r.Context(), domain.Name)
	if err != nil {
		fail(w, err)
		return
	}
	description := "The private key first, then the certificate on the line after it."
	if row.HasRequest() {
		description += " For the request of " + dateText(row.RequestMade) + ", paste the certificate alone."
	}
	form := Form{
		Action:     sslPath(domain.Name) + "/paste",
		Submit:     "Save",
		CancelPath: sslPath(domain.Name),
		IsCode:     true,
		Fields:     []Field{{Kind: Textarea, Name: certificates.FieldText, Label: "Certificate and key", HidesLabel: true, Rows: 16, Required: true}},
	}
	if why.fieldError != nil {
		form = form.withError(why.fieldError)
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "one-form", Page{
		Title:       "Paste a certificate and key",
		Description: description,
		Breadcrumb:  sslBreadcrumb(domain.Name),
		Message:     why.message,
		Content:     form,
	})
}

// whatStoresCertificate names the entry of a pair stored for a domain: pasted, or put back by a
// restore.
func whatStoresCertificate(domain string) string {
	return "Store certificate for " + domain
}

// storePasted handles Save of Paste a certificate and key.
func (site *site) storePasted(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	watcher := site.watchJobs(r, actor.Username, whatStoresCertificate)
	authoritiesDropped, err := site.certificates.StorePasted(r.Context(), actor, domain.Name, r.PostFormValue(certificates.FieldText), watcher)
	if err == nil {
		notice := noticeCertificateStored
		if authoritiesDropped {
			notice = noticeCertificateStoredWithoutCA
		}
		sendOnWithNotice(w, r, sslPath(domain.Name), notice)
		return
	}
	if why, isForPage := whyNotDone(w, actor, domain, err); isForPage {
		site.showPasteForm(w, r, actor, domain, why)
	}
}

func (site *site) authoritiesForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	isPasted, text, err := site.certificates.Authorities(r.Context(), actor, domain.Name)
	if err != nil {
		answerServiceError(w, err)
		return
	}
	site.showAuthoritiesForm(w, r, actor, domain, isPasted, text, notDone{status: http.StatusOK})
}

// AuthoritiesPage is the data of the page "ca-certificate": the form for a pasted pair, else
// the line that says why there is none.
type AuthoritiesPage struct {
	IsPasted bool
	Form     Form
	BackPath string
}

func (site *site) showAuthoritiesForm(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain, isPasted bool, text string, why notDone) {
	page := AuthoritiesPage{IsPasted: isPasted, BackPath: sslPath(domain.Name)}
	description := "A CA certificate belongs to a pasted certificate. Paste a certificate and key first."
	if isPasted {
		description = ""
		page.Form = Form{
			Action:     sslPath(domain.Name) + "/ca",
			Submit:     "Save",
			CancelPath: sslPath(domain.Name),
			IsCode:     true,
			Fields: []Field{
				{Kind: Checkbox, Name: fieldUseAuthorities, Label: "Use a CA cert.", Checked: text != "" || why.fieldError != nil,
					Help: "Not always needed, but some certificates do not work without it. Also called a CA bundle."},
				{Kind: Textarea, Name: certificates.FieldText, Label: "CA certificates", HidesLabel: true, Value: text, Rows: 10},
			},
		}
		if why.fieldError != nil {
			page.Form = page.Form.withError(why.fieldError)
		}
	}
	showInFrame(w, r, why.status, actor, accounts.LevelUser, "ca-certificate", Page{
		Title:       "CA root certificate",
		Description: description,
		Breadcrumb:  sslBreadcrumb(domain.Name),
		Message:     why.message,
		Content:     page,
	})
}

// storeAuthorities handles Save of CA root certificate. A refused text is shown again: CA
// certificates are public.
func (site *site) storeAuthorities(w http.ResponseWriter, r *http.Request, actor accounts.Account, domain sites.Domain) {
	isUsed := r.PostFormValue(fieldUseAuthorities) == "on"
	text := r.PostFormValue(certificates.FieldText)
	watcher := site.watchJobs(r, actor.Username, func(domain string) string { return "Store CA certificates for " + domain })
	err := site.certificates.StoreAuthorities(r.Context(), actor, domain.Name, isUsed, text, watcher)
	if err == nil {
		sendOnWithNotice(w, r, sslPath(domain.Name), noticeAuthoritiesStored)
		return
	}
	why, isForPage := whyNotDone(w, actor, domain, err)
	if !isForPage {
		return
	}
	isPasted := !errors.Is(err, certificates.ErrAuthoritiesWithoutPaste)
	site.showAuthoritiesForm(w, r, actor, domain, isPasted, text, why)
}

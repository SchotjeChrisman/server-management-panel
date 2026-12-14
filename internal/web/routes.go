package web

import (
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/activity"
	"serverpanel/internal/alerts"
	"serverpanel/internal/apitokens"
	"serverpanel/internal/backups"
	"serverpanel/internal/certificates"
	"serverpanel/internal/checks"
	"serverpanel/internal/cronjobs"
	"serverpanel/internal/databases"
	"serverpanel/internal/deployments"
	"serverpanel/internal/dns"
	"serverpanel/internal/figures"
	"serverpanel/internal/files"
	"serverpanel/internal/firewall"
	"serverpanel/internal/ftp"
	"serverpanel/internal/gitservers"
	"serverpanel/internal/ips"
	"serverpanel/internal/lostpassword"
	"serverpanel/internal/mail"
	"serverpanel/internal/mailqueue"
	"serverpanel/internal/messages"
	"serverpanel/internal/notify"
	"serverpanel/internal/osupdates"
	"serverpanel/internal/panelupdate"
	"serverpanel/internal/perlmodules"
	"serverpanel/internal/processes"
	"serverpanel/internal/serverbackups"
	"serverpanel/internal/serverlogs"
	"serverpanel/internal/services"
	"serverpanel/internal/settings"
	"serverpanel/internal/signin"
	"serverpanel/internal/sitelogs"
	"serverpanel/internal/sites"
	"serverpanel/internal/sshkeys"
	"serverpanel/internal/usage"
	"serverpanel/internal/welcome"
)

// Parts is what the panel's pages are made of. The program puts it together and hands it to
// NewHandler.
type Parts struct {
	Accounts      *accounts.Service
	Sessions      *signin.Sessions
	FirstRun      *signin.FirstRun
	Settings      *settings.Store
	Messages      *messages.Service
	Welcome       *welcome.Store
	Activity      *activity.Log
	Tokens        *apitokens.Service
	Notifications *notify.Service
	IPs           *ips.Service
	Sites         *sites.Service
	DNS           *dns.Service
	Files         *files.Manager
	FTP           *ftp.Service
	Databases     *databases.Service
	Mail          *mail.Service
	CronJobs      *cronjobs.Service
	GitServers    *gitservers.Service
	Deployments   *deployments.Service
	Backups       *backups.Service
	ServerBackups *serverbackups.Service
	LostPassword  *lostpassword.Service
	// SiteLogs is where the web server writes the logs of the sites, which the pages read.
	SiteLogs sitelogs.Folder
	// PerlModules lists the Perl modules the server has.
	PerlModules *perlmodules.List
	// Services reads and controls the server's services and reads the figures of the machine.
	Services *services.Service
	// Firewall keeps the firewall the panel writes, its rules and its blocks.
	Firewall *firewall.Service
	// SSHKeys keeps the SSH keys of root and the accounts and the switch of password logins.
	SSHKeys *sshkeys.Service
	// OSUpdates reads and installs the operating system's updates and restarts the server.
	OSUpdates *osupdates.Service
	// ServerLogs reads the server's logs.
	ServerLogs *serverlogs.Reader
	// PanelUpdates checks for releases of the panel and updates it.
	PanelUpdates *panelupdate.Service
	// Usage keeps what the accounts used: bandwidth, disk space, the network and the file systems.
	Usage *usage.Service
	// Figures keeps what the monitoring's look measured of the server.
	Figures *figures.Service
	// Processes keeps the newest read of what runs on the server and stops a process of an account.
	Processes *processes.Service
	// MailQueue reads Exim's queue, sends on and deletes queued mail.
	MailQueue *mailqueue.Service
	// Checks keeps the site checks of the Admin level and of the users, and runs them.
	Checks *checks.Service
	// Alerts keeps the alert rules and the alerts they opened.
	Alerts *alerts.Service
	// API answers everything under /api/, behind the same guards as the pages.
	API http.Handler
	// KeepCertificate sees to it that the panel's own certificate is one for these names. The
	// page that saves the hostname calls it.
	KeepCertificate func(hostnames []string) error
	// Certificates keeps the server's two pairs for the hostname, which the page that saves the
	// hostname has the root service do.
	Certificates *certificates.Service
	// Now is the clock.
	Now func() time.Time
	// SetupCodePath is only shown: the first-run page tells the person where to find the code.
	SetupCodePath string
}

// site is what the handlers of every page share.
type site struct {
	accounts        *accounts.Service
	sessions        *signin.Sessions
	firstRun        *signin.FirstRun
	settings        *settings.Store
	messages        *messages.Service
	welcome         *welcome.Store
	activity        *activity.Log
	tokens          *apitokens.Service
	notifications   *notify.Service
	ips             *ips.Service
	sites           *sites.Service
	dns             *dns.Service
	files           *files.Manager
	ftp             *ftp.Service
	databases       *databases.Service
	mail            *mail.Service
	cronJobs        *cronjobs.Service
	gitServers      *gitservers.Service
	deployments     *deployments.Service
	backups         *backups.Service
	serverBackups   *serverbackups.Service
	lostPassword    *lostpassword.Service
	siteLogs        sitelogs.Folder
	perlModules     *perlmodules.List
	services        *services.Service
	firewall        *firewall.Service
	sshKeys         *sshkeys.Service
	osUpdates       *osupdates.Service
	serverLogs      *serverlogs.Reader
	panelUpdates    *panelupdate.Service
	usage           *usage.Service
	figures         *figures.Service
	processes       *processes.Service
	mailQueue       *mailqueue.Service
	checks          *checks.Service
	alerts          *alerts.Service
	keepCertificate func(hostnames []string) error
	certificates    *certificates.Service
	now             func() time.Time
	setupCodePath   string
}

// apiPath is where the API is: everything below it is for scripts with a token, not for pages.
const apiPath = "/api/"

// NewHandler returns the whole panel as one handler: every route, behind the guards every route
// gets. Each level registers its own routes in its own file.
func NewHandler(parts Parts) http.Handler {
	site := &site{
		accounts: parts.Accounts, sessions: parts.Sessions, firstRun: parts.FirstRun, settings: parts.Settings,
		messages: parts.Messages, welcome: parts.Welcome, activity: parts.Activity, tokens: parts.Tokens,
		notifications: parts.Notifications, ips: parts.IPs, sites: parts.Sites, dns: parts.DNS, files: parts.Files, ftp: parts.FTP, databases: parts.Databases, mail: parts.Mail, cronJobs: parts.CronJobs, gitServers: parts.GitServers, deployments: parts.Deployments, backups: parts.Backups, serverBackups: parts.ServerBackups, lostPassword: parts.LostPassword, siteLogs: parts.SiteLogs, perlModules: parts.PerlModules, services: parts.Services, firewall: parts.Firewall, sshKeys: parts.SSHKeys, osUpdates: parts.OSUpdates, serverLogs: parts.ServerLogs, usage: parts.Usage, figures: parts.Figures, processes: parts.Processes, mailQueue: parts.MailQueue, checks: parts.Checks, alerts: parts.Alerts, panelUpdates: parts.PanelUpdates,
		keepCertificate: parts.KeepCertificate, certificates: parts.Certificates, now: parts.Now, setupCodePath: parts.SetupCodePath,
	}
	mux := http.NewServeMux()
	mux.Handle("GET "+staticPath, StaticFiles())
	mux.Handle(apiPath, parts.API)
	site.addPublicRoutes(mux)
	site.addAdminRoutes(mux)
	site.addResellerRoutes(mux)
	site.addUserRoutes(mux)
	// A POST from another site is refused before its body is read, and a request under a name
	// that is not the panel's before anything else: no cookie of it is read.
	guarded := http.NewCrossOriginProtection().Handler(refuseForeignSource(capBody(mux)))
	return withHeaders(site.refuseForeignHost(guarded))
}

const staticPath = "/static/"

// contentSecurityPolicy lets a page load and post to nothing but the panel itself, and be
// framed by nobody. The templates have no inline script or style to break under it.
const contentSecurityPolicy = "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

// withHeaders gives every answer the headers that say what a browser may do with it. A static
// file may be kept by the browser; nothing else may, because every page is somebody's own.
func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		if !strings.HasPrefix(r.URL.Path, staticPath) {
			header.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

// The names the panel answers under on the server itself, whatever its hostname is: first run
// goes through an SSH tunnel to one of them.
var loopbackNames = []string{"localhost", "127.0.0.1", "[::1]"}

// refuseForeignHost answers only under the panel's own names. A cookie is not kept apart by port
// (RFC 6265 section 8.5), so a panel that answered as https://customer-domain:2222 would hand its
// session cookie to that customer's site.
func (site *site) refuseForeignHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !site.isOwnName(r) {
			http.Error(w, "The panel does not answer under this name.", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isOwnName says whether the request asks for the panel by a name it answers under: its
// hostname, the previous hostname while that is kept, or a loopback name on a connection that
// arrived at a loopback address of the server.
func (site *site) isOwnName(r *http.Request) bool {
	name := nameAsked(r.Host)
	if slices.Contains(site.settings.Current().Hostnames(), name) {
		return true
	}
	return slices.Contains(loopbackNames, name) && arrivedAtLoopback(r)
}

// nameAsked returns a Host header without its port, its ASCII letters in lower case.
// Other letters stay as they are: no hostname holds one, so such a name is nobody's.
func nameAsked(host string) string {
	name := host
	// An IPv6 address in brackets holds colons of its own; a port follows the bracket.
	if colon := strings.LastIndexByte(host, ':'); colon >= 0 && !strings.HasSuffix(host, "]") {
		name = host[:colon]
	}
	return lowerASCII(name)
}

// lowerASCII returns a text with its ASCII letters in lower case and every other character as it is.
func lowerASCII(text string) string {
	return strings.Map(func(character rune) rune {
		if character >= 'A' && character <= 'Z' {
			return character + ('a' - 'A')
		}
		return character
	}, text)
}

// arrivedAtLoopback says whether the connection came in on a loopback address of the server,
// which only a program on the server itself, an SSH tunnel included, can reach.
func arrivedAtLoopback(r *http.Request) bool {
	local, isTCP := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	return isTCP && local.IP.IsLoopback()
}

// refuseForeignSource refuses a POST whose Origin or Referer is not of the panel itself, over
// HTTPS and under the name this request asks. CrossOriginProtection lets a request pass that has
// neither Sec-Fetch-Site nor Origin, and believes Sec-Fetch-Site over an Origin that says otherwise.
func refuseForeignSource(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && comesFromElsewhere(r) {
			http.Error(w, "The request comes from another site.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// comesFromElsewhere reports whether the request carries an Origin that is not exactly the
// panel's own, or a Referer that is not an address below it.
func comesFromElsewhere(r *http.Request) bool {
	own := "https://" + r.Host
	if slices.ContainsFunc(r.Header.Values("Origin"), func(origin string) bool { return origin != own }) {
		return true
	}
	return slices.ContainsFunc(r.Header.Values("Referer"), func(referer string) bool {
		return !strings.HasPrefix(referer, own+"/")
	})
}

// maxBodyBytes is the largest request body the panel reads, but for the routes in ownBodyCaps
// and the upload.
const maxBodyBytes = 64 << 10

// ownBodyCaps are the routes that read more than maxBodyBytes, with the cap each has instead.
var ownBodyCaps = map[string]int64{editPath: editBodyBytes}

// capBody refuses a request whose body is over its cap, is a form that cannot be read, or
// says one thing twice.
// The form is read here, so a handler never sees half of one: it takes its fields from
// r.PostFormValue, which holds what the body carried and nothing from the address. An upload is
// the exception: its handler reads its body as it comes, under caps of its own.
func capBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isUpload(r) {
			if saysOneThingTwice(r) {
				answerUnreadable(w)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, bodyCapOf(r))
		err := r.ParseForm()
		if err == nil {
			// A body that is not a form was not read by ParseForm. Reading it to its end makes
			// the cap count for it as well.
			_, err = io.Copy(io.Discard, r.Body)
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			answerTooLarge(w)
			return
		}
		if err != nil || saysOneThingTwice(r) {
			answerUnreadable(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isUpload(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == uploadPath
}

func bodyCapOf(r *http.Request) int64 {
	if limit, hasOwnCap := ownBodyCaps[r.URL.Path]; hasOwnCap {
		return limit
	}
	return maxBodyBytes
}

func answerTooLarge(w http.ResponseWriter) {
	http.Error(w, "The request is larger than the panel reads.", http.StatusRequestEntityTooLarge)
}

func answerUnreadable(w http.ResponseWriter) {
	http.Error(w, "The request cannot be read.", http.StatusBadRequest)
}

// saysOneThingTwice reports whether a request that changes something gives a field more than
// once or carries fields in its address. A handler acts on the first value in the body only, so
// a second username would go by unchecked; such a request is refused as a whole instead.
func saysOneThingTwice(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	if r.URL.RawQuery != "" {
		return true
	}
	for name, values := range r.PostForm {
		if name != TickedField && len(values) > 1 {
			return true
		}
	}
	return false
}

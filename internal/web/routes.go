package web

import (
	"errors"
	"io"
	"net/http"
	"net/url"

	"serverpanel/internal/accounts"
	"serverpanel/internal/signin"
)

// site is what the handlers of every page share.
type site struct {
	accounts *accounts.Service
	sessions *signin.Sessions
	firstRun *signin.FirstRun
	// setupCodePath is only shown: the first-run page tells the person where to find the code.
	setupCodePath string
}

// NewHandler returns the whole panel as one handler: every route, behind the two guards every
// route gets. Each level registers its own routes in its own file.
func NewHandler(service *accounts.Service, sessions *signin.Sessions, firstRun *signin.FirstRun, setupCodePath string) http.Handler {
	site := &site{accounts: service, sessions: sessions, firstRun: firstRun, setupCodePath: setupCodePath}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", StaticFiles())
	site.addPublicRoutes(mux)
	site.addAdminRoutes(mux)
	site.addResellerRoutes(mux)
	site.addUserRoutes(mux)
	// A POST from another site is refused first, before its body is read.
	return http.NewCrossOriginProtection().Handler(refuseForeignSource(capBody(mux)))
}

// refuseForeignSource refuses a POST whose Origin or Referer names another host than the one
// asked. CrossOriginProtection lets a request pass that has neither Sec-Fetch-Site nor Origin,
// and believes Sec-Fetch-Site over an Origin that says otherwise.
func refuseForeignSource(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && (namesAnotherHost(r, "Origin") || namesAnotherHost(r, "Referer")) {
			http.Error(w, "The request comes from another site.", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// namesAnotherHost reports whether the header is sent and holds anything but an address on the
// host this request asks.
func namesAnotherHost(r *http.Request, header string) bool {
	value := r.Header.Get(header)
	if value == "" {
		return false
	}
	source, err := url.Parse(value)
	return err != nil || source.Host != r.Host
}

// maxBodyBytes is the largest request body the panel reads.
const maxBodyBytes = 64 << 10

// capBody refuses a request whose body is over maxBodyBytes, is a form that cannot be read, or
// says one thing twice.
// The form is read here, so a handler never sees half of one: it takes its fields from
// r.PostFormValue, which holds what the body carried and nothing from the address.
func capBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		err := r.ParseForm()
		if err == nil {
			// A body that is not a form was not read by ParseForm. Reading it to its end makes
			// the cap count for it as well.
			_, err = io.Copy(io.Discard, r.Body)
		}
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "The request is larger than the panel reads.", http.StatusRequestEntityTooLarge)
			return
		}
		if err != nil || saysOneThingTwice(r) {
			http.Error(w, "The request cannot be read.", http.StatusBadRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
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

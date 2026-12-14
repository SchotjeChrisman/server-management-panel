package checks

import (
	"net/url"
	"slices"

	"serverpanel/internal/accounts"
	"serverpanel/internal/monitorrules"
)

// The names of a check's form fields.
const (
	FieldName           = "name"
	FieldEvery          = "every"
	FieldSeconds        = "seconds"
	FieldFailures       = "failures"
	FieldAddress        = "address"
	FieldExpectedStatus = "expected-status"
	FieldPageText       = "page-text"
	FieldCertificate    = "certificate"
	FieldHost           = "host"
	FieldPort           = "port"
	FieldRecordName     = "record-name"
	FieldRecordType     = "record-type"
	FieldExpected       = "expected"
)

// A Web page's address is posted whole but stored as a scheme, a host, a port and a path. The
// host and the port are Port's fields; the scheme and the path, posted apart by these names, are a
// Web page's, so a form of another kind that carries them is refused like one with an address.
const (
	partScheme = "scheme"
	partPath   = "path"
)

// TickedValue is what a ticked box posts.
const TickedValue = "on"

// fieldsOfKind are the fields only one kind has. A form that posts a field of another kind was
// not made by the panel and is refused.
var fieldsOfKind = map[monitorrules.Kind][]string{
	monitorrules.KindWeb:  {FieldAddress, FieldExpectedStatus, FieldPageText, FieldCertificate, partScheme, partPath},
	monitorrules.KindPort: {FieldHost, FieldPort},
	monitorrules.KindPing: {FieldHost},
	monitorrules.KindDNS:  {FieldRecordName, FieldRecordType, FieldExpected},
}

const (
	refusalSiteAddress = "Give an address of this site: its domain or another name it answers on, and no port."
	refusalSitePort    = "A site of this server is asked on port 80 or 443. Leave the port out."
)

// form is what a check's form posted for a check of the kind. sites are the names of this
// server's sites. With isNamed false the name is left out, as "Test now" needs none.
type form struct {
	owner   Owner
	kind    monitorrules.Kind
	typed   url.Values
	sites   map[string]Site
	isNamed bool
}

// read takes the form's fields as a check. A field that breaks its rule is a
// *accounts.FieldError; a field of another kind, or a kind a user may not make, is
// accounts.ErrNotAllowed.
func (service *Service) read(form form) (Check, error) {
	if !form.kind.IsKnown() || (form.owner.IsUser() && form.kind != monitorrules.KindWeb) || form.hasFieldOfOtherKind() {
		return Check{}, accounts.ErrNotAllowed
	}
	check := Check{Owner: form.owner, Kind: form.kind}
	var err error
	if form.isNamed {
		if check.Name, err = monitorrules.CheckName(form.typed.Get(FieldName)); err != nil {
			return Check{}, fieldError(FieldName, err)
		}
	}
	if check.Every, err = monitorrules.ParseEverySeconds(form.typed.Get(FieldEvery)); err != nil {
		return Check{}, fieldError(FieldEvery, err)
	}
	if check.Seconds, err = monitorrules.ParseTimeoutSeconds(form.typed.Get(FieldSeconds)); err != nil {
		return Check{}, fieldError(FieldSeconds, err)
	}
	if check.FailuresForDown, err = monitorrules.ParseFailuresForDown(form.typed.Get(FieldFailures)); err != nil {
		return Check{}, fieldError(FieldFailures, err)
	}
	switch form.kind {
	case monitorrules.KindWeb:
		err = service.readWebPage(form, &check)
	case monitorrules.KindPort:
		err = service.readPort(form, &check)
	case monitorrules.KindPing:
		err = service.readPing(form, &check)
	case monitorrules.KindDNS:
		err = service.readRecord(form, &check)
	}
	return check, err
}

func (form form) hasFieldOfOtherKind() bool {
	for _, names := range fieldsOfKind {
		for _, name := range names {
			if _, isPosted := form.typed[name]; isPosted && !slices.Contains(fieldsOfKind[form.kind], name) {
				return true
			}
		}
	}
	return false
}

// readWebPage reads a Web page's fields. A user's address must name its own site without a
// port; an admin's may name a site of this server only without a port, as the site is asked
// at the panel's own address for it on port 80 or 443.
func (service *Service) readWebPage(form form, check *Check) error {
	address, err := monitorrules.ParseAddress(form.typed.Get(FieldAddress), service.reach.OwnNames())
	if err != nil {
		return fieldError(FieldAddress, err)
	}
	site, isSite := form.sites[address.Host]
	if form.owner.IsUser() && (!isSite || site.Domain != form.owner.Domain || address.Port != 0) {
		return &accounts.FieldError{Field: FieldAddress, Message: refusalSiteAddress}
	}
	if isSite && address.Port != 0 {
		return &accounts.FieldError{Field: FieldAddress, Message: refusalSitePort}
	}
	check.Address = address
	if check.ExpectedStatus, err = monitorrules.ParseExpectedStatus(form.typed.Get(FieldExpectedStatus)); err != nil {
		return fieldError(FieldExpectedStatus, err)
	}
	if check.PageText, err = monitorrules.CheckPageText(form.typed.Get(FieldPageText)); err != nil {
		return fieldError(FieldPageText, err)
	}
	check.WarnsOfCertificate = form.typed.Get(FieldCertificate) == TickedValue
	return nil
}

func (service *Service) readPort(form form, check *Check) error {
	host := form.typed.Get(FieldHost)
	if err := monitorrules.CheckHost(host, service.reach.OwnNames()); err != nil {
		return fieldError(FieldHost, err)
	}
	port, err := monitorrules.ParseCheckPort(form.typed.Get(FieldPort))
	if err != nil {
		return fieldError(FieldPort, err)
	}
	check.Address = monitorrules.Address{Host: host, Port: port}
	return nil
}

func (service *Service) readPing(form form, check *Check) error {
	host := form.typed.Get(FieldHost)
	if err := monitorrules.CheckHost(host, service.reach.OwnNames()); err != nil {
		return fieldError(FieldHost, err)
	}
	if !service.reach.MayPing() {
		return &accounts.FieldError{Message: pingRefusal}
	}
	check.Address = monitorrules.Address{Host: host}
	return nil
}

func (service *Service) readRecord(form form, check *Check) error {
	name := form.typed.Get(FieldRecordName)
	if err := monitorrules.CheckHost(name, service.reach.OwnNames()); err != nil {
		return fieldError(FieldRecordName, err)
	}
	recordType := form.typed.Get(FieldRecordType)
	if err := monitorrules.CheckRecordType(recordType); err != nil {
		return fieldError(FieldRecordType, err)
	}
	expected, err := monitorrules.CheckExpectedAnswer(form.typed.Get(FieldExpected))
	if err != nil {
		return fieldError(FieldExpected, err)
	}
	check.Address = monitorrules.Address{Host: name}
	check.RecordType, check.ExpectedAnswer = recordType, expected
	return nil
}

func fieldError(field string, err error) error {
	return &accounts.FieldError{Field: field, Message: err.Error()}
}

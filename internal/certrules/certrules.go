// Package certrules holds every rule on certificates and their keys: reading a pasted key and
// certificate, the fields of a certificate's subject, the facts a page shows of a certificate,
// the order of CA certificates, whether a certificate covers a name, making a key, a request and
// a self-signed certificate, and the bytes of a pair file. The web part checks what a person
// pasted or typed with these functions, and the root service checks every field of a request
// with the same ones again before it stores anything. All of them are pure: the clock and the
// source of randomness come in as values, and no file is read. The package uses nothing of the
// panel but rules that stand elsewhere already: the hostname rule of siterules, the outside
// address of mailrules and the text rule of plaintext.
//
// No error of this package quotes a pasted text or holds any part of a key. An error is a
// sentence to show at the field.
//
//	pem.go          reading PEM text with nothing but white space between the blocks
//	pasted.go       a pasted key and certificate (133)
//	keys.go         the kinds of key taken, and making a key
//	authorities.go  CA certificates and their order (134)
//	facts.go        the facts of a certificate, and whether it covers a name
//	subject.go      the fields of a certificate's subject (131)
//	making.go       a self-signed certificate, a certificate request and its key
//	pairfile.go     the bytes of a pair file and of a request's key file
//	issued.go       the certificates an authority handed back for a request
package certrules

import "time"

// The most a text, a list and a field may hold.
const (
	// MaxPastedBytes is the most a pasted key and certificate may be.
	MaxPastedBytes = 16384
	// MaxAuthoritiesBytes is the most the pasted CA certificates may be.
	MaxAuthoritiesBytes = 32768
	// MaxAuthorities is the most CA certificates a pair holds.
	MaxAuthorities = 8
	// MaxSubjectFieldBytes is the bound X.520 gives an organisation's name.
	MaxSubjectFieldBytes = 64
	// maxStoredNames is the most DNS names a certificate that is stored may have.
	maxStoredNames = 300
)

// dayLayout is how a day is written in a sentence, as the pages draw it.
const dayLayout = "2 January 2006"

// day writes a moment as the day it falls on in the time zone of now, which is the server's.
func day(moment, now time.Time) string {
	return moment.In(now.Location()).Format(dayLayout)
}

// Package mailrules holds every rule on what the e-mail pages are given: a mail name, a mail
// password and size, an outside address, a forwarder's destination, a catch-all, the text of an
// automatic reply, a block, a vacation's days, and the hash doveadm prints. The web part checks
// what a person typed with these functions, and the root service checks every field of a request
// with the same ones again before it writes a file Exim or Dovecot reads. All of them are pure,
// and the package uses nothing of the panel but rules that stand elsewhere already: the hostname
// and domain rules of siterules, the password rule of filerules and the text rule of plaintext.
//
// A name, an address, a destination and a block that pass their rule hold none of `:`, `|`, `/`,
// `\`, `$`, `{`, `}`, `"`, `,` (but between the addresses of a destination), `;`, `*`, `!`, `^`,
// a space (but between the words of a word block) or a control character, each of which means
// something in the files Exim reads. A text reaches Exim only as a file it sends as it is. A form
// makes typed capitals small before the check where the plan says so; the root service gets what
// the form stored and refuses capitals. An error is a sentence to show at the field.
package mailrules

// The most a domain can have of each, whatever its account's package says.
const (
	MaxMailboxesPerDomain      = 500
	MaxForwardersPerDomain     = 500
	MaxAutorespondersPerDomain = 500
	MaxBlocksPerDomain         = 200
)

// MaxMessageKB is the largest message the server takes, Exim's message_size_limit of 50M, in
// kilobytes.
const MaxMessageKB = 51200

const (
	lowerCaseLetters = "abcdefghijklmnopqrstuvwxyz"
	upperCaseLetters = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	letters          = lowerCaseLetters + upperCaseLetters
	digits           = "0123456789"
)

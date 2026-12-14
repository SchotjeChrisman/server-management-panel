package web

import "serverpanel/internal/mailrules"

// noMailToAddressText is what a page says under an address that milestone 1's rule took and
// the mail server does not: it holds a sign that means something in the files Exim reads.
const noMailToAddressText = "This address gets no mail from the panel: the mail server does not take one of its signs."

// mailHelp is the help under an address the panel mails to: cannotSendText while the server
// cannot send mail, the sentence above for an address the mail server does not take, and nothing
// otherwise. Without a hostname the panel sends nothing; that the mail server is not installed
// only the root service can tell, when it is asked to send.
func mailHelp(address string, canSendMail bool, cannotSendText string) string {
	switch {
	case !canSendMail:
		return cannotSendText
	case address != "" && mailrules.CheckOutsideAddress(address) != nil:
		return noMailToAddressText
	}
	return ""
}

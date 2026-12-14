package web

import "net/http"

// This file holds the messages a page shows in its corner after a POST that worked. The browser
// is sent on with "?notice=<key>", and the page it lands on shows the message of that key. The
// address carries the key alone, so nobody can make the panel say words of their own: a key
// that is not in the table shows nothing.

// paramNotice is the name a notice travels under in the address.
const paramNotice = "notice"

// The keys of the notices.
const (
	noticeAccountCreated    = "account-created"
	noticeAccountModified   = "account-modified"
	noticeAccountsSuspended = "accounts-suspended"
	noticeAccountsDeleted   = "accounts-deleted"
	noticeCommentsSaved     = "comments-saved"
	noticePackageAdded      = "package-added"
	noticePackageSaved      = "package-saved"
	noticePackagesDeleted   = "packages-deleted"
	noticeAppearanceChanged = "appearance-changed"
	noticeDeviceSignedOut   = "device-signed-out"
	noticeOthersSignedOut   = "others-signed-out"
	noticeTwoStepOff        = "two-step-off"

	noticeAccountCreatedUnwelcomed = "account-created-without-welcome"
	noticeWelcomeSaved             = "welcome-message-saved"
	noticeWelcomeReset             = "welcome-message-reset"
	noticeMessageSent              = "message-sent"
	noticeMessagesDeleted          = "messages-deleted"
	noticeCopyAddressSaved         = "copy-address-saved"
	noticeTicketCreated            = "ticket-created"
	noticeReplySaved               = "reply-saved"
	noticeTicketStatusSaved        = "ticket-status-saved"
	noticeTicketOptionsSaved       = "ticket-options-saved"

	noticeSettingsSaved      = "settings-saved"
	noticeTokenRevoked       = "token-revoked"
	noticeNotificationsSaved = "notifications-saved"
)

var notices = map[string]Alert{
	noticeAccountCreated:    {Kind: Success, Title: "Account created"},
	noticeAccountModified:   {Kind: Success, Title: "Account modified", Text: "The account has its new limits."},
	noticeAccountsSuspended: {Kind: Success, Title: "Suspension changed", Text: "Each ticked account that was active is suspended, and each that was suspended is active again."},
	noticeAccountsDeleted:   {Kind: Success, Title: "Accounts deleted", Text: "The ticked accounts are gone, with their system users and home folders."},
	noticeCommentsSaved:     {Kind: Success, Title: "Comments saved"},
	noticePackageAdded:      {Kind: Success, Title: "Package added"},
	noticePackageSaved:      {Kind: Success, Title: "Package saved", Text: "Every account on this package has the new limits."},
	noticePackagesDeleted:   {Kind: Success, Title: "Packages deleted"},
	noticeAppearanceChanged: {Kind: Success, Title: "Appearance changed"},
	noticeDeviceSignedOut:   {Kind: Success, Title: "Device signed out"},
	noticeOthersSignedOut:   {Kind: Success, Title: "Signed out everywhere else"},
	noticeTwoStepOff:        {Kind: Success, Title: "Two-step sign-in is off"},

	noticeAccountCreatedUnwelcomed: {Kind: Warning, Title: "Account created", Text: welcomeNotStored},
	noticeWelcomeSaved:             {Kind: Success, Title: "Message saved", Text: "New accounts get this text from now on."},
	noticeWelcomeReset:             {Kind: Success, Title: "Message reset", Text: "New accounts get the default text again."},
	noticeMessageSent:              {Kind: Success, Title: "Message sent"},
	noticeMessagesDeleted:          {Kind: Success, Title: "Messages deleted"},
	noticeCopyAddressSaved:         {Kind: Success, Title: "Copy address saved"},
	noticeTicketCreated:            {Kind: Success, Title: "Ticket created"},
	noticeReplySaved:               {Kind: Success, Title: "Reply saved"},
	noticeTicketStatusSaved:        {Kind: Success, Title: "Status saved"},
	noticeTicketOptionsSaved:       {Kind: Success, Title: "Ticket options saved"},

	noticeSettingsSaved:      {Kind: Success, Title: "Settings saved"},
	noticeTokenRevoked:       {Kind: Success, Title: "Token revoked", Text: "A script that still sends it is refused from now on."},
	noticeNotificationsSaved: {Kind: Success, Title: "Notification settings saved"},
}

// sendOnWithNotice answers a POST that worked: the browser goes on to the page at path, which
// shows the notice of this key in its corner.
func sendOnWithNotice(w http.ResponseWriter, r *http.Request, path, key string) {
	http.Redirect(w, r, path+"?"+paramNotice+"="+key, http.StatusSeeOther)
}

// noticeOf returns the message the address of a request asks the page to show, or none.
func noticeOf(r *http.Request) Alert {
	if r.Method != http.MethodGet {
		return Alert{}
	}
	return notices[r.URL.Query().Get(paramNotice)]
}

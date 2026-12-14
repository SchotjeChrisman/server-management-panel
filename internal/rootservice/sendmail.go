package rootservice

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"

	"serverpanel/internal/mailrules"
	"serverpanel/internal/mailserver"
	"serverpanel/internal/rootapi"
	"serverpanel/internal/siterules"
)

const (
	// maxPanelMessages is how many messages of the panel send_mail hands to Exim within
	// panelMessagesCountedOver.
	maxPanelMessages         = 300
	panelMessagesCountedOver = time.Hour
)

var (
	errNoMailHostnameYet    = errors.New("the mail server has no hostname yet")
	errTooManyPanelMessages = errors.New("the panel has sent as many messages as it may within an hour")
	errBrokenMailHostname   = errors.New("the hostname file of the mail server does not hold one hostname")
)

// panelMailCount holds the moments at which send_mail handed a message to Exim within the last
// hour. It lives in memory, so a restart of the root service starts it again.
type panelMailCount struct {
	lock    sync.Mutex
	moments []time.Time
}

// hasRoom says whether the hour before now holds fewer messages than the panel may send.
func (count *panelMailCount) hasRoom(now time.Time) bool {
	count.lock.Lock()
	defer count.lock.Unlock()
	count.moments = momentsAfter(count.moments, now.Add(-panelMessagesCountedOver))
	return len(count.moments) < maxPanelMessages
}

// note counts a message handed to Exim at now.
func (count *panelMailCount) note(now time.Time) {
	count.lock.Lock()
	defer count.lock.Unlock()
	count.moments = append(count.moments, now)
}

// momentsAfter drops the moments, oldest first, that are not after the start.
func momentsAfter(moments []time.Time, start time.Time) []time.Time {
	for len(moments) > 0 && !moments[0].After(start) {
		moments = moments[1:]
	}
	return moments
}

// sendMail puts one message of the panel into Exim's queue. Exim's queue runner sends it: the
// root service's unit has no network of its own.
func (job *job) sendMail(fields rootapi.MailMessageFields) error {
	if err := checkMailMessage(fields); err != nil {
		return withCode(rootapi.CodeInvalid, err)
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return err
	}
	hostname, err := job.mailHostname()
	if err != nil {
		return err
	}
	now := time.Now()
	if !job.panelMail.hasRoom(now) {
		return withCode(rootapi.CodeTooMany, errTooManyPanelMessages)
	}
	// The receiver passed the outside address rule, so it cannot begin with "-", and "--" ends
	// Exim's options all the same.
	queue := Command{
		Program:   eximProgram,
		Arguments: []string{"-odq", "-oi", "-f", mailserver.SenderLocalPart, "--", fields.To},
		Input:     string(mailserver.Message(hostname, fields.To, fields.Subject, fields.Text)),
	}
	if err := job.run(queue); err != nil {
		return withCode(rootapi.CodeFailed, err)
	}
	job.panelMail.note(now)
	job.say("queued a message of the panel")
	return nil
}

func checkMailMessage(fields rootapi.MailMessageFields) error {
	if err := mailrules.CheckOutsideAddress(fields.To); err != nil {
		return err
	}
	if err := mailrules.CheckSubject(fields.Subject); err != nil {
		return err
	}
	return mailrules.CheckMessageText(fields.Text)
}

// mailHostname reads the hostname write_mail_server gave the mail servers. Before that there is
// none, and nothing can be sent.
func (job *job) mailHostname() (string, error) {
	content, err := os.ReadFile(job.path(mailHostnameFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", withCode(rootapi.CodeUnreachable, errNoMailHostnameYet)
	}
	if err != nil {
		return "", withCode(rootapi.CodeFailed, err)
	}
	hostname, hasLineEnd := strings.CutSuffix(string(content), "\n")
	if !hasLineEnd || !siterules.IsHostname(hostname) {
		return "", withCode(rootapi.CodeFailed, errBrokenMailHostname)
	}
	return hostname, nil
}

package rootservice

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"

	"serverpanel/internal/rootapi"
)

// readMailUsage has the account-work copy read the maildirsize file of every mailbox the domain's
// mailboxes file lists, the account's own among them. The account can write those files, so
// the copy reads them as the account and the numbers are for the page alone.
func (job *job) readMailUsage(fields rootapi.DomainFields) (jsontext.Value, error) {
	account, err := job.accountOwningDomain(fields.Username, fields.Domain)
	if err != nil {
		return nil, err
	}
	if err := job.checkMailServerIsInstalled(); err != nil {
		return nil, err
	}
	mailboxes, isThere, err := job.readMailboxes(fields.Username, fields.Domain)
	if err != nil {
		return nil, err
	}
	if !isThere {
		return nil, withCode(rootapi.CodeMissing, errNoMailDomainFolder)
	}
	folderOf := map[string]string{fields.Username: ""}
	for _, mailbox := range mailboxes {
		folderOf[mailbox.Name] = mailboxFolderInHome(fields.Username, fields.Domain, mailbox.Name)
	}
	bytesOfFolder, err := job.readMaildirsizes(account, folderOf)
	if err != nil {
		return nil, withCode(rootapi.CodeFailed, err)
	}
	usage := rootapi.MailUsage{Bytes: map[string]int64{}}
	for name, folder := range folderOf {
		if bytes, isCounted := bytesOfFolder[folder]; isCounted {
			usage.Bytes[name] = bytes
		}
	}
	return json.Marshal(usage)
}

func (job *job) readMaildirsizes(account Account, folderOf map[string]string) (map[string]int64, error) {
	folders := make([]string, 0, len(folderOf))
	for _, folder := range folderOf {
		folders = append(folders, folder)
	}
	result, err := job.accountWork(account, AccountTask{Operation: rootapi.ReadMailUsage, Paths: folders})
	if err != nil {
		return nil, err
	}
	var bytesOfFolder map[string]int64
	if err := json.Unmarshal(result, &bytesOfFolder); err != nil {
		return nil, fmt.Errorf("account work answered what is no usage: %w", err)
	}
	return bytesOfFolder, nil
}

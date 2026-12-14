package web

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"serverpanel/internal/accounts"
	"serverpanel/internal/dns"
	"serverpanel/internal/dnsrules"
	"serverpanel/internal/sites"
	"serverpanel/internal/steps"
)

// This file holds the pages of a domain's zone: DNS records (085) and MX records (129) of User
// level, for an account with DNS control, and DNS administration (019) with the zone of one
// domain (020) at Admin level, for any finished domain whatever its owner's limits say.

var dnsAdministrationPage = Link{Name: "DNS administration", Path: "/admin/dns"}

var (
	// dnsRecordsPage lists every record of the zone, and adminZonePage is the same page under
	// DNS administration.
	dnsRecordsPage = rowsPage{
		name:        "DNS records",
		segment:     "dns",
		addSegment:  "add",
		description: "A name is either the part before the domain, such as ftp, or the full name ending with a period. Changing NS records can make the site stop working.",
		form:        zoneForm,
		table:       zoneTable,
		below:       pointersAnswerToo,
		add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
			typed := dns.TypedRecord{Name: form.Get(dns.FieldName), Type: form.Get(dns.FieldType), Value: form.Get(dns.FieldValue)}
			return "", site.dns.AddRecord(ctx, domain, typed, watcher)
		},
		remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
			return "", site.dns.DeleteRecords(ctx, domain, ticked, watcher)
		},
		whatAdds:       func(domain string, form url.Values) string { return "Add DNS record to " + domain },
		whatDeletes:    func(domain string) string { return "Delete DNS records of " + domain },
		noticeAdded:    noticeRecordAdded,
		noticeDeleted:  noticeRecordsDeleted,
		deleteIsDanger: true,
		deleteQuestion: ConfirmDialog{
			Title:   "Delete the ticked records?",
			Text:    "The name server stops answering with them.",
			Confirm: "Delete",
		},
		isOpenTo: hasDNSControl,
	}
	adminZonePage = underDNSAdministration(dnsRecordsPage)

	mxRecordsPage = rowsPage{
		name:        "MX records",
		segment:     "mx",
		addSegment:  "add",
		description: "Only needed when another server handles the mail. The name ends with a period.",
		form:        mxForm,
		table:       mxTable,
		add: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, form url.Values, watcher steps.Watcher) (notice string, err error) {
			return "", site.dns.AddMXRecord(ctx, domain, form.Get(dns.FieldMailServer), form.Get(dns.FieldPriority), watcher)
		},
		remove: func(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain, ticked []string, form url.Values, watcher steps.Watcher) (notice string, err error) {
			return "", site.dns.DeleteMXRecords(ctx, domain, ticked, watcher)
		},
		whatAdds:      func(domain string, form url.Values) string { return "Add MX record to " + domain },
		whatDeletes:   func(domain string) string { return "Delete MX records of " + domain },
		noticeAdded:   noticeMXRecordAdded,
		noticeDeleted: noticeMXRecordsDeleted,
		deleteQuestion: ConfirmDialog{
			Title:   "Delete the ticked MX records?",
			Text:    "Mail for the domain no longer goes to these servers.",
			Confirm: "Delete",
		},
		isOpenTo: hasDNSControl,
	}
)

// hasDNSControl says whether an account works on the zone of its domain at User level: its
// limits have DNS control, which an admin's always have, and the domain is finished.
func hasDNSControl(actor accounts.Account, domain sites.Domain) bool {
	return actor.Limits.DNSControl && !domain.NotFinished
}

// underDNSAdministration puts a zone page at Admin level under DNS administration, where an
// admin works on any finished domain whatever its owner's limits say.
func underDNSAdministration(page rowsPage) rowsPage {
	page.adminList = dnsAdministrationPage
	page.isOpenTo = nil
	return page
}

func zoneForm(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
	var types []Option
	for _, recordType := range dnsrules.Types {
		types = append(types, Option{Value: string(recordType), Label: string(recordType)})
	}
	return SiteRows{Add: Form{
		Submit: "Add",
		Fields: []Field{
			{Kind: Text, Name: dns.FieldName, Label: "Name", HidesLabel: true, Placeholder: "Name", Value: typed.Get(dns.FieldName), Required: true, Autocomplete: "off"},
			{Kind: Select, Name: dns.FieldType, Label: "Type", HidesLabel: true, Value: typed.Get(dns.FieldType), Options: types},
			{Kind: Text, Name: dns.FieldValue, Label: "Value", HidesLabel: true, Placeholder: "Value", Value: typed.Get(dns.FieldValue), Required: true, Autocomplete: "off", Wide: true},
		},
	}}
}

func zoneTable(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
	records, err := site.dns.Records(ctx, domain.Name)
	if err != nil {
		return Table{}, err
	}
	table := Table{Columns: []Column{{Title: "Name"}, {Title: "Type"}, {Title: "Value"}, {Title: "TTL"}}}
	for _, record := range records {
		name, value := dnsrules.ShownName(record.Name, domain.Name), dnsrules.ShownValue(record.Record)
		table.Rows = append(table.Rows, Row{Key: recordKey(record), Label: name + " " + string(record.Type) + " " + value, Cells: []Cell{
			{Text: name}, {Text: string(record.Type)}, {Text: value}, {Text: ttlText(record.Type)},
		}})
	}
	return table, nil
}

// recordKey is the name a delete request calls a record by: its number.
func recordKey(record dns.Record) string {
	return strconv.FormatInt(record.Number, 10)
}

// ttlText is the time to live of a record of the type in words: "1 hour" or "1 day".
func ttlText(recordType dnsrules.Type) string {
	const day = 24 * time.Hour
	ttl := time.Duration(dnsrules.TTL(recordType)) * time.Second
	if ttl%day == 0 {
		return counted(int(ttl/day), "day")
	}
	return counted(int(ttl/time.Hour), "hour")
}

// pointersAnswerToo is the sentence under the records of a domain with pointers, whose zones
// hold the same records.
func pointersAnswerToo(ctx context.Context, site *site, domain sites.Domain) (string, error) {
	pointers, err := site.sites.Pointers(ctx, domain.Name)
	if err != nil || len(pointers) == 0 {
		return "", err
	}
	names := make([]string, len(pointers))
	for position, pointer := range pointers {
		names[position] = pointer.Name
	}
	if len(names) == 1 {
		return "The pointer " + names[0] + " answers with the same records.", nil
	}
	last := len(names) - 1
	return "The pointers " + strings.Join(names[:last], ", ") + " and " + names[last] + " answer with the same records.", nil
}

// usualPriority is the priority the form of MX records starts with.
const usualPriority = "10"

func mxForm(actor accounts.Account, domain sites.Domain, typed url.Values) SiteRows {
	var priorities []Option
	for _, priority := range dns.MXPriorities() {
		priorities = append(priorities, Option{Value: priority, Label: priority})
	}
	priority := typed.Get(dns.FieldPriority)
	if typed == nil {
		priority = usualPriority
	}
	return SiteRows{Add: Form{
		Submit: "Add",
		Fields: []Field{
			{
				Kind: Text, Name: dns.FieldMailServer, Label: "Mail server", HidesLabel: true, Placeholder: "Mail server",
				Value: typed.Get(dns.FieldMailServer), Required: true, Autocomplete: "off",
			},
			{Kind: Select, Name: dns.FieldPriority, Label: "Priority", HidesLabel: true, Value: priority, Options: priorities},
		},
	}}
}

func mxTable(ctx context.Context, site *site, actor accounts.Account, domain sites.Domain) (Table, error) {
	records, err := site.dns.MXRecords(ctx, domain.Name)
	if err != nil {
		return Table{}, err
	}
	table := Table{Columns: []Column{{Title: "Mail server"}, {Title: "Priority"}}}
	for _, record := range records {
		table.Rows = append(table.Rows, Row{Key: recordKey(record), Label: dnsrules.ShownValue(record.Record), Cells: []Cell{
			{Text: dnsrules.ShownTarget(record.Value)}, {Text: strconv.Itoa(record.Priority)},
		}})
	}
	return table, nil
}

func (site *site) addDNSAdministrationRoutes(mux *http.ServeMux) {
	mux.Handle("GET "+dnsAdministrationPage.Path, site.at(accounts.LevelAdmin, site.showDNSAdministration))
	site.addRowsPageRoutes(mux, adminZonePage)
}

func dnsAdministrationList() list[dns.ZoneSummary] {
	return list[dns.ZoneSummary]{
		Path:        dnsAdministrationPage.Path,
		SearchLabel: "Find a domain",
		SearchIn:    func(zone dns.ZoneSummary) string { return zone.Domain },
		Columns: []listColumn[dns.ZoneSummary]{
			{Key: "domain", Title: "Domain", Cell: func(zone dns.ZoneSummary) Cell {
				return Cell{Text: zone.Domain, Path: adminZonePage.path(zone.Domain)}
			}},
			{Key: "owner", Title: "Owner", Cell: func(zone dns.ZoneSummary) Cell { return Cell{Text: zone.Owner} }},
			{
				Key: "records", Title: "Records",
				Cell:    func(zone dns.ZoneSummary) Cell { return Cell{Text: strconv.Itoa(zone.Records)} },
				Compare: func(a, b dns.ZoneSummary) int { return cmp.Compare(a.Records, b.Records) },
			},
			{Key: "name-servers", Title: "Name servers", Cell: func(zone dns.ZoneSummary) Cell {
				return Cell{Text: strings.Join(zone.NameServers, ", ")}
			}},
		},
	}
}

func (site *site) showDNSAdministration(w http.ResponseWriter, r *http.Request, actor accounts.Account) {
	zones, err := site.dns.Summaries(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	list := dnsAdministrationList()
	shown := list.show(list.query(r), zones)
	table := Table{Label: dnsAdministrationPage.Name, Columns: shown.Columns}
	for _, zone := range shown.Items {
		table.Rows = append(table.Rows, Row{Cells: list.cells(zone)})
	}
	showInFrame(w, r, http.StatusOK, actor, accounts.LevelAdmin, "plain-list", Page{
		Title:       dnsAdministrationPage.Name,
		Description: "Every domain this server answers for. Open one to change its A, AAAA, CNAME, MX, NS and TXT records.",
		Breadcrumb:  []Link{AdminLevel},
		Content:     PlainList{Toolbar: Toolbar{Search: shown.Search, Paging: shown.Paging}, Table: table},
	})
}

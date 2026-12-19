package dyndns

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// entries are the names kept up to date, each with an account and so a provider. An IPv6 address is the one
// of this container, or the prefix of the connection with the interface id of a device behind the router.
type entries struct {
	page
	State   string    `live:"state" url:"state"`
	Account string    `live:"account" url:"konto"`
	Editing string    `live:"editing,locked"` // "" = closed, "new" or the id of the entry
	Form    entryForm `live:"form"`

	failed   *modules.Failure
	items    []entry
	accounts accountList
	list     providers
	preview  *string // the address with the interface id, "" = there is none (yet)
}

type entryForm struct {
	Hostname string         `json:"hostname"` // without the ending of the provider
	Account  string         `json:"account_id"`
	Provider string         `json:"provider"`
	Version  string         `json:"ip_version"`
	Mode     string         `json:"ipv6_mode"`
	IID      string         `json:"ipv6_iid"`
	Options  map[string]any `json:"options"`
	Enabled  bool           `json:"enabled"`
}

func (f entryForm) ipv6() bool   { return f.Version != "ipv4" }
func (f entryForm) prefix() bool { return f.ipv6() && f.Mode == "prefix" }

type entry struct {
	ID        int64          `json:"id"`
	Hostname  string         `json:"hostname"`
	AccountID int64          `json:"account_id"`
	Provider  string         `json:"provider"`
	Version   string         `json:"ip_version"`
	Mode      string         `json:"ipv6_mode"`
	IID       string         `json:"ipv6_iid"`
	Options   map[string]any `json:"options"`
	Enabled   bool           `json:"enabled"`
	State     string         `json:"state"`
	Reason    string         `json:"block_reason"`
	Error     string         `json:"last_error"`
	Updated   int64          `json:"last_update_at"`
	Next      int64          `json:"next_attempt_at"`
	Target    struct {
		IPv4 string `json:"ipv4"`
		IPv6 string `json:"ipv6"`
	} `json:"target"`
}

func (e entry) targets() []string {
	return slices.DeleteFunc([]string{e.Target.IPv4, e.Target.IPv6}, func(v string) bool { return v == "" })
}

var (
	stateFilters = []ui.Option{{Label: "Alle"}, {Value: "ok", Label: "Aktuell"}, {Value: "pending", Label: "Ausstehend"}, {Value: "retrying", Label: "Neuer Versuch"},
		{Value: "blocked", Label: "Angehalten"}, {Value: "disabled", Label: "Ausgeschaltet"}}

	modes = []ui.Option{{Value: "host", Label: "Adresse dieses Containers (LXC)"}, {Value: "prefix", Label: "Präfix + Interface-ID (Gerät hinter dem Router)"}}
)

func offers(list []ui.Option, value string) bool {
	return slices.ContainsFunc(list, func(o ui.Option) bool { return o.Value == value })
}

func (p *entries) Mount(*live.Ctx) error {
	if !offers(stateFilters, p.State) {
		p.State = ""
	}
	return nil
}

func (p *entries) Render(c *live.Ctx) (templ.Component, error) {
	query := url.Values{}
	for key, v := range map[string]string{"state": p.State, "account_id": p.Account} {
		if v != "" {
			query.Set(key, v)
		}
	}
	var failed *modules.Failure
	p.failed = p.Load(c, "/api/entries", query, &p.items)
	if p.list, failed = p.providers(c); p.failed == nil {
		p.failed = failed
	}
	p.accounts = p.loadAccounts(c)

	if iid := strings.TrimSpace(p.Form.IID); p.Editing != "" && p.Form.prefix() && iid != "" {
		var found interfaces
		p.Load(c, "/api/interfaces", url.Values{"iid": {iid}}, &found) // half typed, the app refuses it
		p.preview = &found.Preview
	}
	return entriesView(p), nil
}

// ---- accounts and providers --------------------------------------------------------------------

type accountList []account

func (p *entries) loadAccounts(c *live.Ctx) accountList {
	var list accountList
	p.Load(c, "/api/accounts", nil, &list) // without them there is nothing to add
	return list
}

func (l accountList) of(id string) account {
	for _, a := range l {
		if strconv.FormatInt(a.ID, 10) == id {
			return a
		}
	}
	return account{}
}

// owner is the account of an entry, its provider when the account is gone.
func (p *entries) owner(e entry) string {
	if a := p.accounts.of(strconv.FormatInt(e.AccountID, 10)); a.ID != 0 {
		return a.Name
	}
	return p.list.name(e.Provider)
}

// full says that the provider allows no more entries with this account.
func (l providers) full(a account) bool {
	most := l.of(a.Provider).MaxEntries
	return most > 0 && a.Entries >= most
}

// taken is full for the form: the account of the entry being edited stays.
func (p *entries) taken(a account) bool {
	return p.list.full(a) && (p.Editing == "new" || strconv.FormatInt(a.ID, 10) != p.Form.Account)
}

// limit says how many entries an account of the provider may have.
func (k provider) limit() string {
	count := fmt.Sprintf("sind höchstens %d Einträge", k.MaxEntries)
	if k.MaxEntries == 1 {
		count = "ist nur ein Eintrag"
	}
	return "Mit einem " + k.Name + "-Konto " + count + " möglich. Bitte ein anderes Konto wählen oder ein eigenes anlegen."
}

// versions are the choices of addresses the provider has, never none.
func (k provider) versions() []ui.Option {
	var out []ui.Option
	for _, v := range versions {
		if slices.Contains(k.Versions, v.Value) {
			out = append(out, v)
		}
	}
	if out == nil {
		return versions[:1]
	}
	return out
}

// full name: "home" → "home.duckdns.org". A name that has the ending already stays.
func (k provider) hostname(name string) string {
	name, ending := strings.TrimRight(strings.ToLower(strings.TrimSpace(name)), "."), strings.ToLower(k.Ending)
	if name == "" || strings.HasSuffix(name, ending) {
		return name
	}
	return name + ending
}

// short is the part to type in front of the ending.
func (k provider) short(hostname string) string {
	return strings.TrimSuffix(hostname, strings.ToLower(k.Ending))
}

// ---- form --------------------------------------------------------------------------------------

func (p *entries) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	accounts, list := p.loadAccounts(c), providers(nil)
	list, _ = p.providers(c)
	p.Form, p.Editing = entryForm{Version: "ipv4", Mode: "host", Enabled: true}, "new"
	if len(accounts) == 0 {
		return nil
	}
	first := accounts[0]
	if i := slices.IndexFunc(accounts, func(a account) bool { return !list.full(a) }); i >= 0 {
		first = accounts[i]
	}
	k := list.of(first.Provider)
	p.Form.Account, p.Form.Provider, p.Form.Options, p.Form.Version = strconv.FormatInt(first.ID, 10), first.Provider, k.Entry.form(nil), k.versions()[0].Value
	return nil
}

func (p *entries) edit(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	id := args.Int(0)
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: fmt.Sprintf("/api/entries/%d", id)})
	if res == nil {
		return err
	}
	e := entry{Version: "ipv4", Enabled: true}
	if err := res.JSON(&e); err != nil {
		return err
	}
	list, _ := p.providers(c)
	k := list.of(e.Provider)
	p.Form = entryForm{Hostname: k.short(e.Hostname), Account: strconv.FormatInt(e.AccountID, 10), Provider: e.Provider, Version: e.Version,
		Mode: ui.When(e.Mode == "", "host", e.Mode), IID: e.IID, Options: k.Entry.form(e.Options), Enabled: e.Enabled}
	p.Editing = strconv.FormatInt(id, 10)
	return nil
}

// Updated follows another account: its provider may have other options, addresses and endings.
func (p *entries) Updated(c *live.Ctx, path string) error {
	if path != "form.account_id" {
		return nil
	}
	list, _ := p.providers(c)
	f := &p.Form
	before, now := list.of(f.Provider), p.loadAccounts(c).of(f.Account).Provider
	k := list.of(now)
	if now != f.Provider {
		f.Hostname, f.Provider, f.Options = k.short(before.hostname(f.Hostname)), now, k.Entry.form(f.Options)
	}
	if choices := k.versions(); !offers(choices, f.Version) {
		f.Version = choices[0].Value
	}
	return nil
}

func (p *entries) cancel(c *live.Ctx, _ live.Args) error {
	p.Editing = ""
	c.ClearErrors()
	return nil
}

func (p *entries) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	c.ClearErrors()
	list, _ := p.providers(c)
	k := list.of(p.Form.Provider)
	host := k.hostname(p.Form.Hostname)
	r := modules.Request{Method: http.MethodPost, Path: "/api/entries", Body: p.Form.body(k), Done: "Eintrag " + host + " angelegt. Er wird in Kürze aktualisiert."}
	if p.Editing != "new" {
		r.Method, r.Path, r.Done = http.MethodPut, modules.Path("/api/entries/%s", p.Editing), "Eintrag "+host+" gespeichert."
	}
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

// body is what the app gets: how to find the IPv6 address only with IPv6, the interface id only with the prefix.
func (f entryForm) body(k provider) map[string]any {
	account, _ := strconv.ParseInt(f.Account, 10, 64) // without one the app says that it is missing
	body := map[string]any{"hostname": k.hostname(f.Hostname), "account_id": account, "ip_version": f.Version, "options": k.Entry.body(f.Options), "enabled": f.Enabled}
	if f.ipv6() {
		body["ipv6_mode"] = f.Mode
	}
	if f.prefix() {
		body["ipv6_iid"] = strings.TrimSpace(f.IID)
	}
	return body
}

// ---- list: each action gets the id and the name of the entry -------------------------------------

func (p *entries) updateNow(c *live.Ctx, args live.Args) error {
	return p.ask(c, http.MethodPost, args, "/update", args.String(1)+" wird jetzt aktualisiert.")
}

func (p *entries) unblock(c *live.Ctx, args live.Args) error {
	return p.ask(c, http.MethodPost, args, "/reset", "Sperre von "+args.String(1)+" zurückgesetzt. Der Eintrag wird jetzt aktualisiert.")
}

func (p *entries) delete(c *live.Ctx, args live.Args) error {
	return p.ask(c, http.MethodDelete, args, "", "Eintrag "+args.String(1)+" gelöscht.")
}

func (p *entries) ask(c *live.Ctx, method string, args live.Args, what, done string) error {
	_, err := p.Send(c, modules.Request{Method: method, Path: fmt.Sprintf("/api/entries/%d%s", args.Int(0), what), Done: done})
	return err
}

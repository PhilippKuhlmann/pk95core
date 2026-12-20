package dnsserver

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/country"
	"pk95core/internal/figures"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// countries shows where the queries go, and below it the country filter: "block" stops the chosen
// countries, "allow" lets only them through. Older versions of PK95 DNS know no countries.
type countries struct {
	modules.Page
	Mode           string      `live:"mode"`
	Selected       []string    `live:"selected"`
	Loaded         bool        `live:"loaded,locked"` // the filter is being edited, so it is read once
	Hours          int64       `live:"hours" url:"hours" except:"24"`
	Search         string      `live:"q" url:"q" except:""`
	AddCode        string      `live:"addCode"` // a country without queries
	ShowFilter     bool        `live:"showFilter,locked"`
	OnlyBlocked    bool        `live:"onlyBlocked" url:"geblockt" except:"false"`
	ResolveBlocked *bool       `live:"resolveBlocked"` // nil: the app has no such setting
	Saved          savedFilter `live:"saved,locked"`

	failed      *modules.Failure
	unsupported bool
	geo         *geo
	list        countryList
	rows        []figures.CountryRow // all of them
	split       bool
}

type savedFilter struct {
	Mode      string   `json:"mode"`
	Countries []string `json:"countries"`
}

type countryList struct {
	Countries      []figures.DNSCountry `json:"countries"`
	Unknown        int64                `json:"unknown"`
	UnknownBlocked int64                `json:"unknown_blocked"`
}

// geo is the country filter of the app, with its database.
type geo struct {
	Mode           string   `json:"mode"`
	Countries      []string `json:"countries"`
	Available      *bool    `json:"available"` // false while the database still loads
	Attribution    *string  `json:"attribution"`
	Date           string   `json:"db_date"`
	ResolveBlocked *bool    `json:"resolve_blocked"`
}

const (
	geoOff   = "off"
	geoBlock = "block"
	geoAllow = "allow"
)

var geoModes = []ui.Option{{Value: geoOff, Label: "Aus"}, {Value: geoBlock, Label: "Ausgewählte Länder blockieren"}, {Value: geoAllow, Label: "Nur ausgewählte Länder erlauben"}}

func geoMode(mode string) string {
	if offers(geoModes, mode) {
		return mode
	}
	return geoOff
}

// clean puts the codes in capitals.
func (g *geo) clean() {
	g.Mode = geoMode(g.Mode)
	for i, code := range g.Countries {
		g.Countries[i] = strings.ToUpper(code)
	}
}

// readGeo reads the filter; unsupported is PK95 DNS before 1.2.0.
func readGeo(c *live.Ctx, p *modules.Page) (g *geo, failed *modules.Failure, unsupported bool) {
	var found geo
	if failed = p.Load(c, "/api/geo", nil, &found); failed != nil {
		if failed.Status == http.StatusNotFound {
			return nil, nil, true
		}
		return nil, failed, false
	}
	found.clean()
	return &found, nil, false
}

func lands(n int) string { return ui.When(n == 1, "1 Land", fmt.Sprint(n, " Länder")) }

// modeLine is the filter in words: "aus", "blockiert 3 Länder", "erlaubt nur 5 Länder".
func modeLine(mode string, n int) string {
	switch mode {
	case geoBlock:
		return "blockiert " + lands(n)
	case geoAllow:
		return "erlaubt nur " + lands(n)
	}
	return "aus"
}

// badge says what the filter does to a country, "" = nothing.
func (g *geo) badge(code string) string {
	if g == nil || g.Mode == geoOff {
		return ""
	}
	listed := slices.Contains(g.Countries, code)
	switch {
	case g.Mode == geoBlock && listed:
		return "blockiert"
	case g.Mode == geoAllow && !listed && code != "":
		return "nicht erlaubt"
	}
	return ""
}

func (g *geo) loading() bool { return g.Available != nil && !*g.Available }

// source names the database; its licence (CC BY 4.0) asks for that.
func (g *geo) source() string {
	text := "IP-Geolocation by DB-IP"
	if g.Attribution != nil {
		text = *g.Attribution
	}
	return strings.TrimSpace(strings.ReplaceAll(text, "(https://db-ip.com)", ""))
}

func (g *geo) date() string {
	at, err := time.Parse(time.DateOnly, g.Date[:min(10, len(g.Date))])
	if err != nil {
		return ""
	}
	return " · Stand " + at.Format("02.01.2006")
}

// ---- what the page shows -----------------------------------------------------------------------

func (p *countries) Render(c *live.Ctx) (templ.Component, error) {
	if p.geo, p.failed, p.unsupported = readGeo(c, &p.Page); p.geo == nil {
		return countriesView(p), nil
	}
	if !p.Loaded {
		p.take(p.geo)
		p.ShowFilter = p.Mode != geoOff
	}
	p.failed = p.Load(c, "/api/countries", url.Values{"hours": {strconv.FormatInt(p.Hours, 10)}}, &p.list)
	all := p.list.Countries
	for _, code := range p.Selected { // also a chosen one nobody asked for, so it can be taken out again
		if !slices.ContainsFunc(p.list.Countries, func(d figures.DNSCountry) bool { return strings.EqualFold(d.Code, code) }) {
			all = append(all, figures.DNSCountry{Code: code})
		}
	}
	found := figures.CountriesOf(all)
	p.rows, p.split = found.Rows, found.Split
	return countriesView(p), nil
}

func (p *countries) needle() string { return strings.TrimSpace(p.Search) }

// shown are the rows the search leaves.
func (p *countries) shown() []figures.CountryRow {
	needle := strings.ToLower(p.needle())
	return slices.DeleteFunc(slices.Clone(p.rows), func(r figures.CountryRow) bool {
		return !strings.Contains(strings.ToLower(r.Code+" "+country.Name(r.Code)), needle) || p.OnlyBlocked && r.Blocked == 0
	})
}

func (p *countries) most() int64 {
	if len(p.rows) == 0 {
		return 0
	}
	return p.rows[0].Total()
}

// filterColumn: only with the filter on, or with something it stopped.
func (p *countries) filterColumn() bool {
	return p.Mode != geoOff || slices.ContainsFunc(p.rows, func(r figures.CountryRow) bool { return r.ByFilter > 0 })
}

// cut says that a country with queries would be cut off, once only the chosen ones are let through.
func (p *countries) cut(r figures.CountryRow) bool {
	return p.Mode == geoAllow && r.Passed > 0 && !slices.Contains(p.Selected, r.Code)
}

func (p *countries) cutOff() int {
	n := 0
	for _, r := range p.shown() {
		if p.cut(r) {
			n++
		}
	}
	return n
}

// badge is what the filter would do as it is chosen now.
func (p *countries) badge(code string) string {
	return (&geo{Mode: p.Mode, Countries: p.Selected}).badge(code)
}

// others are the countries that are not in the table.
func (p *countries) others() []ui.Option {
	var out []ui.Option
	codes := slices.SortedFunc(maps.Keys(country.Names), func(a, b string) int { return cmp.Compare(country.Names[a], country.Names[b]) })
	for _, code := range codes {
		if !slices.ContainsFunc(p.rows, func(r figures.CountryRow) bool { return r.Code == code }) {
			out = append(out, ui.Option{Value: code, Label: country.Label(code)})
		}
	}
	return out
}

// ---- editing -----------------------------------------------------------------------------------

func (p *countries) Mount(*live.Ctx) error { p.Hours = period(p.Hours); return nil }

func (p *countries) Updated(c *live.Ctx, path string) error {
	switch path {
	case "hours":
		p.Hours = period(p.Hours)
	case "mode":
		p.Mode = geoMode(p.Mode)
	case "addCode":
		code := strings.ToUpper(strings.TrimSpace(p.AddCode))
		if _, known := country.Names[code]; known && !slices.Contains(p.Selected, code) {
			p.Selected = append(p.Selected, code)
		}
		p.AddCode = ""
	case "resolveBlocked":
		return p.resolve(c)
	}
	return nil
}

// resolve saves the switch at once, with the filter as it is stored: what is chosen but not saved stays.
func (p *countries) resolve(c *live.Ctx) error {
	if !p.Loaded || p.ResolveBlocked == nil {
		return nil
	}
	on := *p.ResolveBlocked
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/geo", Field: modules.Under(""),
		Body: map[string]any{"mode": p.Saved.Mode, "countries": append([]string{}, p.Saved.Countries...), "resolve_blocked": on},
		Done: ui.When(on, "PK95 DNS ermittelt jetzt die Länder geblockter Domains.", "Länder geblockter Domains werden nicht mehr ermittelt.")})
	if res == nil {
		before := !on
		p.ResolveBlocked = &before
		return err
	}
	var stored geo
	if err := res.JSON(&stored); err == nil && stored.ResolveBlocked != nil {
		p.ResolveBlocked = stored.ResolveBlocked
	}
	return nil
}

func (p *countries) toggleFilter(*live.Ctx, live.Args) error {
	p.ShowFilter = !p.ShowFilter
	return nil
}

func (p *countries) resetSearch(*live.Ctx, live.Args) error {
	p.Search, p.OnlyBlocked = "", false
	return nil
}

func (p *countries) take(g *geo) {
	p.Mode, p.Selected, p.ResolveBlocked = g.Mode, g.Countries, g.ResolveBlocked
	p.Saved = savedFilter{Mode: g.Mode, Countries: g.Countries}
	p.Loaded = true
}

func (p *countries) save(c *live.Ctx, _ live.Args) error {
	if !p.Loaded {
		return nil
	}
	c.ClearErrors()
	sent := []string{}
	for _, code := range p.Selected {
		sent = append(sent, strings.ToUpper(code))
	}
	slices.Sort(sent)
	sent = slices.Compact(sent)
	body := map[string]any{"mode": p.Mode, "countries": sent}
	if p.ResolveBlocked != nil {
		body["resolve_blocked"] = *p.ResolveBlocked
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodPut, Path: "/api/geo", Body: body, Field: func(field string) string {
		if n, ok := strings.CutPrefix(field, "countries."); ok {
			if i, err := strconv.Atoi(n); err == nil && i >= 0 && i < len(sent) {
				return "country." + sent[i] // the row of that country
			}
		}
		return field
	}})
	if res == nil {
		return err
	}
	var stored geo
	if err := res.JSON(&stored); err != nil {
		return err
	}
	stored.clean()
	p.take(&stored)
	c.Notice("success", "Länderfilter gespeichert: "+modeLine(p.Mode, len(p.Selected))+".")
	return nil
}

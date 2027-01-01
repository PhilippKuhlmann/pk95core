package webproxy

import (
	"maps"
	"slices"
	"testing"

	"pk95core/internal/automation"
)

func TestHostSearch(t *testing.T) {
	cloud := panelHost{Kind: "proxy", Domains: []string{"cloud.example.de", "nextcloud.example.de"}, Scheme: "https", Host: "10.0.0.9", Port: "443", Notes: "Dateiablage der Familie"}
	for query, want := range map[string]bool{
		"": true, "  ": true, "cloud.example": true, "NEXTCLOUD": true, "10.0.0.9:443": true, "https://10.0.0.9": true, "familie": true, "dateiablage": true, "next 443": true, "freunde": true,
		"alt.example": false, "10.0.0.5": false, "intern": false, "cloud 8080": false,
	} {
		if cloud.matches(query, "Freunde") != want {
			t.Errorf("Suche %q", query)
		}
	}
	if h := (panelHost{Domains: []string{"alt.example.de"}, RedirectURL: "https://neu.example.de"}); !h.matches("NEU.example.de", "") || h.matches("http://neu", "") {
		t.Error("das Ziel einer Weiterleitung")
	}
	if h := (panelHost{Title: "Unsere Dienste", Host: "10.0.0.9", Port: "0"}); !h.matches("dienste http://10.0.0.9", "") || h.matches(":0", "") {
		t.Error("Titel, oder ein Ziel ohne Port")
	}

	const mark = `<mark class="rounded-sm bg-yellow-line px-0.5 text-inherit">`
	for _, c := range [][3]string{
		{"nextCloud.example.de <x>", "cloud", "next" + mark + "Cloud</mark>.<wbr>example.<wbr>de &lt;x&gt;"},
		{"a.example.de", " ", "a.<wbr>example.<wbr>de"},
		{"<b>a.b", "a. <b>", mark + "&lt;b&gt;</mark>" + mark + "a.<wbr></mark>b"},
		{"a.example.de", "(", "a.<wbr>example.<wbr>de"},
		{"a.example.de", "\xff", "a.<wbr>example.<wbr>de"},
	} {
		if got := marked(c[0], c[1]); got != c[2] {
			t.Errorf("%q in %q: %s", c[1], c[0], got)
		}
	}
	for domain, want := range map[string]string{" app.example.de ": "https://app.example.de", "*.example.de": "", "": ""} {
		if got := siteURL(domain); got != want {
			t.Errorf("%q führt zu %q", domain, got)
		}
	}
	for want, domains := range map[string][]string{
		"https://app.example.de": {"app.example.de", "www.example.de"}, "https://lab.example.de": {"*.lab.example.de", "lab.example.de"}, "": {"*.lab.example.de"},
	} {
		if got := (&panelHost{Domains: domains}).site(); got != want {
			t.Errorf("%q öffnet %q", domains, got)
		}
	}
	if got := (&panelHost{}).site(); got != "" {
		t.Errorf("ohne Domain öffnet %q", got)
	}
}

func TestHostBody(t *testing.T) {
	f := newHost("")
	body := f.body()
	fields, wanted := slices.Sorted(maps.Keys(body)), slices.Sorted(slices.Values(automation.HostFields))
	if !slices.Equal(fields, wanted) {
		t.Errorf("gesendete Felder: %v", fields) // a missing one would be lost, the panel refuses one it does not know
	}
	if body["allow_http"] != false || body["upstream_port"] != int64(0) || body["redirect_code"] != int64(302) || body["kind"] != "proxy" {
		t.Errorf("neuer Host: %v", body)
	}
	f.TLS, f.Headers, f.Scheme, f.SkipVerify, f.Port, f.Access, f.Services = "1.1", "bunt", "ftp", true, "viel", "2", []string{"3", "x"}
	if body = f.body(); body["tls_min"] != "1.2" || body["security_headers"] != "basic" || body["scheme"] != "http" || body["skip_verify"] != false || body["upstream_port"] != int64(0) || body["access_list_id"] != int64(2) || len(body["status_hosts"].([]int64)) != 1 {
		t.Errorf("unbekannte Werte: %v", body)
	}
	for _, open := range []string{"redirect", "dead"} {
		if f.Kind = open; f.body()["access_list_id"] != int64(0) {
			t.Errorf("%s mit Zugriffsliste", open)
		}
	}

	h := panelHost{Kind: "proxy", Domains: []string{"a.example.de", "b.example.de"}, Host: "2001:db8::5", Port: "0", Code: "0", AllowHTTP: true, Services: []int64{4}}
	if f = h.form(); f.Domains != "a.example.de\nb.example.de" || f.Port != "" || f.Code != "302" || f.Scheme != "http" || f.TLS != "1.2" || f.Headers != "basic" || f.HTTPS || f.Access != "0" || !slices.Equal(f.Services, []string{"4"}) {
		t.Errorf("Formular: %+v", f)
	}
	if h.Scheme, h.Port = "https", "443"; h.target() != "https://[2001:db8::5]:443" {
		t.Errorf("Ziel: %s", h.target())
	}
}

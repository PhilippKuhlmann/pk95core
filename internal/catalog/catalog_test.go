package catalog

import (
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var options = Options{BindRoot: "/srv/pk95", HostAddress: "host.docker.internal"}

func one(t *testing.T, text string) (*App, error) {
	t.Helper()
	c, err := Load(fstest.MapFS{"tool.yaml": {Data: []byte(text)}}, options)
	if err != nil {
		return nil, err
	}
	return c.Get("tool")
}

func TestShippedCatalog(t *testing.T) {
	c, err := Load(os.DirFS("../../catalog"), options)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, a := range c.All() {
		ids = append(ids, a.ID)
	}
	slices.Sort(ids)
	if !slices.Equal(ids, []string{"ad", "dns", "dyndns", "file", "proxapps", "proxy", "time", "uptime"}) {
		t.Fatal(ids)
	}
	if u := c.Find("uptime"); u.Image != "ghcr.io/philippkuhlmann/pk95-uptime" || u.BaseURL() != "http://pk95-uptime:3001" {
		t.Fatalf("%+v", u)
	}
	if b := c.Find("proxy").Binds; !slices.Equal(b, []Bind{{"/srv/pk95/certs", "/var/lib/pk95proxy/acme-export", true}}) {
		t.Fatal(b)
	}
	if _, err := c.Get("nix"); err == nil || err.Error() != "App nix ist nicht im Katalog" {
		t.Fatal(err)
	}
}

func TestDefaultsAndNames(t *testing.T) {
	a, err := one(t, "id: tool\nname: Tool\nimage: example/tool\nport: 80\nenv: {DAYS: 30, ON: true}\n")
	if err != nil {
		t.Fatal(err)
	}
	if a.Tag != "latest" || a.Health != "/core/health" || a.HostNetwork || a.Module != "tool" || a.Icon != "box" || a.Protocol != 1 ||
		a.Container() != "pk95-tool" || a.Volume("data") != "pk95-tool-data" || a.ImageRef("1.2") != "example/tool:1.2" ||
		a.Env["DAYS"] != "30" || a.Env["ON"] != "true" {
		t.Fatalf("%+v", a)
	}
	a, err = one(t, "id: tool\nname: Tool\nimage: x/tool\nport: 8080\nnetwork_mode: host\nmodule: ~\n")
	if err != nil || a.BaseURL() != "http://host.docker.internal:8080" || a.Module != "" {
		t.Fatal(a, err)
	}
}

func TestInvalidEntries(t *testing.T) {
	const base = "id: tool\nname: Tool\nimage: x/tool\nport: 80\n"
	for text, message := range map[string]string{
		strings.Replace(base, "id: tool", "id: Tool!", 1):                "id fehlt",
		strings.Replace(base, "id: tool", "id: other", 1):                "Dateiname passt nicht",
		strings.Replace(base, "image: x/tool\n", "", 1):                  "image fehlt",
		strings.Replace(base, "port: 80", "port: 70000", 1):              "port",
		base + "network_mode: macvlan":                                   "network_mode",
		base + "env: {PK95_CORE_TOKEN: x}":                               "reserviert",
		base + "volumes: [{name: data, target: data}]":                   "volumes[0]",
		base + "ports: ['80']":                                           "ports-Eintrag",
		base + "sysctls: {kernel.shmmax: '1'}":                           "nur net.*",
		base + "network_mode: host\nsysctls: {net.ipv4.ip_forward: '1'}": "network_mode host",
		base + "binds: [{source: /etc, target: /x}]":                     "source muss unter /srv/pk95/ liegen",
		base + "binds: [{source: /srv/pk95, target: /x}]":                "source muss unter /srv/pk95/ liegen",
		base + "binds: [{source: /srv/pk95-andere/x, target: /x}]":       "source muss unter /srv/pk95/ liegen",
		base + "binds: [{source: /srv/pk95/../../etc, target: /x}]":      "ohne . und ..",
		base + "binds: [{source: /srv/pk95/x, target: x}]":               "binds[0] braucht",
		base + "privileged: true":                                        "privileged", // unknown keys are no silent typos
	} {
		if _, err := one(t, text); err == nil || !strings.Contains(err.Error(), message) {
			t.Errorf("%s\n→ %v statt %q", text, err, message)
		}
	}
}

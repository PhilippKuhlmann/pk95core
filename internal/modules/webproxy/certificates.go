package webproxy

import (
	"errors"
	"net/http"
	"regexp"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/catalog"
	"pk95core/internal/certsync"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/version"
)

// certificates are those of the hosts, those from Let's Encrypt for other applications and own ones.
type certificates struct {
	modules.Page
	Domain  string `live:"acmeDomain"`
	Note    string `live:"acmeNote"`
	NewKey  string `live:"newKey"` // public key for the SFTP user certsync, one line
	Name    string `live:"certName"`
	PEM     string `live:"certPem"`
	Uploads int    `live:"uploads,locked"` // a new number empties the field of the private key, which is no field here

	failed *modules.Failure
	hosts  []hostCert
	custom []ownCert
	acme   []acmeCert
	access access
	secure bool
}

type hostCert struct {
	Domain   string `json:"domain"`
	Kind     string `json:"kind"`
	Enabled  bool   `json:"enabled"`
	Status   string `json:"status"`
	Source   string `json:"source"`
	CertName string `json:"cert_name"`
	Issuer   string `json:"issuer"`
	Until    int64  `json:"not_after"` // seconds
}

// otherKinds are the hosts that lead to no service.
var otherKinds = map[string]string{"redirect": "Weiterleitung", "dead": "404-Host", "status": "Statusseite"}

func (c *hostCert) kind() string {
	if label := otherKinds[c.Kind]; label != "" {
		return label
	}
	return c.Kind
}

func (c *hostCert) source() string {
	switch c.Source {
	case "custom":
		return "Eigenes: " + c.CertName
	case "local":
		return "Lokale CA (nur intern gültig)"
	}
	return "Automatisch"
}

type ownCert struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Domains []string `json:"domains"`
	Issuer  string   `json:"issuer"`
	Trusted bool     `json:"trusted"`
	Until   int64    `json:"not_after"`
}

type acmeCert struct {
	ID      int64  `json:"id"`
	Domain  string `json:"domain"`
	Note    string `json:"note"`
	Created int64  `json:"created_at"` // milliseconds
	Path    string `json:"path"`       // folder in the container
	Status  *struct {
		Issuer string `json:"issuer"`
		Until  int64  `json:"not_after"`
	} `json:"status"` // nil = not issued yet
}

// access is how other machines fetch the files from the LXC.
type access struct {
	bind     *catalog.Bind // the folder on the LXC, nil = the catalog has none
	missing  bool          // the running container does not have it yet
	ip       string
	tooOld   bool // PK95 Proxy does not set the group of the files yet
	keys     []certsync.Key
	ignored  int
	ready    bool // certsync is set up on the LXC
	gid      int  // there
	expected int  // in Core's settings
	problem  string
}

// certsGroup is the version from which the files belong to the group of proxy_certs_gid.
const certsGroup = "1.7.0"

func (p *certificates) Render(c *live.Ctx) (templ.Component, error) {
	var d struct {
		Hosts  []hostCert `json:"hosts"`
		Custom []ownCert  `json:"custom"`
	}
	p.failed = p.Load(c, "/api/certificates", nil, &d)
	if p.hosts, p.custom = d.Hosts, d.Custom; p.failed != nil {
		p.hosts, p.custom = nil, nil
	}
	p.acme = nil
	if p.Load(c, "/api/acme-certs", nil, &p.acme) != nil {
		p.acme = nil
	}
	p.secure = p.Secure(c.Request)
	return certificatesView(p), p.look(c)
}

// look finds out how the files can be fetched.
func (p *certificates) look(c *live.Ctx) error {
	p.access = access{}
	a := &p.access
	if def := p.Apps.Catalog().Find(p.App); def != nil {
		for _, b := range def.Binds {
			if a.bind == nil && strings.HasSuffix(b.Target, "/acme-export") {
				a.bind = &b
			}
		}
	}
	if a.bind == nil {
		return nil
	}
	has, known := p.Apps.HasBind(c, p.App, *a.bind)
	a.missing = known && !has
	// only an address that is known: looking for it would start a container
	if err := p.Store.Setting(c, "automation_lan_ip", &a.ip); err != nil {
		return err
	}
	if a.ip = strings.TrimSpace(a.ip); a.ip == "" {
		a.ip = p.Automation.LastDetection().IP
	}
	if err := p.Store.Setting(c, "proxy_certs_gid", &a.expected); err != nil {
		return err
	}
	installed, err := p.Apps.App(c, p.App)
	if err != nil {
		return err
	}
	a.tooOld = version.Is(installed.Version) && version.Compare(version.Bare(installed.Version), certsGroup) < 0
	a.gid, _, a.ready, err = p.Certsync.Setup()
	if err == nil {
		a.keys, a.ignored, err = p.Certsync.Keys()
	}
	if err != nil {
		a.problem = err.Error()
	}
	return nil
}

// days are whole days until a moment in seconds, below zero once it has passed.
func (p *certificates) days(until int64) int {
	left := until - p.Now().Unix()
	if left < 0 {
		return int((left+1)/86400) - 1
	}
	return int(left / 86400)
}

// validity is red when expired and amber within the last days.
func (p *certificates) validity(until int64, warn int) (tone, text string) {
	switch days := p.days(until); {
	case days < 0:
		return "bad", date(until*1000) + " (abgelaufen)"
	case days <= warn:
		return "warn", date(until*1000) + " (" + plural(days, "Tag", "Tage") + ")"
	default:
		return "good", date(until*1000) + " (" + plural(days, "Tag", "Tage") + ")"
	}
}

// late says that a certificate should have been there by now.
func (p *certificates) late(c *acmeCert) bool { return p.Now().UnixMilli()-c.Created > 600_000 }

// folder is where the files of a certificate lie on the LXC, "" = only in the container.
func (a *access) folder(c *acmeCert) string {
	if a.bind == nil || a.missing {
		return ""
	}
	below, ok := strings.CutPrefix(c.Path, a.bind.Target+"/")
	if !ok {
		return ""
	}
	return a.bind.Source + "/" + below
}

// export is a certificate that can be fetched from the LXC.
type export struct{ domain, dir string }

func (p *certificates) exports() []export {
	var list []export
	for _, c := range p.acme {
		if c.Status == nil {
			continue
		}
		dir := p.access.folder(&c)
		if dir == "" && p.access.bind != nil {
			dir = p.access.bind.Source + "/" + c.Domain
		}
		list = append(list, export{c.Domain, dir})
	}
	return list
}

func (a *access) address() string {
	if a.ip == "" {
		return "<LAN-IP>"
	}
	return a.ip
}

// from is a file or folder as scp names it.
func (a *access) from(path string) string { return "certsync@" + a.address() + ":" + path }

func keyKind(k certsync.Key) string {
	switch k.Type {
	case "ssh-rsa":
		return "RSA"
	case "ssh-ed25519":
		return "Ed25519"
	}
	return "ECDSA"
}

func keyName(k certsync.Key, none string) string {
	if k.Comment == "" {
		return none
	}
	return k.Comment
}

// ---- Let's Encrypt for other applications ------------------------------------------------------

// onPage translates the names the app gives its fields.
func onPage(names map[string]string) func(string) string {
	return func(field string) string { return names[field] }
}

func (p *certificates) createAcme(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/acme-certs", Body: map[string]any{"domain": strings.TrimSpace(p.Domain), "note": p.Note},
		Field: onPage(map[string]string{"domain": "acmeDomain", "note": "acmeNote"})})
	if res == nil {
		return err
	}
	var d struct {
		Domain string `json:"domain"`
	}
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.Domain, p.Note = "", ""
	c.Notice("success", "Zertifikat für "+d.Domain+" wird geholt.")
	return nil
}

func (p *certificates) deleteAcme(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/acme-certs/%s", number(args.Int(0))), Done: "Gelöscht."})
	return err
}

var fileName = regexp.MustCompile(`filename="([^"]+)"`)

// download hands a file of the app to the browser, which never talks to the panel itself.
func (p *certificates) download(c *live.Ctx, args live.Args) error {
	file := args.String(1)
	if file != "fullchain.pem" && file != "privkey.pem" {
		return nil
	}
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: modules.Path("/api/acme-certs/%s/%s", number(args.Int(0)), file)})
	if res == nil {
		return err
	}
	if m := fileName.FindStringSubmatch(res.Header.Get("Content-Disposition")); m != nil {
		file = m[1]
	}
	c.Download(file, "application/x-pem-file", res.Body)
	return nil
}

// ---- own certificates --------------------------------------------------------------------------

// upload gets the private key as an argument: it must not travel in the state of the page.
func (p *certificates) upload(c *live.Ctx, args live.Args) error {
	c.ClearErrors()
	key, _ := modules.Typed(args, 0)["key"].(string)
	res, err := p.Send(c, modules.Request{Method: http.MethodPost, Path: "/api/certificates", Body: map[string]any{"name": p.Name, "certificate": p.PEM, "key": key},
		Field: onPage(map[string]string{"name": "certName", "certificate": "certPem", "key": "keyPem"})})
	if res == nil {
		return err
	}
	var d struct {
		Name string `json:"name"`
	}
	if err := res.JSON(&d); err != nil {
		return err
	}
	p.Name, p.PEM = "", ""
	p.Uploads++
	c.Notice("success", d.Name+" ist aktiv.")
	return nil
}

func (p *certificates) deleteCert(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/certificates/%s", number(args.Int(0))), Done: "Gelöscht."})
	return err
}

// ---- keys of certsync --------------------------------------------------------------------------

func (p *certificates) addKey(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	key, err := p.Certsync.Add(c, p.NewKey)
	var refused certsync.Refused
	switch {
	case errors.As(err, &refused):
		c.Errors.Add("newKey", refused.Error())
	case err != nil:
		c.Notice("error", err.Error())
	default:
		p.NewKey = ""
		c.Notice("success", "Schlüssel für certsync hinzugefügt ("+key.Fingerprint+").")
	}
	return nil
}

func (p *certificates) removeKey(c *live.Ctx, args live.Args) error {
	removed, err := p.Certsync.Remove(c, args.String(0))
	if err != nil {
		c.Notice("error", err.Error())
	} else if removed {
		c.Notice("success", "Schlüssel entfernt. Dieser Rechner kann die Zertifikate nicht mehr abholen.")
	}
	return nil
}

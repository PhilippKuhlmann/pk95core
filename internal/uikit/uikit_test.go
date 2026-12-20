package uikit

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const root = "../.."

func templates(t *testing.T) map[string]string {
	t.Helper()
	all, err := Templates()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for name, html := range all {
		out[name] = string(html)
	}
	if len(out) != 4 {
		t.Fatal("Vorlagen:", len(out))
	}
	return out
}

func matches(t *testing.T, what, text, pattern string) {
	t.Helper()
	if !regexp.MustCompile("(?s)" + pattern).MatchString(text) {
		t.Errorf("%s: %s fehlt", what, pattern)
	}
}

func TestCommittedTemplatesMatchTheComponents(t *testing.T) {
	for name, html := range templates(t) {
		if b, err := os.ReadFile(root + "/ui-kit/templates/" + name); err != nil || string(b) != html {
			t.Errorf("ui-kit/templates/%s ist veraltet (npm run ui-kit): %v", name, err)
		}
		if strings.Contains(html, "wire:") {
			t.Errorf("%s hat Angaben der Live-Seiten", name)
		}
		matches(t, name, html, `/ui/pk95\.css.*__APP_NAME__`)
	}
}

func TestTemplatesHaveTheMarkersOfTheApps(t *testing.T) {
	all := templates(t)
	login := all["login.html"]
	matches(t, "login", login, `<!-- PK95:DEMO .*?data-demo-login.*?pk95-demo-2026.*?<!-- /PK95:DEMO -->`)
	matches(t, "login", login, `<!-- PK95:ERROR .*?__ERROR__.*?<!-- /PK95:ERROR -->`)
	matches(t, "login", login, `name="csrf_token" value="__CSRF__".*autocomplete="username".*name="remember".*</form>.*data-passkey-login.*Mit Passkey anmelden`)
	matches(t, "login", login, `lg:grid-cols-\[26rem_1fr\].*src="/ui/plans/__APP_ID__\.svg".*src="/ui/plans/__APP_ID__-dark\.svg"`)
	for _, no := range []string{"webauthn", "netzplan-paket"} { // no passkey in the name field, and Core's own plan stays out
		if strings.Contains(login, no) {
			t.Errorf("login: %s", no)
		}
	}
	for _, name := range []string{"layout.html", "components.html", "account.html"} {
		for _, part := range []string{`<!-- PK95:HEAD `, `<!-- PK95:NAV .*?aria-current="page".*?<!-- /PK95:NAV -->`, `<!-- PK95:DEMO .*?data-demo-banner.*?<!-- /PK95:DEMO -->`,
			`<!-- PK95:CONTENT -->.*<!-- /PK95:CONTENT -->`, `href="/account"`, `action="/logout".*name="csrf_token"`, `__USER_INITIALS__`} {
			matches(t, name, all[name], part)
		}
	}
	matches(t, "account", all["account.html"], `x-data="pk95Passkeys".*Passkey hinzufügen`)
}

func TestIndentKeepsTheText(t *testing.T) {
	for in, want := range map[string]string{
		`<div><p>Ein <strong>Wort</strong>, mehr</p></div>`:                     "<div>\n    <p>\n        Ein\n        <strong>Wort</strong>, mehr\n    </p>\n</div>\n",
		`<div><span>a</span><span>b</span> <span>c</span></div>`:                "<div>\n    <span>a</span><span>b</span>\n    <span>c</span>\n</div>\n",
		`<div x-show="a > b" class="x"></div><!-- Rest --><ul><li>1</li></ul>`:  "<div x-show=\"a > b\" class=\"x\"></div>\n<!-- Rest -->\n<ul>\n    <li>1</li>\n</ul>\n",
		`<button><svg><path d="M1 1"></path></svg> Los</button>`:                "<button><svg><path d=\"M1 1\"></path></svg>\n    Los</button>\n",
		`<textarea rows="2"></textarea><table><tbody><tr></tr></tbody></table>`: "<textarea rows=\"2\"></textarea>\n<table>\n    <tbody>\n        <tr></tr>\n    </tbody>\n</table>\n",
	} {
		if got := string(indent(in)); got != want {
			t.Errorf("%s:\n%s", in, got)
		}
	}
}

func TestPlans(t *testing.T) {
	plans, err := Plans(root)
	if err != nil || len(plans) != 24 {
		t.Fatal(len(plans), err)
	}
	outside, address := regexp.MustCompile(`(href|src)=|@import|url\([^#]`), regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`)
	for _, app := range strings.Fields("ad dns dyndns file monitoring patch proxapps proxbackup proxy time uptime zentrale") {
		if bytes.Equal(plans[app+".svg"], plans[app+"-dark.svg"]) {
			t.Error(app, "hell und dunkel sind gleich")
		}
		for _, name := range []string{app + ".svg", app + "-dark.svg"} {
			svg := plans[name]
			if b, err := os.ReadFile(root + "/ui-kit/dist/plans/" + name); err != nil || !bytes.Equal(b, svg) {
				t.Errorf("%s ist veraltet (npm run ui-kit): %v", name, err)
			}
			for d := xml.NewDecoder(bytes.NewReader(svg)); ; {
				if _, err := d.Token(); errors.Is(err, io.EOF) {
					break
				} else if err != nil {
					t.Fatal(name, err)
				}
			}
			if !bytes.Contains(svg, []byte("prefers-reduced-motion")) || bytes.Contains(svg, []byte("PK95:STYLES")) || bytes.Contains(svg, []byte("<script")) || outside.Match(svg) {
				t.Error(name, "hat keine eigenen Stile oder lädt etwas nach")
			}
			for _, ip := range address.FindAllString(string(svg), -1) {
				if !strings.HasPrefix(ip, "192.0.2.") && !strings.HasPrefix(ip, "203.0.113.") {
					t.Error(name, "zeigt eine echte Adresse")
				}
			}
		}
	}
}

func TestWrite(t *testing.T) {
	out := t.TempDir()
	if err := os.MkdirAll(out+"/dist", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(out+"/dist/pk95.css", []byte("a{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 { // again changes nothing
		if err := Write(root, out); err != nil {
			t.Fatal(err)
		}
	}
	if css, _ := os.ReadFile(out + "/dist/pk95.css"); bytes.Count(css, []byte(fontMarker)) != 1 || !bytes.Contains(css, []byte("@font-face")) {
		t.Error("Schriften in pk95.css")
	}
	var icons map[string]string
	b, _ := os.ReadFile(out + "/dist/icons.json")
	if err := json.Unmarshal(b, &icons); err != nil || icons["cog"] == "" || icons["trash"] == "" {
		t.Error("Icons:", len(icons), err)
	}
	// what is committed is what the command writes (the styles and the script come from Vite)
	err := filepath.WalkDir(out, func(path string, d os.DirEntry, err error) error {
		rel, _ := filepath.Rel(out, path)
		if err != nil || d.IsDir() || rel == "dist/pk95.css" {
			return err
		}
		a, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if b, err := os.ReadFile(root + "/ui-kit/" + rel); err != nil || !bytes.Equal(a, b) {
			t.Errorf("ui-kit/%s ist veraltet (npm run ui-kit): %v", rel, err)
		}
		return nil
	})
	if err != nil {
		t.Error(err)
	}
}

func TestTheBuiltKitIsCommitted(t *testing.T) {
	for file, parts := range map[string][]string{"pk95.css": {fontMarker, ".bar-btn"}, "pk95.js": {"pk95PasskeyLogin", "pk95Passkeys", "/login/passkey/options", "/account/passkeys"}} {
		b, err := os.ReadFile(root + "/ui-kit/dist/" + file)
		if err != nil {
			t.Error(err)
		}
		for _, p := range parts {
			if !bytes.Contains(b, []byte(p)) {
				t.Errorf("%s: %s fehlt", file, p)
			}
		}
	}
}

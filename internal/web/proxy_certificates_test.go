package web

import (
	"encoding/base64"
	"encoding/binary"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pk95core/internal/certsync"
)

const exported = "/var/lib/pk95proxy/acme-export/"

// expires is a moment in days, in seconds as certificates have it.
func expires(days int) int64 { return noon.Unix() + int64(days)*86400 + 3600 }

func issued(id int, domain string) step {
	return step{"id": id, "domain": domain, "note": "", "created_at": noon.UnixMilli(), "path": exported + domain, "status": step{"issuer": "Let's Encrypt", "not_after": expires(80)}}
}

// certified is PK95 Proxy with certificates. more are further ones for other applications.
func certified(t *testing.T, more ...any) *proxyApp {
	w := proxyPages(t)
	mail := issued(7, "mail.example.de")
	mail["note"] = "Mailserver"
	w.answer("proxy", step{
		"/api/certificates": step{"hosts": list{step{"domain": "app.example.de", "kind": "proxy", "enabled": true, "status": "ok", "source": "auto", "issuer": "Let's Encrypt", "not_after": expires(5)}}, "custom": list{}},
		"/api/acme-certs":   append(list{mail}, more...),
		"/api/acme-certs/7/fullchain.pem": file{"-----BEGIN CERTIFICATE-----\n", http.Header{"Content-Type": {"application/x-pem-file"},
			"Content-Disposition": {`attachment; filename="mail.example.de.fullchain.pem"`}}},
		"/api/acme-certs/7/privkey.pem": file{"geheim", http.Header{}},
	})
	w.setting("automation_lan_ip", "192.0.2.50")
	return w
}

// bound lets the container of PK95 Proxy have the folder on the LXC or not.
func (w *proxyApp) bound(yes bool) {
	mounts := `{"Type":"volume","Source":"pk95-proxy-data","Target":"/var/lib/pk95proxy"}`
	if yes {
		mounts += `,{"Type":"bind","Source":"/srv/pk95/certs","Target":"/var/lib/pk95proxy/acme-export"}`
	}
	w.docker.containers = map[string]string{"pk95-proxy": `{"Id":"x","HostConfig":{"Mounts":[` + mounts + `]}}`}
}

func TestProxyCertificates(t *testing.T) {
	waiting, late := issued(8, "neu.example.de"), issued(9, "spaet.example.de")
	delete(waiting, "status")
	late["status"], late["created_at"] = nil, earlier(time.Hour)
	w := certified(t, waiting, late)
	host := func(domain, kind, source string, until int64) step {
		return step{"domain": domain, "kind": kind, "enabled": true, "status": "ok", "source": source, "cert_name": "Firma", "issuer": "CA", "not_after": until}
	}
	off, pending := host("aus.example.de", "proxy", "auto", 0), host("wartet.example.de", "proxy", "auto", 0)
	off["enabled"], pending["status"], pending["issuer"] = false, "pending", ""
	w.answer("proxy", step{"/api/certificates": step{"hosts": list{host("app.example.de", "proxy", "auto", expires(5)), host("alt.example.de", "redirect", "custom", expires(1)), host("intern.example.de", "dead", "local", noon.Unix()-1), off, pending},
		"custom": list{step{"id": "0f3a5c7e9b1d2f4a6c8e0b1d3f5a7c9e", "name": "Firma", "domains": list{"*.example.de", "example.de"}, "issuer": "Eigene CA", "trusted": false, "not_after": expires(29)}}},
		"DELETE /api/certificates/0f3a5c7e9b1d2f4a6c8e0b1d3f5a7c9e": step{"ok": true}, "DELETE /api/acme-certs/7": step{"ok": true}})
	p := w.page("proxy", "certificates")
	p.shows("Zertifikate deiner Hosts", "app.example.de", "Automatisch", "13.11.2026 (5 Tage)", "alt.example.de", "Weiterleitung", "Eigenes: Firma", "09.11.2026 (1 Tag)", "intern.example.de", "404-Host", "Lokale CA (nur intern gültig)", "08.11.2026 (abgelaufen)",
		"aus.example.de", "Host deaktiviert", "wartet.example.de", "Wird noch geholt",
		"Let's Encrypt für andere Anwendungen", "mail.example.de", "Mailserver", "27.01.2027 (80 Tage)", "neu.example.de", "Wird geholt …", "spaet.example.de", "Noch nicht ausgestellt: DNS und Port 80 prüfen",
		"Eigene Zertifikate", "Firma", "*.example.de, example.de", "Eigene CA", "nicht öffentlich vertraut", "07.12.2026 (29 Tage)")
	p.has("wire:poll.30s", "$wire.deleteAcme(7)", `$wire.deleteCert("0f3a5c7e9b1d2f4a6c8e0b1d3f5a7c9e")`, "Der Name steht danach dauerhaft in den öffentlichen Zertifikatslogs")

	p.call("deleteCert", "0f3a5c7e9b1d2f4a6c8e0b1d3f5a7c9e").notice("success", "Gelöscht.")
	p.call("deleteAcme", 7).notice("success", "Gelöscht.")
	if c := w.asked("proxy"); !slices.Contains(c, "/api/certificates/0f3a5c7e9b1d2f4a6c8e0b1d3f5a7c9e") || !slices.Contains(c, "/api/acme-certs/7") {
		t.Errorf("gefragt: %v", c)
	}

	w.answer("proxy", step{"POST /api/acme-certs": refusal{400, step{"error": "Keine gültige Domain", "fields": step{"domain": "Keine gültige Domain"}}}})
	p.send(step{"acmeDomain": " web.example.de ", "acmeNote": "Web"}, call("createAcme")).refuses("acmeDomain")
	p.want("acmeNote", "Web")
	w.answer("proxy", step{"POST /api/acme-certs": func(body map[string]any) any { return refusal{201, body} }})
	p.call("createAcme").notice("success", "Zertifikat für web.example.de wird geholt.")
	same(t, w.apps.last("proxy POST /api/acme-certs"), step{"domain": "web.example.de", "note": "Web"})
	p.want("acmeDomain", "")
	p.refuses()

	w.answer("proxy", step{"/api/certificates": 500, "/api/acme-certs": 500})
	p.call("$refresh").shows("PK95 Proxy antwortet nicht", "Es gibt noch keine Hosts.")
}

func TestProxyCertificateDownload(t *testing.T) {
	w := certified(t)
	p := w.page("proxy", "certificates")
	download := func() step {
		d, _ := p.effects["download"].(step)
		return d
	}
	p.call("download", 7, "fullchain.pem")
	same(t, download(), step{"name": "mail.example.de.fullchain.pem", "contentType": "application/x-pem-file", "content": base64.StdEncoding.EncodeToString([]byte("-----BEGIN CERTIFICATE-----\n"))})
	p.call("download", 7, "privkey.pem")
	if d := download(); d["name"] != "privkey.pem" || d["content"] != base64.StdEncoding.EncodeToString([]byte("geheim")) {
		t.Errorf("Schlüssel: %v", d)
	}
	if strings.Contains(p.html+p.snapshot, "geheim") {
		t.Error("der Schlüssel steht in der Seite")
	}
	w.asked("proxy")
	for _, name := range []string{"../../etc/passwd", "", "FULLCHAIN.PEM"} {
		p.call("download", 7, name)
		if download() != nil {
			t.Errorf("%q kam an", name)
		}
	}
	if slices.ContainsFunc(w.asked("proxy"), func(s string) bool { return strings.HasPrefix(s, "/api/acme-certs/") }) {
		t.Error("nach einer fremden Datei gefragt")
	}
	p.call("download", 9, "privkey.pem").notice("error", "")

	// over plain HTTP the question says so
	const warning = "PK95 Core läuft über HTTP: Der Schlüssel geht unverschlüsselt durch dein Netz."
	p.has(warning)
	w.server.cfg.SecureCookies = true
	p.call("$refresh").lacks(warning)
}

// The private key of an own certificate is an argument: it never becomes part of the page.
func TestProxyCertificateUpload(t *testing.T) {
	w := certified(t)
	p := w.page("proxy", "certificates")
	p.has(`wire:submit="upload(secrets())"`, `data-secret="key"`, `$refs.key.value = text`, `wire:key="key-pem-0"`)
	p.lacks("keyPem'", `wire:model="keyPem"`)
	const secret = "-----BEGIN TEST-----streng-geheim"
	w.answer("proxy", step{"POST /api/certificates": refusal{400, step{"error": "Passt nicht zum Zertifikat", "fields": step{"key": "Passt nicht zum Zertifikat"}}}})
	p.send(step{"certName": "Firma", "certPem": "PEM"}, call("upload", step{"key": secret})).refuses("keyPem")
	p.has(`wire:key="key-pem-0"`) // what was typed stays
	seen := p.html + p.snapshot
	w.answer("proxy", step{"POST /api/certificates": func(body map[string]any) any { return refusal{201, step{"name": body["name"]}} }})
	p.call("upload", step{"key": secret}).notice("success", "Firma ist aktiv.")
	same(t, w.apps.last("proxy POST /api/certificates"), step{"name": "Firma", "certificate": "PEM", "key": secret})
	p.want("certPem", "")
	p.has(`wire:key="key-pem-1"`)
	if strings.Contains(seen+p.html+p.snapshot, "streng-geheim") {
		t.Error("der Schlüssel steht in der Seite")
	}
	p.call("upload") // without a key the app says what is missing
	if w.apps.last("proxy POST /api/certificates")["key"] != "" {
		t.Error("ohne Schlüssel")
	}
}

func TestProxyCertificatesFromTheLXC(t *testing.T) {
	w := certified(t)
	w.bound(true)
	p := w.page("proxy", "certificates")
	const from = "certsync@192.0.2.50:/srv/pk95/certs/mail.example.de/"
	// the path on the LXC instead of the one in the container
	p.has("data-host-path", "/srv/pk95/certs/mail.example.de/fullchain.pem", "/srv/pk95/certs/mail.example.de/privkey.pem", ">scp "+from+"fullchain.pem ./<", ">scp "+from+"privkey.pem ./<",
		"15 4 * * * scp -q "+from+"fullchain.pem "+from+"privkey.pem /etc/ssl/mail.example.de/", "der Benutzer certsync eingerichtet sein", "data-scp", `data-scp-pick`)
	p.lacks(exported+"mail.example.de", "data-bind-missing", "data-group-too-old", "data-scp-domain", "data-scp-all", "LAN-IP")

	// a container from before the folder has to be created again
	w.bound(false)
	p.call("$refresh").has("data-bind-missing", "Erstelle PK95 Proxy einmal neu", `href="/apps/proxy"`, exported+"mail.example.de/fullchain.pem")
	p.lacks("data-scp", "data-host-path")

	// without an answer of Docker, without an address and with an older app
	w.docker.down = true
	w.setting("automation_lan_ip", "")
	w.exec(`UPDATE installed_apps SET version = '1.6.9' WHERE app_id = 'proxy'`)
	p.call("$refresh").has("scp certsync@<LAN-IP>:/srv/pk95/certs/mail.example.de/fullchain.pem ./", "Statt <LAN-IP> die Adresse des LXC einsetzen.", "data-group-too-old", "ab PK95 Proxy 1.7.0")
	p.lacks("data-bind-missing")
	if len(w.docker.helpers) > 0 {
		t.Error("die Seite hat nach der Adresse gesucht")
	}
}

func TestProxyCertificatesOfSeveralDomains(t *testing.T) {
	pending := issued(9, "wartet.example.de")
	pending["status"] = nil
	w := certified(t, issued(8, "test1.example.de"), pending)
	w.bound(true)
	p := w.page("proxy", "certificates")
	p.has("data-scp-domain", `x-model="domain"`, `"value":"test1.example.de"`, `domain: "mail.example.de"`, `"test1.example.de":"/srv/pk95/certs/test1.example.de"`, `x-text="'scp ' + src('fullchain.pem') + ' ./'"`,
		"Alle 2 Domains auf einmal", "15 4 * * * scp -rq certsync@192.0.2.50:/srv/pk95/certs/mail.example.de certsync@192.0.2.50:/srv/pk95/certs/test1.example.de /etc/ssl/", "scp ab OpenSSH 9",
		`$dispatch('certsync-pick', "test1.example.de")`, "x-on:certsync-pick.window=")
	p.times(2, "data-scp-pick")
	p.lacks(`"wartet.example.de":`)
}

// ---- keys of certsync --------------------------------------------------------------------------

// sshKey is a public key of the right shape.
func sshKey(kind string, size int, comment string) string {
	part := func(v string) string { return string(binary.BigEndian.AppendUint32(nil, uint32(len(v)))) + v }
	blob := part(kind)
	switch kind {
	case "ssh-ed25519":
		blob += part(strings.Repeat("k", size/8))
	case "ssh-rsa":
		blob += part("\x01\x00\x01") + part("\x00\xC1"+strings.Repeat("r", size/8-1))
	default:
		blob += part(strings.TrimPrefix(kind, "ecdsa-sha2-")) + part("\x04"+strings.Repeat("p", size/4))
	}
	return strings.TrimSpace(kind + " " + base64.StdEncoding.EncodeToString([]byte(blob)) + " " + comment)
}

// certsyncFiles are what install/certsync.sh leaves on the LXC; gid 0 = it never ran.
func (w *proxyApp) certsyncFiles(gid int, keys ...string) string {
	w.t.Helper()
	dir := filepath.Join(w.server.cfg.DataDir, "ssh")
	err := os.MkdirAll(filepath.Join(dir, "authorized_keys"), 0o755)
	if err == nil && gid > 0 {
		err = os.WriteFile(filepath.Join(dir, "certsync.env"), []byte("CERTS_GID="+strconv.Itoa(gid)+"\nCERTSYNC_UID=2001\n"), 0o644)
	}
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, "authorized_keys", "certsync"), []byte(strings.Join(keys, "\n")+"\n"), 0o644)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return filepath.Join(dir, "authorized_keys")
}

func parsed(t *testing.T, line string) certsync.Key {
	t.Helper()
	k, err := certsync.Parse(line)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestProxyCertsyncAccess(t *testing.T) {
	w := certified(t)
	p := w.page("proxy", "certificates")
	p.shows("Zugang für certsync (SSH-Schlüssel)", "certsync ist auf dem LXC noch nicht eingerichtet", "install/certsync.sh", "Noch kein Schlüssel eingetragen.")
	p.has("data-certsync-missing")

	mac := sshKey("ssh-rsa", 4096, "mac@buero")
	w.certsyncFiles(2001, mac, `command="/bin/sh" `+sshKey("ssh-ed25519", 256, ""), sshKey("ssh-ed25519", 256, ""))
	p.call("$refresh").shows("mac@buero", "RSA 4096 Bit", parsed(t, mac).Fingerprint, "Ohne Kommentar", "Ed25519 256 Bit", "Eine Zeile der Schlüsseldatei entspricht nicht diesen Regeln und fällt beim nächsten Ändern weg.")
	p.has("mac@buero kann die Zertifikate danach nicht mehr abholen.", `$wire.removeKey("`+parsed(t, mac).Fingerprint+`")`)
	p.lacks("data-certsync-missing", "data-gid-mismatch")

	w.certsyncFiles(3000, "x", "y")
	p.call("$refresh").shows("Die Gruppe pk95-certs hat auf dem LXC die gid 3000, in Core ist 2001 eingestellt. Stelle unter Einstellungen 3000 ein", "2 Zeilen der Schlüsseldatei entsprechen nicht diesen Regeln und fallen beim nächsten Ändern weg.")
	p.has("data-gid-mismatch")
}

func TestProxyCertsyncKeys(t *testing.T) {
	w := certified(t)
	old, fresh := sshKey("ssh-ed25519", 256, "alt"), sshKey("ecdsa-sha2-nistp256", 256, "nas")
	folder := w.certsyncFiles(2001, old)
	p := w.page("proxy", "certificates")
	for _, line := range []string{`from="10.0.0.1" ` + fresh, sshKey("ssh-rsa", 2048, ""), old, ""} {
		p.set("newKey", line).call("addKey").refuses("newKey")
	}
	if len(w.docker.helpers) > 0 {
		t.Fatal("für einen abgelehnten Schlüssel geschrieben")
	}

	const rename = " > /keys/.certsync.new && chmod 0644 /keys/.certsync.new && mv -f /keys/.certsync.new /keys/certsync"
	p.set("newKey", fresh).call("addKey").notice("success", "Schlüssel für certsync hinzugefügt ("+parsed(t, fresh).Fingerprint+").")
	p.want("newKey", "")
	p.refuses()
	run := w.docker.helpers[0]
	same(t, run.HostConfig.Mounts, []step{{"Type": "bind", "Source": folder, "Target": "/keys", "BindOptions": step{"CreateMountpoint": true}}})
	if want := `umask 022 && printf '%s\n' '` + old + `' '` + fresh + `'` + rename; run.Cmd[2] != want {
		t.Errorf("geschrieben: %s", run.Cmd[2])
	}

	p.call("removeKey", "SHA256:fremd")
	if len(w.docker.helpers) != 1 {
		t.Error("für einen unbekannten Schlüssel geschrieben")
	}
	p.call("removeKey", parsed(t, old).Fingerprint).notice("success", "Schlüssel entfernt. Dieser Rechner kann die Zertifikate nicht mehr abholen.")
	if got := w.docker.helpers[1].Cmd[2]; got != "umask 022 && true"+rename {
		t.Errorf("geschrieben: %s", got)
	}

	// the helper fails: a message, the key stays in the field
	w.docker.exit, w.docker.log = 1, "Read-only file system"
	p.set("newKey", fresh).call("addKey").notice("error", "Die Schlüsseldatei ließ sich nicht schreiben: Read-only file system")
	p.want("newKey", fresh)
	p.refuses()
	p.call("removeKey", parsed(t, old).Fingerprint).notice("error", "Die Schlüsseldatei ließ sich nicht schreiben: Read-only file system")

	// a file that cannot be read is said, and nothing is written over it
	if err := os.Remove(filepath.Join(folder, "certsync")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(folder, "certsync"), 0o755); err != nil {
		t.Fatal(err)
	}
	p.call("$refresh").shows("Core kann die Dateien von certsync nicht lesen")
	p.hides("Noch kein Schlüssel eingetragen.")
	n := len(w.docker.helpers)
	p.call("addKey").notice("error", "")
	if len(w.docker.helpers) != n {
		t.Error("über eine unlesbare Datei geschrieben")
	}
}

package certsync

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pk95core/internal/docker"
)

func str(v string) string { return string(binary.BigEndian.AppendUint32(nil, uint32(len(v)))) + v }

func random(n int) string {
	raw := make([]byte, n)
	rand.Read(raw)
	return string(raw)
}

// key returns a line with random key material of the right shape.
func key(kind string, rsaBits int, comment string) string {
	blob := str(kind)
	switch kind {
	case "ssh-ed25519":
		blob += str(random(32))
	case "ssh-rsa":
		blob += str("\x01\x00\x01") + str("\x00\xC1"+random(rsaBits/8-1))
	default:
		blob += str(strings.TrimPrefix(kind, "ecdsa-sha2-")) + str("\x04"+random(64))
	}
	return strings.TrimSpace(kind + " " + base64.StdEncoding.EncodeToString([]byte(blob)) + " " + comment)
}

func TestAcceptedKeys(t *testing.T) {
	for kind, bits := range map[string]int{"ssh-ed25519": 256, "ecdsa-sha2-nistp384": 384, "ssh-rsa": 3072} {
		line := key(kind, 3072, "mac@buero")
		k, err := Parse("  " + strings.Replace(line, " ", "  ", 1) + "  ")
		if err != nil || k.Type != kind || k.Bits != bits || k.Comment != "mac@buero" || k.Line != line {
			t.Errorf("%s: %+v %v", kind, k, err)
		}
		blob, _ := base64.StdEncoding.DecodeString(strings.Fields(line)[1])
		sum := sha256.Sum256(blob)
		if k.Fingerprint != "SHA256:"+strings.TrimRight(base64.StdEncoding.EncodeToString(sum[:]), "=") {
			t.Errorf("Fingerabdruck %s", k.Fingerprint)
		}
	}
}

func TestRefusedKeys(t *testing.T) {
	b64 := func(v string) string { return base64.StdEncoding.EncodeToString([]byte(v)) }
	good := key("ssh-ed25519", 0, "")
	for line, reason := range map[string]string{
		"":                               "genau einen",
		good + "\n" + good:               "genau einen",
		key("ssh-rsa", 2048, ""):         "mindestens 3072 Bit, dieser hat 2048",
		"ssh-dss " + b64(str("ssh-dss")): "Erlaubt sind ssh-ed25519, ecdsa-sha2-* und ssh-rsa ab 3072 Bit.",
		"ssh-ed25519 kein-base64!":       "kein Base64",
		"ssh-ed25519":                    "kein Base64",
		`command="/bin/sh" ` + good:      "Optionen wie command= oder from= sind nicht erlaubt",
		`from="10.0.0.1",no-pty ` + good: "Optionen",
		"restrict,pty " + good:           "Optionen",
		"ssh-ed25519 " + b64(str("ssh-ed25519")+"\x00\x00\x00\x20kurz"):                      "gekürzt",
		"ssh-ed25519 " + b64(str("ssh-ed25519")+str(random(32))+"x"):                         "Daten am Ende",
		"ssh-ed25519 " + strings.Fields(key("ssh-rsa", 4096, ""))[1]:                         "passt nicht zu seinem Typ",
		"ecdsa-sha2-nistp256 " + b64(str("ecdsa-sha2-nistp256")+str("nistp384")+str("\x04")): "Kurve",
	} {
		if _, err := Parse(line); err == nil || !strings.Contains(err.Error(), reason) {
			t.Errorf("%.40q: %v statt %q", line, err, reason)
		}
	}
}

func TestTheCommentIsCleaned(t *testing.T) {
	k, err := Parse(key("ssh-ed25519", 0, "Büro\tMac "+strings.Repeat("x", 200)))
	if err != nil || len(k.Comment) != 100 || !strings.HasPrefix(k.Comment, "BroMac xxx") {
		t.Errorf("%q %v", k.Comment, err)
	}
}

// engine runs the helper container: it keeps its script.
type engine struct {
	script string
	source string
	exit   int
}

func (e *engine) RoundTrip(r *http.Request) (*http.Response, error) {
	var out any = map[string]any{"Id": "x", "StatusCode": e.exit}
	if strings.HasSuffix(r.URL.Path, "/containers/create") {
		var body struct {
			Cmd        []string
			HostConfig struct{ Mounts []struct{ Source string } }
		}
		json.NewDecoder(r.Body).Decode(&body)
		e.script, e.source = body.Cmd[2], body.HostConfig.Mounts[0].Source
	}
	raw, _ := json.Marshal(out)
	if strings.HasSuffix(r.URL.Path, "/logs") {
		raw = append(binary.BigEndian.AppendUint32([]byte{2, 0, 0, 0}, 9), "disk full"...)
	}
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(raw))}, nil
}

func TestTheFile(t *testing.T) {
	dir, e := t.TempDir(), &engine{}
	s := New(dir, docker.New("/var/run/docker.sock", "v1.44", time.Minute, e), "alpine:3.21")
	if _, _, done, err := s.Setup(); done || err != nil {
		t.Error("ohne Dateien eingerichtet", err)
	}
	if keys, ignored, err := s.Keys(); len(keys) != 0 || ignored != 0 || err != nil {
		t.Error(keys, ignored, err)
	}

	folder := filepath.Join(dir, "ssh", "authorized_keys")
	os.MkdirAll(folder, 0o755)
	os.WriteFile(filepath.Join(dir, "ssh", "certsync.env"), []byte("CERTS_GID=2001\nCERTSYNC_UID=2002\n"), 0o644)
	old := key("ssh-ed25519", 0, "alt")
	os.WriteFile(filepath.Join(folder, "certsync"), []byte("# Kommentar\n"+old+"\n"+old+"\n"+`command="x" `+old+"\n"), 0o644)
	gid, uid, done, err := s.Setup()
	if gid != 2001 || uid != 2002 || !done || err != nil {
		t.Error(gid, uid, done, err)
	}
	keys, ignored, err := s.Keys()
	if len(keys) != 1 || ignored != 1 || err != nil {
		t.Fatal(keys, ignored, err)
	}

	fresh := key("ssh-ed25519", 0, "Philipp's Mac")
	if _, err := s.Add(t.Context(), fresh); err != nil {
		t.Fatal(err)
	}
	want := `umask 022 && printf '%s\n' '` + old + `' '` + strings.Replace(fresh, "'", `'\''`, 1) +
		`' > /keys/.certsync.new && chmod 0644 /keys/.certsync.new && mv -f /keys/.certsync.new /keys/certsync`
	if e.script != want || e.source != folder {
		t.Errorf("%s in %s", e.script, e.source)
	}
	if _, err := s.Add(t.Context(), old); err == nil || err.Error() != "Dieser Schlüssel ist schon eingetragen." {
		t.Error(err)
	}
	if found, err := s.Remove(t.Context(), "SHA256:fremd"); found || err != nil {
		t.Error(found, err)
	}
	if found, err := s.Remove(t.Context(), keys[0].Fingerprint); !found || err != nil || !strings.HasPrefix(e.script, "umask 022 && true >") {
		t.Error(found, err, e.script)
	}
	e.exit = 1
	if _, err := s.Add(t.Context(), fresh); err == nil || err.Error() != "Die Schlüsseldatei ließ sich nicht schreiben: disk full" {
		t.Error(err)
	}
}

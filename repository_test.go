package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"testing"
)

// The repository is public: no value of the real installation may end up in it (addresses, domain, realm, host
// names). Sample data and docs use example values (192.168.x, 192.0.2.x, 198.51.100.x, 203.0.113.x, example.com).
//
// The known addresses stand here only as a hash of their first two octets ("a.b"). Locally the file
// tests/live-patterns.txt, which is never checked in, adds plain patterns, one per line. A finding names file and
// line only: the log of a public repository is public too.
var livePrefixes = map[string]bool{"d18db89633de9e2e23fe81e7f394959c8da7f6c8ea86d68733462eab6f78146e": true}

var dotted = regexp.MustCompile(`(?:^|[^\d.])(\d{1,3}\.\d{1,3})\.\d{1,3}`)

func liveValue(line string, prefixes map[string]bool, patterns []string) bool {
	lower := strings.ToLower(line)
	for _, p := range patterns {
		if strings.Contains(lower, p) {
			return true
		}
	}
	for _, m := range dotted.FindAllStringSubmatch(line, -1) {
		if sum := sha256.Sum256([]byte(m[1])); prefixes[hex.EncodeToString(sum[:])] {
			return true
		}
	}
	return false
}

func TestNoLiveValuesInTheRepository(t *testing.T) {
	list, err := exec.Command("git", "ls-files", "-z").Output()
	if err != nil {
		t.Skip("kein git:", err)
	}
	var patterns []string
	local, _ := os.ReadFile("tests/live-patterns.txt")
	for _, line := range strings.Split(strings.ToLower(string(local)), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			patterns = append(patterns, line)
		}
	}
	files := 0
	for _, file := range strings.Split(strings.TrimRight(string(list), "\x00"), "\x00") {
		text, err := os.ReadFile(file)
		if err != nil || bytes.IndexByte(text[:min(len(text), 8000)], 0) >= 0 {
			continue // deleted, or not a text
		}
		files++
		lines := bufio.NewScanner(bytes.NewReader(text))
		lines.Buffer(nil, 10<<20)
		for n := 1; lines.Scan(); n++ {
			if liveValue(lines.Text(), livePrefixes, patterns) {
				t.Errorf("Live-Wert in %s:%d (Wert absichtlich nicht ausgegeben)", file, n)
			}
		}
		if err := lines.Err(); err != nil {
			t.Error(file, err)
		}
	}
	if files < 100 {
		t.Errorf("nur %d Dateien geprüft", files)
	}
}

func TestLiveValueIsFound(t *testing.T) {
	sum := sha256.Sum256([]byte("172.31"))
	prefixes := map[string]bool{hex.EncodeToString(sum[:]): true}
	for line, want := range map[string]bool{"pool: 172.31.250.89": true, "172.31.20.0/24": true, "version 1.172.31.3 und 1172.31.1.1": false, "192.0.2.1": false, "Hallo Geheim-Name": true} {
		if got := liveValue(line, prefixes, []string{"geheim-name"}); got != want {
			t.Errorf("%q: %v", line, got)
		}
	}
}

// The logos of the apps have the frame of Core's: a dark square, three blue fields, the sign in the fourth.
func TestEveryAppHasALogoOfTheFamily(t *testing.T) {
	apps, err := os.ReadDir("catalog")
	if err != nil || len(apps) < 8 {
		t.Fatal(len(apps), err)
	}
	for _, app := range apps {
		id := strings.TrimSuffix(app.Name(), ".yaml")
		b, err := os.ReadFile("public/pk95/logos/" + id + ".svg")
		if err != nil {
			t.Error(err)
			continue
		}
		svg := string(b)
		if !strings.HasPrefix(svg, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64" fill="none">`) || !strings.Contains(svg, `<rect x="6" y="6" width="52" height="52" rx="5" fill="#0d1e35"/>`) ||
			strings.Count(svg, `fill="#3391f0"`) != 1 || strings.Count(svg, `fill="#59b0ff"`) != 2 || !strings.Contains(svg, `stroke="#bce0ff" stroke-width="3"`) {
			t.Error(id, "passt nicht zu den anderen Logos")
		}
	}
}

// install/certsync.sh, the part for sshd: a broken file must never stay behind. Debian 13 runs sshd -t before every
// start of sshd, and SSH would be gone. The marked block runs here with sshd and systemctl faked.
func TestCertsyncScriptNeverLeavesABrokenSshd(t *testing.T) {
	script, err := os.ReadFile("install/certsync.sh")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?ms)^# --- sshd -+\n(.*)^# --- end sshd -+$`).FindSubmatch(script)
	if block == nil {
		t.Fatal("der markierte Abschnitt fehlt")
	}
	const fakes = `set -euo pipefail
say() { echo "SAY $*"; }
fail() { echo "FAIL $*"; exit 1; }
sshd() {
    n="$(cat "$DIR/sshd-calls" 2>/dev/null || echo 0)"; echo $((n + 1)) > "$DIR/sshd-calls"
    if [ "$n" -lt "$SSHD_FAILS" ]; then echo "sshd: invalid" >&2; return 1; fi
}
systemctl() { echo "$*" >> "$DIR/systemctl"; }
`
	const before = "# vorher\nMatch User certsync\nMatch all\n"
	for _, c := range []struct {
		name, fails, before      string
		ok, warns, kept, reloads bool
	}{
		{name: "gültig", fails: "0", ok: true, kept: true, reloads: true},
		{name: "ungültig", fails: "1"},
		{name: "ungültig, mit vorheriger Datei", fails: "1", before: before, kept: true},
		{name: "auch ohne die Datei ungültig", fails: "2", warns: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			conf := dir + "/sshd_config.d/pk95-certsync.conf"
			if err := os.MkdirAll(dir+"/tmp", 0o700); err != nil {
				t.Fatal(err)
			}
			if c.before != "" {
				if err := os.MkdirAll(dir+"/sshd_config.d", 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(conf, []byte(c.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			run := func() (string, error) {
				cmd := exec.Command("bash", "-c", fakes+string(block[1]))
				cmd.Env = []string{"DIR=" + dir, "SSHD_FAILS=" + c.fails, "SSHD_CONF=" + conf, "TMPDIR=" + dir + "/tmp", "PATH=" + os.Getenv("PATH")}
				out, err := cmd.CombinedOutput()
				return string(out), err
			}
			out, err := run()
			if (err == nil) != c.ok {
				t.Errorf("Ende: %v\n%s", err, out)
			}
			if !c.ok && !strings.Contains(out, "FAIL Die neue SSH-Konfiguration für certsync war ungültig (sshd -t) und ist zurückgenommen.") {
				t.Error("keine Meldung:", out)
			}
			if strings.Contains(out, "Achtung: Die SSH-Konfiguration ist auch ohne die neue certsync-Datei ungültig.") != c.warns {
				t.Error("Warnung:", out)
			}
			written, err := os.ReadFile(conf)
			if (err == nil) != c.kept || c.before != "" && string(written) != c.before {
				t.Errorf("Datei: %v\n%s", err, written)
			}
			reloads, _ := os.ReadFile(dir + "/systemctl")
			if (string(reloads) == "try-reload-or-restart ssh\n") != c.reloads || !c.reloads && len(reloads) > 0 {
				t.Errorf("sshd neu geladen: %q", reloads)
			}
			if left, _ := os.ReadDir(dir + "/tmp"); len(left) > 0 {
				t.Error("eine Sicherung bleibt liegen")
			}
			if c.ok {
				if !strings.Contains(string(written), "Match User certsync\n  ChrootDirectory /srv/pk95\n  ForceCommand internal-sftp -R\n  AuthorizedKeysFile /opt/pk95/ssh/authorized_keys/%u") {
					t.Error("Inhalt:", string(written))
				}
				run() // the same again changes nothing
				if again, _ := os.ReadFile(dir + "/systemctl"); len(again) != len(reloads) {
					t.Error("ohne Änderung neu geladen")
				}
			}
		})
	}
}

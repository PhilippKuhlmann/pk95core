package apps

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/docker"
)

// shelf is a folder that stands in for two volumes and their archives; the script runs with the tools of this
// machine.
type shelf struct {
	t           *testing.T
	root, files string
}

func newShelf(t *testing.T) *shelf {
	s := &shelf{t, t.TempDir(), t.TempDir()}
	for _, v := range []string{"a", "b"} {
		out, exit := s.sh(`set -e; mkdir -p "$V/` + v + `/dir/.deep"; cd "$V/` + v + `"; echo alt > file; echo alt > .hidden; echo alt > "dir/.deep/mit leer"
			ln -s file link; chmod 700 .
			mkdir "$B/new-` + v + `"; cd "$B/new-` + v + `"; echo neu > file; echo neu > only-new; mkdir dir; echo neu > dir/x; chmod 750 .
			tar czf "$B/` + v + `.tgz" .`)
		if exit != 0 {
			t.Fatal(out)
		}
	}
	return s
}

func (s *shelf) sh(script string) (string, int) {
	s.t.Helper()
	cmd := exec.Command("sh", "-c", script)
	cmd.Env = append(os.Environ(), "V="+s.root, "B="+s.files)
	out, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		s.t.Error(err)
		return "", -1
	}
	return string(out), cmd.ProcessState.ExitCode()
}

func (s *shelf) replace(mode string) (string, int) {
	return s.sh("MODE=" + mode + "; set -- a a.tgz b b.tgz\n" + replaceScript)
}

// state is every file of a volume with its content, and the mode of the volume itself.
func (s *shelf) state(volume string) string {
	out, _ := s.sh(`cd "$V/` + volume + `"; ls -ld . | cut -c1-10; find . | LC_ALL=C sort | while read -r f; do echo "$f"; [ -d "$f" ] || cat "$f"; done`)
	return out
}

func TestReplaceScript(t *testing.T) {
	s := newShelf(t)
	before := s.state("a")
	if out, exit := s.replace("replace"); exit != 0 {
		t.Fatal(exit, out)
	}
	for _, v := range []string{"a", "b"} {
		eq(t, "neuer Stand", s.state(v), "drwxr-x---\n.\n./dir\n./dir/x\nneu\n./file\nneu\n./only-new\nneu\n")
	}

	// a broken archive, also when it is the second one, changes nothing
	for _, broken := range []string{"a", "b"} {
		s = newShelf(t)
		s.sh(`head -c 60 "$B/` + broken + `.tgz" > "$B/cut"; mv "$B/cut" "$B/` + broken + `.tgz"`)
		if out, exit := s.replace("replace"); exit != 3 {
			t.Errorf("Archiv %s defekt: Code %d %s", broken, exit, out)
		}
		eq(t, "alter Stand", s.state("a")+s.state("b"), before+before)
		if _, exit := s.replace("force"); exit != 4 {
			t.Errorf("ein defektes Archiv geht auch nicht mit Gewalt: Code %d", exit)
		}
	}
}

// The script is killed before each of its commands that change something. "undo" then leads to the old data, or
// to the new data where the old was already being deleted, and a second attempt to the new data.
func TestReplaceScriptCutOff(t *testing.T) {
	s := newShelf(t)
	before := s.state("a")
	s.replace("replace")
	want := s.state("a")
	const places = 48 // more than the script has
	var ended sync.Map
	var group sync.WaitGroup
	slots := make(chan struct{}, 8)
	for n := 1; n <= places; n++ {
		s, bin := newShelf(t), t.TempDir()
		for _, name := range []string{"mv", "mkdir", "rm", "rmdir"} {
			path, err := exec.LookPath(name)
			if err != nil {
				t.Fatal(err)
			}
			script := fmt.Sprintf("#!/bin/sh\necho x >> '%s/count'\nif [ $(wc -l < '%s/count') -ge %d ]; then kill -9 $SCRIPT; exit 1; fi\nexec %s \"$@\"\n", bin, bin, n, path)
			if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		group.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if _, exit := s.sh("export SCRIPT=$$ PATH='" + bin + "':\"$PATH\"; MODE=replace; set -- a a.tgz b b.tgz\n" + replaceScript); exit == 0 {
				ended.Store(n, true)
				return
			}
			time.Sleep(50 * time.Millisecond) // a find of the killed script may still be there
			if out, exit := s.replace("undo"); exit != 0 {
				t.Errorf("Stelle %d: der Rückweg endet mit %d: %s", n, exit, out)
			}
			for _, v := range []string{"a", "b"} {
				if got := s.state(v); got != before && got != want {
					t.Errorf("Stelle %d: Volume %s ist weder alt noch neu:\n%s", n, v, got)
				}
			}
			if out, exit := s.replace("replace"); exit != 0 {
				t.Errorf("Stelle %d: der zweite Versuch endet mit %d: %s", n, exit, out)
			}
			eq(t, "nach dem zweiten Versuch", s.state("a")+s.state("b"), want+want)
		})
	}
	group.Wait()
	first := places + 1
	ended.Range(func(n, _ any) bool { first = min(first, n.(int)); return true })
	t.Log(first-1, "Stellen geprüft")
	if first < 20 || first > places {
		t.Error("die Stellen decken das Skript nicht ab")
	}
}

// With real Docker and Core's image: PK95_PACK_TEST=<image> go test ./internal/apps -run TestPackKeepsPermissions
func TestPackKeepsPermissions(t *testing.T) {
	image := os.Getenv("PK95_PACK_TEST")
	if image == "" {
		t.Skip("ohne PK95_PACK_TEST")
	}
	b := setup(t, func(files fstest.MapFS, cfg *config.Config) {
		files["packtest.yaml"] = &fstest.MapFile{Data: []byte(strings.Replace(demoYAML, "id: demo", "id: packtest", 1))}
		cfg.HelperImage, cfg.CoreContainer = image, "pk95-packtest-nobody"
	})
	b.Service.docker = docker.New(cmp.Or(os.Getenv("PK95_DOCKER_SOCKET"), "/var/run/docker.sock"), "v1.44", time.Minute, nil)
	const volume = "pk95-packtest-data"
	b.must(b.Service.docker.EnsureVolume(b.ctx, volume, "packtest"))
	t.Cleanup(func() { exec.Command("docker", "volume", "rm", "-f", volume).Run() })
	cli := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return string(out)
	}
	in := func(script string) string {
		t.Helper()
		return cli("run", "--rm", "-v", volume+":/d", "alpine:3.25", "sh", "-c", "apk add -q acl attr >/dev/null && cd /d && "+script)
	}
	in(`mkdir -p sysvol/policy && echo eins > sysvol/policy/file && chown -R 3000000:3000008 sysvol &&
		setfattr -n user.NTACL -v geheimnis sysvol sysvol/policy/file && setfacl -m g:3000009:rwx -m d:g:3000009:rx sysvol &&
		setfacl -m u:3000002:r . && ln sysvol/policy/file hart && mkfifo rohr`)
	look := `getfattr -R -d -m - . 2>/dev/null; getfacl -R -n . 2>/dev/null; find . | sort; stat -c '%n %u:%g %a %h' . sysvol hart`
	before := in(look)
	contains(t, before, "user.NTACL")
	contains(t, before, "group:3000009:rwx")
	volumes := cli("volume", "ls", "-q")

	a := b.put(App{AppID: "packtest", Status: Stopped, Tag: "1.0.0", Version: "1.0.0", Policy: "off"})
	k, err := b.backUp(b.ctx, a, "manual")
	b.must(err)
	folder := filepath.Dir(k.Files["data"])
	owner := func(path string) string {
		return cli("run", "--rm", "-v", folder+":/b", "alpine:3.25", "stat", "-c", "%u:%g", "/b/"+path)
	}
	eq(t, "gehört dem Besitzer des Ordners", owner(filepath.Base(k.Files["data"])), owner("."))
	if ok, err := withPermissions(k.Files["data"]); err != nil || !ok {
		t.Error("die Sicherung enthält keine Berechtigungen", err)
	}
	in(`rm -r sysvol hart rohr && setfacl -b . && echo zwei > anderes`)
	b.must(b.restore(b.ctx, k, a, false, false))
	eq(t, "alles wie vorher", in(look), before)

	// an archive of an older Core
	in(`rm -r sysvol && echo alt > nur-alt`)
	cli("run", "--rm", "-v", volume+":/d", "-v", folder+":/b", "alpine:3.21", "tar", "czf", "/b/old.tar.gz", "-C", "/d", ".")
	in(`rm nur-alt`)
	b.must(b.restore(b.ctx, &Backup{Status: "done", Files: map[string]string{"data": filepath.Join(folder, "old.tar.gz")}}, a, false, true))
	contains(t, in("ls"), "nur-alt")
	eq(t, "keine Volumes übrig", cli("volume", "ls", "-q"), volumes)
}

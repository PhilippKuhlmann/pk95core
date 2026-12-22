package apps

import (
	"cmp"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"pk95core/internal/config"
	"pk95core/internal/docker"
)

func TestUpdateDropsOldImages(t *testing.T) {
	b := setup(t)
	b.version = ""
	b.activate("demo")
	old, next := b.imageID("example/demo:1.0.0"), b.imageID("example/demo:2.0.0")
	b.containers["fremd"] = &box{name: "fremd", spec: docker.M{"Image": "sha256:used"}}
	b.stored = []docker.Stored{
		{ID: next, RepoTags: []string{"example/demo:2.0.0"}, RepoDigests: []string{"example/demo@sha256:2"}},
		{ID: old, RepoTags: []string{"example/demo:1.0.0"}},
		{ID: "sha256:a", RepoTags: []string{"example/demo:0.9.0", "example/demo:0.9"}, RepoDigests: []string{"example/demo@sha256:9"}},
		{ID: "sha256:b", RepoTags: nil, RepoDigests: []string{"example/demo@sha256:8"}},
		{ID: "sha256:used", RepoTags: []string{"example/demo:0.7.0"}},
		{ID: "sha256:c", RepoTags: []string{"example/demo-extra:1"}, RepoDigests: []string{"other/demo@sha256:7"}},
	}
	b.exec(`UPDATE installed_apps SET available_version = '2.0.0'`)
	b.must(b.QueueUpdate(b.ctx, "demo", ""))
	eq(t, "Version", b.app1("demo").Tag, "2.0.0")
	var left []string
	for _, i := range b.stored {
		left = append(left, strings.Join(i.RepoTags, "+"))
	}
	eq(t, "Images", strings.Join(left, " "), "example/demo:2.0.0 example/demo:1.0.0   example/demo:0.7.0 example/demo-extra:1")
	eq(t, "ohne Tag", len(b.stored[3].RepoDigests), 0)
	eq(t, "fremdes Verzeichnis", len(b.stored[5].RepoDigests), 1)
	eq(t, "im Protokoll", b.logged("Alte Images gelöscht: 2"), true)
}

// Without the image of the old version the newest of the others stays; without the current one nothing goes.
func TestTheWayBackStays(t *testing.T) {
	for _, c := range []struct{ current, previous, left string }{
		{"now", "a", "now a c"}, {"now", "", "now b c"}, {"now", "now", "now b c"}, {"gone", "a", "now a b c d"}, {"", "", "now a b c d"},
	} {
		b := setup(t)
		mine := map[string]string{docker.LabelSource: "https://example.com/demo"}
		b.stored = []docker.Stored{
			{ID: "now", Created: 9, RepoTags: []string{"example/demo:latest"}, Labels: mine},
			{ID: "a", Created: 1, Labels: mine}, {ID: "b", Created: 3, Labels: mine},
			{ID: "c", Created: 5, Labels: map[string]string{docker.LabelSource: "https://example.com/other"}},
			{ID: "d", Created: 2, Labels: mine},
		}
		b.dropImages(b.ctx, "example/demo", c.current, c.previous)
		eq(t, "übrig bei "+c.current+"/"+c.previous, b.imagesLeft(), c.left)
	}
}

func (b *bench) imagesLeft() string {
	var ids []string
	for _, i := range b.stored {
		ids = append(ids, i.ID)
	}
	return strings.Join(ids, " ")
}

// An app that takes a while to start is not reported as broken after a backup or a restore.
func TestNoAlarmAfterABackup(t *testing.T) {
	b := setup(t, func(_ fstest.MapFS, cfg *config.Config) { cfg.HealthTimeout = 5 * time.Second })
	b.activate("demo")
	b.slow = 5
	b.must(b.QueueBackup(b.ctx, "demo", "manual"))
	b.must(b.Refresh(b.ctx, b.app1("demo")))
	eq(t, "Status nach der Sicherung", b.app1("demo").Status, Running)
	b.must(b.QueueRestore(b.ctx, b.backups()[0]))
	b.must(b.Refresh(b.ctx, b.app1("demo")))
	eq(t, "Status nach dem Zurückspielen", b.app1("demo").Status, Running)
	eq(t, "Alarme", b.eventCount("core.app.unhealthy"), 0)
}

// With real Docker: PK95_IMAGE_TEST=1 go test ./internal/apps -run TestDropImagesForReal
func TestDropImagesForReal(t *testing.T) {
	if os.Getenv("PK95_IMAGE_TEST") == "" {
		t.Skip("ohne PK95_IMAGE_TEST")
	}
	b := setup(t)
	b.Service.docker = docker.New(cmp.Or(os.Getenv("PK95_DOCKER_SOCKET"), "/var/run/docker.sock"), "v1.44", time.Minute, nil)
	const repo = "pk95-imagetest/app"
	cli := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	id := map[string]string{}
	for _, v := range []string{"1", "2", "3", "4", "0", "5"} {
		dir := t.TempDir()
		b.must(os.WriteFile(dir+"/Dockerfile", []byte("FROM scratch\nLABEL v="+v+" "+docker.LabelSource+"=https://example.com/imagetest\nCMD [\"/x\"]\n"), 0o600))
		cli("build", "-q", "-t", repo+":"+v, dir)
		id[v] = cli("image", "inspect", "-f", "{{.Id}}", repo+":"+v)
	}
	cli("tag", repo+":5", repo+":0") // 0 loses its only name
	cli("tag", repo+":1", repo+":eins")
	cli("tag", repo+":2", "pk95-imagetest/other:2")
	box := cli("create", repo+":3")
	t.Cleanup(func() {
		exec.Command("docker", "rm", box).Run()
		for _, v := range []string{"0", "1", "eins", "2", "3", "4", "5"} {
			exec.Command("docker", "rmi", repo+":"+v).Run()
		}
		exec.Command("docker", "rmi", "pk95-imagetest/other:2").Run()
	})
	eq(t, "gelöscht", b.dropImages(b.ctx, repo, id["5"], id["4"]), 3)
	left := strings.Fields(cli("images", "--format", "{{.Tag}}", repo))
	slices.Sort(left)
	eq(t, "übrig", strings.Join(left, " "), "0 3 4 5")
	eq(t, "anderer Name bleibt", cli("image", "inspect", "-f", "{{.Id}}", "pk95-imagetest/other:2"), id["2"])
	for _, v := range []string{"0", "1"} {
		if exec.Command("docker", "image", "inspect", id[v]).Run() == nil {
			t.Errorf("das alte Image %s ist noch da", v)
		}
	}
}

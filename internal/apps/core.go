package apps

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"pk95core/internal/docker"
	"pk95core/internal/events"
	"pk95core/internal/format"
	"pk95core/internal/registry"
	"pk95core/internal/tasks"
	"pk95core/internal/version"
)

// Core cannot replace the container it runs in. A helper container does it with "docker compose", waits
// for the new Core and goes back to the old image when that does not answer. The helper outlives the old
// Core; the new one reads its last words ("RESULT …") and removes it.

const updater = "pk95core-updater"

// Settings in which 1.x keeps the state.
const (
	coreUpdate  = "core_update" // CoreBuild, the newer one
	coreChecked = "core_update_checked_at"
	coreRunning = "core_self_update"        // CoreRun
	coreResult  = "core_self_update_result" // CoreResult
)

const (
	updaterHangs = 20 * time.Minute
	updaterGrace = time.Minute // Docker may take a moment to show the helper
)

// CoreBuild is a newer image of Core.
type CoreBuild struct {
	Digest   string   `json:"digest"`
	Version  nullable `json:"version"`
	Revision nullable `json:"revision"`
	Created  nullable `json:"created"`
}

// Describe names a build for people.
func (b *CoreBuild) Describe() string {
	var parts []string
	if b.Version != "" {
		parts = append(parts, "Version "+string(b.Version)+" ·")
	}
	if b.Revision != "" {
		parts = append(parts, "Build "+string(b.Revision))
	}
	if at := format.Parse(string(b.Created)); !at.IsZero() {
		parts = append(parts, "vom "+at.Format("02.01.2006, 15:04")+" Uhr")
	}
	if parts == nil {
		return "Neues Image in der Registry"
	}
	return strings.Join(parts, " ")
}

// CoreRun is Core's own update while it runs.
type CoreRun struct {
	Started time.Time `json:"started_at"`
	From    nullable  `json:"from"`
	Image   string    `json:"image,omitempty"` // id of the old one, since 2.0.4
}

// CoreResult is how the last one ended: done, current, rolled_back or failed.
type CoreResult struct {
	Result  string    `json:"result"`
	Message string    `json:"message"`
	At      time.Time `json:"at"`
	Log     string    `json:"log"`
}

// Compose is the project Core was started from.
type Compose struct {
	Project, Dir, Service string
	Files                 []string
}

// CoreStatus is all there is to know about Core itself.
type CoreStatus struct {
	Version   string
	InDocker  bool
	Image     string
	Revision  string
	Built     time.Time
	Compose   *Compose
	Available *CoreBuild
	Checked   time.Time
	Running   *CoreRun
	Last      *CoreResult
}

// Updatable says whether Core can update itself now.
func (c *CoreStatus) Updatable() bool {
	return c.Available != nil && c.Compose != nil && c.Running == nil
}

// coreContainer returns nil when Core does not run in Docker.
func (s *Service) coreContainer(ctx context.Context) (*docker.Container, error) {
	// the hostname is the id of the container, unless somebody has set one
	for _, ref := range []string{s.hostname, s.cfg.CoreContainer} {
		if ref == "" {
			continue
		}
		if c, err := s.docker.InspectContainer(ctx, ref); err != nil || c != nil {
			return c, err
		}
	}
	return nil, nil
}

func compose(c *docker.Container) *Compose {
	label := func(name string) string { return c.Config.Labels["com.docker.compose."+name] }
	p := &Compose{Project: label("project"), Dir: label("project.working_dir"), Service: label("service"),
		Files: strings.FieldsFunc(label("project.config_files"), func(r rune) bool { return r == ',' })}
	if p.Project == "" || p.Dir == "" || p.Service == "" || len(p.Files) == 0 {
		return nil
	}
	return p
}

// CoreStatus reads the state of Core. Without Docker the container is simply not known.
func (s *Service) CoreStatus(ctx context.Context) (*CoreStatus, error) {
	st := &CoreStatus{Version: s.cfg.Version}
	if c, err := s.coreContainer(ctx); err == nil && c != nil {
		st.InDocker, st.Image, st.Compose = true, c.Config.Image, compose(c)
		if image, err := s.docker.InspectImage(ctx, c.Image); err == nil && image != nil {
			st.Revision = shortRevision(image.Config.Labels[registry.LabelRevision])
			st.Built = format.Parse(image.Config.Labels[registry.LabelCreated])
		}
	}
	var checked string
	for _, v := range []struct {
		key string
		dst any
	}{{coreUpdate, &st.Available}, {coreChecked, &checked}, {coreRunning, &st.Running}, {coreResult, &st.Last}} {
		if _, err := s.store.State(ctx, v.key, v.dst); err != nil {
			return nil, err
		}
	}
	st.Checked = format.Parse(checked)
	return st, nil
}

var errNotInDocker = errors.New("PK95 Core läuft nicht als Docker-Container.")

// CheckCore looks whether the tag Core runs on points to another image now; nil = Core is up to date.
func (s *Service) CheckCore(ctx context.Context) (*CoreBuild, error) {
	c, err := s.coreContainer(ctx)
	if err != nil {
		return nil, err
	}
	if c == nil {
		return nil, errNotInDocker
	}
	name, tag := docker.SplitRef(c.Config.Image)
	digest, err := s.registry.Digest(ctx, name, tag)
	if err != nil {
		return nil, err
	}
	image, err := s.docker.InspectImage(ctx, c.Image)
	if err != nil {
		return nil, err
	}
	var found *CoreBuild
	if !image.HasDigest(digest) {
		found = &CoreBuild{Digest: digest}
		if labels, err := s.registry.Labels(ctx, name, tag); err == nil { // else the build has no name
			if v := version.Bare(labels[registry.LabelVersion]); version.Is(v) {
				found.Version = nullable(v)
			}
			found.Revision, found.Created = nullable(shortRevision(labels[registry.LabelRevision])), nullable(labels[registry.LabelCreated])
		}
		var known *CoreBuild
		if _, err := s.store.State(ctx, coreUpdate, &known); err != nil {
			return nil, err
		}
		if known == nil || known.Digest != digest {
			what := "eine neue Version"
			if found.Version != "" {
				what = "Version " + string(found.Version)
			}
			s.record(ctx, events.Core, "core.update.available", events.Info, "Für PK95 Core gibt es "+what, found.Describe())
		}
	}
	if err := s.store.PutSetting(ctx, coreUpdate, found); err != nil {
		return nil, err
	}
	return found, s.store.PutSetting(ctx, coreChecked, s.store.Now().UTC().Format(time.RFC3339))
}

// idle returns an error while something is done with an app that a restart of Core would cut off.
func (s *Service) idle(ctx context.Context) error {
	// a failed app keeps the step at which it failed
	list, err := s.Find(ctx, `WHERE step IS NOT NULL AND status <> ? OR status IN (?, ?)`, Failed, Installing, Removing)
	if err != nil {
		return err
	}
	if len(list) > 0 {
		doing := list[0].Step
		if doing != "" {
			doing = " (" + doing + ")"
		}
		return fmt.Errorf("%s wird gerade bearbeitet%s. PK95 Core lässt sich danach aktualisieren.", s.Name(list[0]), doing)
	}
	busy, err := s.tasks.Busy(ctx, tasks.Apps)
	if err == nil && busy {
		err = errors.New("Gerade läuft noch ein Auftrag. PK95 Core lässt sich danach aktualisieren.")
	}
	return err
}

// updating says whether Core is about to be replaced. Tasks on apps wait for the new one.
func (s *Service) updating(ctx context.Context) bool {
	var run CoreRun
	found, err := s.store.State(ctx, coreRunning, &run)
	return err == nil && found
}

// UpdateCore starts the helper. A few seconds later Core stops and comes back as the new version.
func (s *Service) UpdateCore(ctx context.Context) error {
	s.coreMu.Lock()
	defer s.coreMu.Unlock()
	status, err := s.CoreStatus(ctx)
	if err != nil {
		return err
	}
	if status.Running != nil {
		return errors.New("Ein Update von PK95 Core läuft bereits.")
	}
	if err := s.idle(ctx); err != nil {
		return err
	}
	c, err := s.coreContainer(ctx)
	if err != nil {
		return err
	}
	if c == nil {
		return errNotInDocker
	}
	project := compose(c)
	if project == nil {
		return errors.New("PK95 Core wurde nicht mit docker compose gestartet. Update von Hand im LXC: docker compose pull && docker compose up -d")
	}
	present, err := s.docker.InspectImage(ctx, s.cfg.UpdaterImage)
	if err != nil {
		return err
	}
	if present == nil {
		name, tag := docker.SplitRef(s.cfg.UpdaterImage)
		if err := s.docker.Pull(ctx, name, tag); err != nil {
			return err
		}
	}
	if err := s.docker.RemoveContainer(ctx, updater); err != nil {
		return err
	}
	dirs := []string{project.Dir}
	for _, f := range project.Files {
		if d := filepath.Dir(f); !slices.Contains(dirs, d) {
			dirs = append(dirs, d)
		}
	}
	binds := []string{"/var/run/docker.sock:/var/run/docker.sock"}
	for _, d := range dirs {
		binds = append(binds, d+":"+d)
	}
	id, err := s.docker.CreateContainer(ctx, updater, docker.M{
		"Image":      s.cfg.UpdaterImage,
		"Cmd":        []string{"sh", "-c", updateScript(project, c.Config.Image, c.Image, strings.TrimPrefix(c.Name, "/"))},
		"Labels":     docker.M{"pk95.managed": "1", "pk95.helper": "1"},
		"HostConfig": docker.M{"Binds": binds, "NetworkMode": s.cfg.Network},
	})
	if err != nil {
		return err
	}
	run := CoreRun{Started: s.store.Now().UTC().Truncate(time.Second), From: nullable(status.Revision), Image: c.Image}
	if err := s.store.PutSetting(ctx, coreRunning, run); err != nil {
		return err
	}
	// from here on no task begins, see updating; one may have done so a moment ago
	err = s.idle(ctx)
	if err == nil {
		err = s.docker.StartContainer(ctx, id)
	}
	if err != nil {
		return errors.Join(err, s.store.PutSetting(ctx, coreRunning, nil), s.docker.RemoveContainer(ctx, id))
	}
	return nil
}

func updateScript(p *Compose, image, oldImage, container string) string {
	files := ""
	for _, f := range p.Files {
		files += " -f " + quote(f)
	}
	return strings.NewReplacer(
		"{project}", quote(p.Project), "{dir}", quote(p.Dir), "{files}", files, "{service}", quote(p.Service),
		"{image}", quote(image), "{old}", quote(oldImage), "{up}", quote("http://"+container+":8080/up"),
	).Replace(`set -u
say() { echo "$(date '+%H:%M:%S') $*"; }
dc() { docker compose -p {project} --project-directory {dir}{files} "$@"; }
say "Lade das neue Image"
dc pull {service} || { say "RESULT failed Das neue Image ließ sich nicht laden."; exit 1; }
if [ "$(docker image inspect -f '{{.Id}}' {image})" = {old} ]; then say "RESULT current PK95 Core ist bereits aktuell."; exit 0; fi
say "Starte PK95 Core mit dem neuen Image"
if dc up -d --no-build {service}; then
  i=0
  while [ $i -lt 60 ]; do
    sleep 3
    if wget -q -T 3 -O /dev/null {up} 2>/dev/null; then say "RESULT done"; exit 0; fi
    i=$((i + 1))
  done
  say "Die neue Version antwortet nach 3 Minuten nicht"
fi
say "Gehe zur vorigen Version zurück"
if docker tag {old} {image} && dc up -d --no-build {service}; then
  say "RESULT rolled_back Die neue Version startete nicht, die vorige läuft wieder."
  exit 2
fi
say "RESULT failed Auch die Rückkehr zur vorigen Version schlug fehl. Im LXC: docker compose up -d"
exit 1`)
}

var (
	resultLine = regexp.MustCompile(`RESULT (\w+) ?(.*)$`)
	lineTime   = regexp.MustCompile(`^\S+Z `)
)

// FinishCoreUpdate records how Core's own update ended, once the helper is done. It returns the result,
// "" while there is nothing to record. Both the regular check and an open page call it; one of them
// records.
func (s *Service) FinishCoreUpdate(ctx context.Context) (string, error) {
	if !s.coreMu.TryLock() {
		return "", nil
	}
	defer s.coreMu.Unlock()
	var run CoreRun
	if found, err := s.store.State(ctx, coreRunning, &run); err != nil || !found {
		return "", err
	}
	helper, err := s.docker.InspectContainer(ctx, updater)
	if err != nil {
		return "", err
	}
	age := s.store.Now().Sub(run.Started)
	if helper != nil && helper.State.Running && age < updaterHangs || helper == nil && age < updaterGrace {
		return "", nil
	}
	r := CoreResult{Result: "failed", Message: "Der Hilfscontainer ist verschwunden.", At: s.store.Now().UTC().Truncate(time.Second)}
	if helper != nil {
		r.Message = "Das Update hat sich nicht zurückgemeldet."
		lines, err := s.docker.Logs(ctx, updater, 80)
		if err != nil {
			return "", err
		}
		text := make([]string, len(lines))
		for i, l := range lines {
			if m := resultLine.FindStringSubmatch(l.Text); m != nil {
				r.Result, r.Message = m[1], strings.TrimSpace(m[2])
			}
			text[i] = lineTime.ReplaceAllString(l.Text, "")
		}
		r.Log = strings.Join(text, "\n")
	}
	status, err := s.CoreStatus(ctx)
	if err != nil {
		return "", err
	}
	if err := s.store.PutSetting(ctx, coreResult, r); err != nil {
		return "", err
	}
	if r.Result == "done" || r.Result == "current" {
		if err := s.store.PutSetting(ctx, coreUpdate, nil); err != nil {
			return "", err
		}
	}
	if err := s.store.PutSetting(ctx, coreRunning, nil); err != nil {
		return "", err
	}
	problem := r.Message
	if problem == "" {
		problem = r.Log
	}
	known := func(v string) string {
		if v == "" {
			return "?"
		}
		return v
	}
	switch r.Result {
	case "done":
		s.record(ctx, events.Core, "core.update.done", events.Info, "PK95 Core wurde aktualisiert", known(string(run.From))+" → "+known(status.Revision))
		if err := s.tasks.Add(ctx, taskClean, "", run.Image); err != nil {
			slog.Warn("Alte Images von PK95 Core nicht gelöscht", "err", err)
		}
	case "current":
	case "rolled_back":
		s.record(ctx, events.Core, "core.update.failed", events.Critical, "Update von PK95 Core fehlgeschlagen – vorige Version läuft wieder", problem)
	default:
		s.record(ctx, events.Core, "core.update.failed", events.Critical, "Update von PK95 Core fehlgeschlagen", problem)
	}
	if err := s.docker.RemoveContainer(ctx, updater); err != nil {
		return r.Result, fmt.Errorf("Hilfscontainer nicht entfernt: %w", err) // the next update removes it
	}
	return r.Result, nil
}

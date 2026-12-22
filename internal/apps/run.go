package apps

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"pk95core/internal/events"
	"pk95core/internal/store"
	"pk95core/internal/tasks"
)

// A run installs several updates: first the apps one after another, each with backup and way back, then
// Core itself, which replaces the program that does all this. The run is kept in the settings, so the
// new Core ends it with one summary.

// Settings in which 1.x keeps the state.
const (
	runState  = "update_all"
	runResult = "update_all_result"
)

const runHangs = 3 * time.Hour

// Order of the updates; the others follow. DNS late: the downloads of the others need it.
var order = []string{"proxapps", "uptime", "proxy", "dns"}

// Run is a run in progress.
type Run struct {
	Started     time.Time `json:"started_at"`
	Apps        []string  `json:"apps"`
	Core        bool      `json:"core"`
	CoreStarted bool      `json:"core_started"`
	Automatic   bool      `json:"automatic"` // from the maintenance window
	CoreError   string    `json:"core_error,omitempty"`
	CoreSkipped string    `json:"core_skipped,omitempty"`
}

// Summary of the last run.
type Summary struct {
	At    time.Time `json:"at"`
	OK    bool      `json:"ok"`
	Title string    `json:"title"`
	Body  string    `json:"body"`
}

func inOrder(list []*App) []*App {
	rank := func(a *App) int {
		if i := slices.Index(order, a.AppID); i >= 0 {
			return i
		}
		return len(order)
	}
	slices.SortStableFunc(list, func(a, b *App) int { return cmp.Compare(rank(a), rank(b)) })
	return list
}

// Updatable returns the apps whose update can start now, in order.
func (s *Service) Updatable(ctx context.Context) ([]*App, error) {
	list, err := s.Find(ctx, `WHERE available_version IS NOT NULL AND step IS NULL AND status IN (?, ?, ?) ORDER BY app_id`, Running, Unhealthy, Stopped)
	return inOrder(list), err
}

// Run returns the run in progress or nil.
func (s *Service) Run(ctx context.Context) (*Run, error) {
	var r *Run
	_, err := s.store.State(ctx, runState, &r)
	return r, err
}

// LastRun returns the last summary for a day, then nil.
func (s *Service) LastRun(ctx context.Context) (*Summary, error) {
	var r *Summary
	if _, err := s.store.State(ctx, runResult, &r); err != nil || r == nil || r.At.Before(s.store.Now().AddDate(0, 0, -1)) {
		return nil, err
	}
	return r, nil
}

// UpdateAll starts a run with every update there is.
func (s *Service) UpdateAll(ctx context.Context) (*Run, error) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	list, err := s.Updatable(ctx)
	if err != nil {
		return nil, err
	}
	status, err := s.CoreStatus(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.startRun(ctx, list, status.Updatable(), false); err != nil {
		return nil, err
	}
	return s.Run(ctx)
}

// startRun needs runMu.
func (s *Service) startRun(ctx context.Context, list []*App, core, automatic bool) error {
	running, err := s.Run(ctx)
	if err != nil {
		return err
	}
	if running != nil {
		return errors.New("Die Updates laufen bereits.")
	}
	if len(list) == 0 && !core {
		return errors.New("Es gibt keine Updates. Such zuerst nach Updates.")
	}
	run := Run{Started: s.store.Now().UTC().Truncate(time.Second), Apps: []string{}, Core: core, Automatic: automatic}
	for _, a := range list {
		a.Step = "Update eingeplant"
		if err := s.save(ctx, a, "step"); err != nil {
			return err
		}
		run.Apps = append(run.Apps, a.AppID)
	}
	if err := s.store.PutSetting(ctx, runResult, nil); err != nil {
		return err
	}
	if err := s.store.PutSetting(ctx, runState, run); err != nil {
		return err
	}
	for _, id := range run.Apps {
		if err := s.QueueUpdate(ctx, id, ""); err != nil {
			return err
		}
	}
	return nil
}

// Tick moves a run on: "core" when Core's own update was just started, "done" when the run has ended.
// Both the regular check and an open page call it; only one at a time does something.
func (s *Service) Tick(ctx context.Context) (string, error) {
	if !s.runMu.TryLock() {
		return "", nil
	}
	defer s.runMu.Unlock()
	run, err := s.Run(ctx)
	if err != nil || run == nil {
		return "", err
	}
	hangs := s.store.Now().Sub(run.Started) >= runHangs
	if !hangs {
		if busy, err := s.appsBusy(ctx, run.Apps, tasks.Apps); err != nil || busy {
			return "", err
		}
	}
	if run.Core && !run.CoreStarted && !hangs {
		// not while anything at all is waiting or running: it would be cut off
		if busy, err := s.appsBusy(ctx, nil, ""); err != nil || busy {
			return "", err
		}
		if run.Automatic { // the policy or the build may have changed since
			status, err := s.CoreStatus(ctx)
			if err != nil {
				return "", err
			}
			if run.CoreSkipped, err = s.coreReason(ctx, status); err != nil {
				return "", err
			}
			run.Core = run.CoreSkipped == ""
		}
		if run.Core {
			err := s.UpdateCore(ctx)
			if err == nil {
				run.CoreStarted = true
				return "core", s.store.PutSetting(ctx, runState, run)
			}
			slog.Error("Update von Core nicht gestartet", "err", err)
			run.CoreError = err.Error()
		}
	}
	if run.CoreStarted && !hangs {
		var still CoreRun
		if found, err := s.store.State(ctx, coreRunning, &still); err != nil || found {
			return "", err
		}
	}
	return "done", s.summarize(ctx, run)
}

// appsBusy says whether something is going on with these apps (nil = all), or a task waits or runs in
// the lane ("" = any).
func (s *Service) appsBusy(ctx context.Context, ids []string, lane string) (bool, error) {
	list, err := s.All(ctx)
	if err != nil {
		return false, err
	}
	for _, a := range list {
		if (ids == nil || slices.Contains(ids, a.AppID)) && (a.Step != "" && a.Status != Failed || a.Transitional()) {
			return true, nil
		}
	}
	return s.tasks.Busy(ctx, lane)
}

// outcomes tells from the events how the updates of a run ended: true = done.
func (s *Service) outcomes(ctx context.Context, run *Run) (map[string]bool, error) {
	list, err := s.events.Find(ctx, `WHERE type IN ('core.update.done', 'core.update.failed') AND created_at >= ? ORDER BY id`, store.DBTime(run.Started))
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, e := range list {
		out[e.App] = e.Type == "core.update.done"
	}
	return out, nil
}

// Progress is one part of a run for the page: waiting, running, done or failed.
type Progress struct{ Name, State string }

func (s *Service) Progress(ctx context.Context, run *Run) ([]Progress, error) {
	outcomes, err := s.outcomes(ctx, run)
	if err != nil {
		return nil, err
	}
	var out []Progress
	for _, id := range run.Apps {
		a, err := s.App(ctx, id)
		if err != nil && !missing(err) {
			return nil, err
		}
		p := Progress{Name: id, State: "waiting"}
		if a != nil {
			p.Name = s.Name(a)
		}
		if done, ended := outcomes[id]; done {
			p.State = "done"
		} else if ended {
			p.State = "failed"
		} else if a != nil && (a.Status == Installing || a.Step == "Update") {
			p.State = "running"
		}
		out = append(out, p)
	}
	if run.Core {
		p := Progress{Name: "PK95 Core", State: "waiting"}
		if run.CoreError != "" {
			p.State = "failed"
		} else if run.CoreStarted {
			p.State = "running"
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) summarize(ctx context.Context, run *Run) error {
	outcomes, err := s.outcomes(ctx, run)
	if err != nil {
		return err
	}
	var done, failed, skipped []string
	for _, id := range run.Apps {
		name := id
		if a, err := s.App(ctx, id); err == nil {
			name = s.Name(a)
		} else if !missing(err) {
			return err
		}
		if ok, ended := outcomes[id]; ok {
			done = append(done, name)
		} else if ended {
			failed = append(failed, name)
		} else {
			skipped = append(skipped, name)
		}
	}
	if run.Core {
		var r CoreResult
		if _, err := s.store.State(ctx, coreResult, &r); err != nil {
			return err
		}
		switch {
		case run.CoreError != "":
			failed = append(failed, "PK95 Core ("+run.CoreError+")")
		case !run.CoreStarted:
			skipped = append(skipped, "PK95 Core")
		case r.Result == "done" || r.Result == "current":
			done = append(done, "PK95 Core")
		default:
			failed = append(failed, "PK95 Core")
		}
	}
	var counts, body []string
	add := func(names []string, count, line string) {
		if len(names) > 0 {
			counts = append(counts, fmt.Sprintf("%d %s", len(names), count))
			body = append(body, strings.Replace(line, "…", strings.Join(names, ", "), 1))
		}
	}
	add(done, "aktualisiert", "Aktualisiert: …")
	add(failed, "fehlgeschlagen", "Fehlgeschlagen: …. Die vorige Version läuft weiter, Details unter Ereignisse.")
	add(skipped, "nicht gelaufen", "Nicht gelaufen: ….")
	if run.CoreSkipped != "" {
		body = append(body, "PK95 Core nicht aktualisiert: "+run.CoreSkipped+".")
	}
	r := Summary{At: s.store.Now().UTC().Truncate(time.Second), OK: len(failed)+len(skipped) == 0, Body: strings.Join(body, "\n")}
	if r.Title = "Alle Updates abgeschlossen: "; run.Automatic {
		r.Title = "Automatische Updates abgeschlossen: "
	}
	r.Title += strings.Join(counts, ", ")
	severity := events.Info
	if !r.OK {
		severity = events.Warning
	}
	if err := s.store.PutSetting(ctx, runResult, r); err != nil {
		return err
	}
	if err := s.store.PutSetting(ctx, runState, nil); err != nil {
		return err
	}
	s.record(ctx, events.Core, "core.update.all", severity, r.Title, r.Body)
	return nil
}

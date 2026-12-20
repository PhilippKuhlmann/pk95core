package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"pk95core/internal/laravel"
	"pk95core/internal/store"
	"pk95core/internal/version"
)

// The account of the demo, named on its sign-in page.
const (
	User     = "demo"
	Password = "pk95-demo-2026"
)

// newer are the versions the demo offers as updates.
var newer = map[string]string{"proxy": "1.10.2", "uptime": "1.3.0", "file": "1.1.2"}

const day = 24 * 60 // minutes

// Seed fills an empty database: the account, every app running, events, channels, backups and what the
// automation made. Times count back from now, so the demo looks current whenever it starts.
func (b *Backend) Seed(ctx context.Context, st *store.Store, dataDir string) error {
	if _, err := st.CreateFirstUser(ctx, User, Password); err != nil {
		return err
	}
	s := &seeder{ctx: ctx, st: st, now: b.Now().UTC(), dataDir: dataDir}
	for i, sample := range samples {
		if a := b.apps[sample.id]; a != nil {
			s.app(i, sample.id, a.Manifest())
		}
	}
	s.settings()
	s.links()
	s.channels()
	s.events()
	return s.err
}

// seeder stops at the first error.
type seeder struct {
	ctx     context.Context
	st      *store.Store
	now     time.Time
	dataDir string
	err     error
}

// insert adds a row; values alternate between column and value.
func (s *seeder) insert(table string, values ...any) {
	if s.err != nil {
		return
	}
	names, marks, args := "", "", []any{}
	for i := 0; i < len(values); i += 2 {
		if i > 0 {
			names, marks = names+", ", marks+", "
		}
		names, marks = names+values[i].(string), marks+"?"
		v := values[i+1]
		if at, ok := v.(time.Time); ok {
			v = store.DBTime(at)
		}
		args = append(args, v)
	}
	if _, err := s.st.DB.ExecContext(s.ctx, "INSERT INTO "+table+" ("+names+") VALUES ("+marks+")", args...); err != nil {
		s.err = fmt.Errorf("Demo: %s: %w", table, err)
	}
}

func (s *seeder) before(minutes int) time.Time {
	return s.now.Add(-time.Duration(minutes) * time.Minute)
}

func (s *seeder) encrypted(text string) string {
	out, err := s.st.Crypt.Encrypt(text)
	if err != nil && s.err == nil {
		s.err = err
	}
	return out
}

func encode(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err) // the sample data is at fault
	}
	return string(raw)
}

func (s *seeder) app(i int, id string, manifest M) {
	release, name := manifest["version"].(string), manifest["name"].(string)
	policy := "notify"
	if id == "proxy" {
		policy = "patch"
	}
	var available any
	if v := newer[id]; v != "" && version.Compare(v, release) > 0 {
		available = v
	}
	y, m, d := s.now.AddDate(0, 0, i*6-60).Date()
	s.insert("installed_apps", "app_id", id, "status", "running", "tag", "latest", "container_id", hash("pk95-" + id)[:12],
		"token", s.encrypted(laravel.NewAppKey()), "manifest", encode(manifest), "version", release, "last_seen_at", s.now,
		"update_policy", policy, "image_id", "sha256:"+hash(registryPath+"pk95-"+id+":latest"), "available_version", available,
		"update_checked_at", s.before(40), "created_at", time.Date(y, m, d, 9, 12+i, 0, 0, time.UTC), "updated_at", s.now)

	for _, l := range []struct {
		minutes int
		text    string
	}{
		{26 * day, "Image " + registryPath + "pk95-" + id + ":latest geladen"},
		{26*day - 1, "Container angelegt und gestartet"},
		{26*day - 2, name + " ist bereit (Version " + release + ")"},
		{3*day + 210, "Sicherung erstellt (planmäßig)"}, {2*day + 210, "Sicherung erstellt (planmäßig)"},
		{day + 210, "Sicherung erstellt (planmäßig)"}, {210, "Sicherung erstellt (planmäßig)"},
	} {
		s.insert("app_logs", "app_id", id, "level", "info", "message", l.text, "created_at", s.before(l.minutes))
	}

	// the backups of the last nights; there are no files, restoring them only looks as if
	r := newRandom("backup " + id)
	size := float64(r.Int(8, 120) << 20)
	for ago := 6; ago >= 0; ago-- {
		y, m, d := s.now.AddDate(0, 0, -ago).Date()
		at := time.Date(y, m, d, 2, 30+r.Int(0, 9), 0, 0, time.UTC)
		if at.After(s.now) {
			continue
		}
		reason := "scheduled"
		if id == "dns" && ago == 3 {
			reason = "update"
		}
		file := filepath.Join(s.dataDir, "backups", id, at.Format("20060102-150405")+"-data.tar.gz")
		s.insert("backups", "app_id", id, "reason", reason, "status", "done", "version", release, "files", encode(M{"data": file}),
			"size", int64(size*(1+float64(6-ago)*0.01)), "created_at", at, "updated_at", at.Add(time.Minute))
	}
}

func (s *seeder) settings() {
	for key, value := range map[string]any{
		"automation_base_domain": "muster.example",
		"automation_public_ip":   "198.51.100.24",
		"automation_lan_ip":      "192.168.10.5",
		"uptime_public_url":      "https://status.muster.example",
		"file_default_ip":        "192.168.10.12",
		"time_default_ip":        "192.168.10.13",
		"maintenance_last_run":   s.now.Format(time.DateOnly),
		// PK95 Proxy → Zugriffe hides the polling of PK95 Uptime
		"proxy_log_hidden_clients": L{"Uptime-Monitor"},
	} {
		if s.err == nil {
			s.err = s.st.PutSetting(s.ctx, key, value)
		}
	}
}

// links are what the automation made for the deployments 1 to 5 of PK95 ProxApps and for the status
// pages: hosts in PK95 Proxy, monitors in PK95 Uptime, records in PK95 DNS.
func (s *seeder) links() {
	add := func(source string, id int, name, hostname, sub, target string, host, record, days int) {
		s.insert("app_links", "source_app", source, "source_id", id, "name", name, "hostname", hostname, "domain", sub+".muster.example",
			"target", target, "proxy_host_id", host, "monitor_ids", encode(L{sub}), "state", "active", "dns_record_id", record,
			"dns_answer", "192.168.10.5", "checked_at", s.before(7), "created_at", s.before(days*day), "updated_at", s.now)
	}
	for i, d := range []struct {
		name, hostname, sub string
		days                int
	}{
		{"Nextcloud", "nextcloud", "nextcloud", 40}, {"Vaultwarden", "vaultwarden", "vault", 33}, {"Gitea", "gitea", "git", 21},
		{"BookStack", "bookstack", "wiki", 12}, {"Paperless-ngx", "paperless", "paperless", 1},
	} {
		add("proxapps", i+1, d.name, d.hostname, d.sub, fmt.Sprintf("http://192.168.10.%d:80", 51+i), i+1, 101+i, d.days)
	}
	add("uptime-status", 1, "Statusseiten", "PK95 Uptime", "status", "http://192.168.10.5:3002", 6, 106, 0)
}

func (s *seeder) channels() {
	for _, c := range []struct {
		name, kind string
		config     M
		severity   string
		types      any
		success    int // minutes ago
	}{
		{"IT-Bereitschaft (Telegram)", "telegram", M{"bot_token": "demo", "chat_id": "-1001234567890"}, "warning", nil, 5 * 60},
		{"it@muster.example", "email", M{"to": "it@muster.example"}, "critical", nil, 2 * day},
		{"ntfy Updates", "ntfy", M{"url": "https://ntfy.sh", "topic": "muster-pk95"}, "info", encode(L{"core.update.*"}), day},
	} {
		s.insert("notification_channels", "name", c.name, "type", c.kind, "config", s.encrypted(encode(c.config)), "enabled", true,
			"min_severity", c.severity, "types", c.types, "last_success_at", s.before(c.success), "created_at", s.now, "updated_at", s.now)
	}
}

func (s *seeder) events() {
	for _, e := range []struct {
		minutes                          int
		app, kind, severity, title, body string
	}{
		{12, "uptime", "monitor.down", "warning", "drucker-eg ist nicht erreichbar", "Ping 192.168.10.40: Zeitüberschreitung nach 3 Versuchen"},
		{38, "proxy", "security.ban", "info", "203.0.113.77 für 1 Stunde gesperrt", "24 fehlgeschlagene Anmeldungen an vault.muster.example"},
		{95, "dns", "blocklist.updated", "info", "Sperrlisten aktualisiert", "4 Listen, 186.240 Domains"},
		{190, "core", "core.update.available", "info", "Für PK95 Proxy gibt es Version 1.10.2", ""},
		{210, "core", "core.backup.done", "info", "Planmäßige Sicherung aller Apps abgeschlossen", "8 Apps gesichert, 418 MB"},
		{6 * 60, "uptime", "monitor.up", "info", "paperless.muster.example ist wieder erreichbar", "Ausfall dauerte 4 Minuten"},
		{6*60 + 4, "uptime", "monitor.down", "critical", "paperless.muster.example ist ausgefallen", "HTTP 502 Bad Gateway"},
		{9 * 60, "ad", "user.locked", "warning", "Konto j.weber gesperrt", "Zu viele falsche Kennwörter von NB-WEBER"},
		{14 * 60, "proxy", "certificate.renewed", "info", "Zertifikat für nextcloud.muster.example erneuert",
			"Let's Encrypt, gültig bis " + s.now.AddDate(0, 0, 89).Format("02.01.2006")},
		{20 * 60, "dyndns", "record.updated", "info", "home.muster.example zeigt auf 198.51.100.24", "Neue IPv4-Adresse vom Router gemeldet"},
		{26 * 60, "proxapps", "deployment.done", "info", "Paperless-ngx bereitgestellt", "LXC 205 auf pve2, 192.168.10.55"},
		{27 * 60, "core", "core.link.active", "info", "Paperless-ngx ist unter https://paperless.muster.example erreichbar",
			"Proxy-Host, Monitor und DNS-Eintrag angelegt"},
		{2 * day, "file", "share.created", "info", "Freigabe „Buchhaltung“ angelegt", "Zugriff: Gruppe Buchhaltung"},
		{3 * day, "core", "core.update.done", "info", "PK95 DNS wurde aktualisiert", "1.4.0 → 1.5.0"},
		{4 * day, "uptime", "certificate.expiring", "warning", "Zertifikat von wiki.muster.example läuft in 12 Tagen ab", ""},
		{5 * day, "ad", "gpo.changed", "info", "Gruppenrichtlinie „Laufwerke Vertrieb“ geändert", ""},
		{5*day + 2*60 + 50, "time", "time.synced", "info", "Zeitserver wieder synchron",
			"Referenz ptbtime1.ptb.de (Stratum 1), Abweichung 0,4 ms nach 21 Minuten"},
		{5*day + 3*60 + 11, "time", "time.unsynced", "critical", "Zeitserver nicht synchron",
			"Keine Zeitquelle erreichbar. Der Server antwortet aus der eigenen Uhr (Stratum 10)."},
	} {
		var body any
		if e.body != "" {
			body = e.body
		}
		s.insert("app_events", "app_id", e.app, "type", e.kind, "severity", e.severity, "title", e.title, "body", body,
			"occurred_at", s.before(e.minutes), "created_at", s.now)
	}
}

package web

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"

	"pk95core/internal/live"
)

// settings is the page "Einstellungen". The numbers are text: that is what the fields hold, also
// while somebody types.
type settings struct {
	server *Server

	MaintenanceTime string `live:"maintenanceTime"`
	BackupKeep      string `live:"backupKeep"`
	IdleMinutes     string `live:"idleMinutes"`
	ProxyCertsGid   string `live:"proxyCertsGid"`

	lastRun string
}

func (s *Server) registerSettings() {
	live.Register(s.live, "settings", func() *settings { return &settings{server: s} }, live.Options[*settings]{
		Actions: map[string]func(*settings, *live.Ctx, live.Args) error{"save": (*settings).save, "checkUpdates": (*settings).checkUpdates},
	})
}

func (p *settings) Mount(c *live.Ctx) error {
	var keep, idle, gid int
	for key, dst := range map[string]any{
		"maintenance_time": &p.MaintenanceTime, "backup_keep": &keep, "idle_logout_minutes": &idle, "proxy_certs_gid": &gid,
	} {
		if err := p.server.store.Setting(c, key, dst); err != nil {
			return err
		}
	}
	p.BackupKeep, p.IdleMinutes, p.ProxyCertsGid = strconv.Itoa(keep), strconv.Itoa(idle), strconv.Itoa(gid)
	return nil
}

var clock = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)

func (p *settings) save(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	number := func(field, value string, ok func(int) bool, message string) int {
		n, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil || !ok(n) {
			c.Errors.Add(field, message)
		}
		return n
	}
	if !clock.MatchString(p.MaintenanceTime) {
		c.Errors.Add("maintenanceTime", "Bitte als HH:MM angeben, z. B. 03:30")
	}
	keep := number("backupKeep", p.BackupKeep, func(n int) bool { return n >= 1 && n <= 100 }, "Eine Anzahl von 1 bis 100.")
	idle := number("idleMinutes", p.IdleMinutes, func(n int) bool { return slices.Contains(idleChoices, n) }, "Bitte eine Zeit aus der Liste wählen.")
	gid := number("proxyCertsGid", p.ProxyCertsGid, func(n int) bool { return n >= 1000 && n <= 65534 }, "Eine Gruppen-ID von 1000 bis 65534.")
	if len(c.Errors) > 0 {
		return nil
	}
	for key, value := range map[string]any{
		"maintenance_time": p.MaintenanceTime, "backup_keep": keep, "idle_logout_minutes": idle, "proxy_certs_gid": gid,
	} {
		if err := p.server.store.PutSetting(c, key, value); err != nil {
			return err
		}
	}
	// this page stays open and goes on with the new time (resources/js/idle.js)
	minutes, err := p.server.idleMinutes(c, visitOf(c.Request))
	if err != nil {
		return err
	}
	c.Dispatch("idle-changed", map[string]any{"minutes": minutes})
	c.Notice("success", "Einstellungen gespeichert.")
	return nil
}

func (p *settings) checkUpdates(c *live.Ctx, _ live.Args) error {
	if err := p.server.lookForUpdates(c); err != nil {
		return err
	}
	c.Notice("success", "Nach Updates gesucht. Ergebnisse stehen bei den Apps und unter „Ereignisse“.")
	return nil
}

func (p *settings) Render(c *live.Ctx) (templ.Component, error) {
	p.lastRun = "Noch nie gelaufen"
	var last string
	if err := p.server.store.Setting(c, "maintenance_last_run", &last); err == nil && len(last) >= 10 {
		if day, err := time.Parse(time.DateOnly, last[:10]); err == nil {
			p.lastRun = "Zuletzt am " + day.Format("02.01.2006")
		}
	}
	return settingsView(c, p), nil
}

func idleLabel(minutes int) string {
	switch {
	case minutes == 0:
		return "Nie"
	case minutes < 60:
		return fmt.Sprintf("Nach %d Minuten", minutes)
	case minutes == 60:
		return "Nach 1 Stunde"
	}
	return fmt.Sprintf("Nach %d Stunden", minutes/60)
}

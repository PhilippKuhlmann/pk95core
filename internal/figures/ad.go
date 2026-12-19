package figures

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"pk95core/internal/format"
)

// AD are the figures of PK95 AD.
type AD struct {
	Ready                           bool   // false: the domain is not set up
	State                           string // then: "provisioning" while that runs
	Realm                           string
	Users, Groups, Computers, Rules int
	Locked                          *int
	Clock                           *ADClock // nil: PK95 AD before 1.4.0
	Checks                          []Check
}

// Check is a part of the domain controller that works or not.
type Check struct {
	Label, Message string // the message of the app when it does not
	Tone           string // "ok", "warn" or "bad"
}

func (c Check) OK() bool { return c.Tone == "ok" }

// ADTime is the clock of PK95 AD as it reports it. It only compares itself with the servers; the
// Proxmox host sets it.
type ADTime struct {
	Now          string   `json:"now"`
	OffsetMS     *float64 `json:"offset_ms"`
	Source       string   `json:"source"`
	Synchronized bool     `json:"synchronized"`
	Status       string   `json:"status"`
	Message      string   `json:"message"`
}

// ADClock is ADTime with the difference to the clock of Core, so a stored answer still shows the time.
type ADClock struct {
	ADTime
	Skew time.Duration
}

// ClockOf returns nil when the app sends no usable time.
func ClockOf(t *ADTime, read time.Time) *ADClock {
	if t == nil {
		return nil
	}
	now, err := time.Parse(time.RFC3339Nano, t.Now)
	if err != nil {
		return nil
	}
	c := &ADClock{*t, now.Sub(read)}
	if !slices.Contains([]string{"ok", "warn", "error", "unknown"}, c.Status) {
		c.Status = "unknown"
	}
	return c
}

// Tone is "ok", "warn", "bad" or "muted".
func (c *ADClock) Tone() string {
	return cmp.Or(map[string]string{"ok": "ok", "warn": "warn", "error": "bad"}[c.Status], "muted")
}

// Line: "synchron mit de.pool.ntp.org · Abweichung 2 ms". servers are the configured ones, nil = not known.
func (c *ADClock) Line(servers []string) string {
	if c.Source == "" {
		switch {
		case c.Status != "unknown":
			return "keine Referenz erreichbar"
		case servers != nil && len(servers) == 0:
			return "keine Referenz"
		}
		return "wird geprüft"
	}
	line := "Referenz " + c.Source
	if c.Synchronized {
		line = "synchron mit " + c.Source
	}
	if c.OffsetMS != nil {
		line += " · Abweichung " + Offset(*c.OffsetMS)
		if *c.OffsetMS >= 1000 {
			line += " (Uhr geht vor)"
		} else if *c.OffsetMS <= -1000 {
			line += " (Uhr geht nach)"
		}
	}
	return line
}

// Offset is a difference of clocks: "0,4 ms", "1,2 s", "3 min 5 s".
func Offset(ms float64) string {
	ms = math.Abs(ms)
	switch {
	case ms < 1:
		return format.Number(ms, 1) + " ms"
	case ms < 1000:
		return format.Number(ms, 0) + " ms"
	case ms < 60000:
		return format.Number(ms/1000, 1) + " s"
	}
	s := int(math.Round(ms / 1000))
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

type adNTP struct {
	Available *bool   `json:"available"`
	Message   string  `json:"message"`
	Time      *ADTime `json:"time"`
}

type adHealth struct {
	OK      *bool  `json:"ok"`
	Message string `json:"message"`
}

type adStatus struct {
	State string `json:"state"`
	Samba struct {
		State    string          `json:"state"`
		LastExit string          `json:"last_exit"`
		Services map[string]bool `json:"services"`
	} `json:"samba"`
	NTP    *adNTP `json:"ntp"`
	Domain *struct {
		Realm string `json:"realm"`
	} `json:"domain"`
}

func (s *Service) ad(ctx context.Context, src *source) (*Figures, error) {
	st, err := get[adStatus](ctx, src, "/api/status", nil)
	if err != nil {
		return nil, err
	}
	if st.State != "ready" {
		text := "PK95 AD: Domäne noch nicht eingerichtet"
		if st.State == "provisioning" {
			text = "PK95 AD: Die Domäne wird gerade eingerichtet."
		}
		return &Figures{AD: &AD{State: st.State}, Warnings: []Warning{{Text: text, Page: "domain"}}}, nil
	}
	type domain struct {
		Realm  string `json:"realm"`
		Counts struct {
			Users     int `json:"users"`
			Groups    int `json:"groups"`
			Computers int `json:"computers"`
			Rules     int `json:"gpos"`
		} `json:"counts"`
		NTP      *adNTP    `json:"ntp"`
		Resolver *adHealth `json:"resolver"`
		IDMap    *adHealth `json:"idmap"`
	}
	d, err := get[domain](ctx, src, "/api/domain", nil)
	if err != nil {
		return nil, err
	}
	ad := &AD{Ready: true, State: st.State, Realm: d.Realm, Users: d.Counts.Users, Groups: d.Counts.Groups, Computers: d.Counts.Computers, Rules: d.Counts.Rules}
	if ad.Realm == "" && st.Domain != nil {
		ad.Realm = st.Domain.Realm
	}
	ad.Checks = append(ad.Checks, sambaCheck(st))
	if ntp := cmp.Or(d.NTP, st.NTP); ntp != nil {
		ad.Clock = ClockOf(ntp.Time, s.now())
		ad.Checks = append(ad.Checks, ntpCheck(ntp, ad.Clock))
	}
	for _, h := range []struct {
		label string
		*adHealth
	}{{"DNS-Auflösung", d.Resolver}, {"Unix-IDs", d.IDMap}} {
		if h.adHealth == nil {
			continue
		}
		c := Check{Label: h.label, Tone: "ok"}
		if h.OK != nil && !*h.OK {
			c.Tone, c.Message = "warn", cmp.Or(h.Message, h.label+": Problem.")
		}
		ad.Checks = append(ad.Checks, c)
	}

	// the locked accounts are a bonus
	type users struct {
		Items []struct {
			Locked bool `json:"locked"`
		} `json:"items"`
	}
	if list := bonus[users](ctx, src, "/api/users", nil); list != nil {
		n := 0
		for _, u := range list.Items {
			if u.Locked {
				n++
			}
		}
		ad.Locked = &n
	}

	f := &Figures{AD: ad}
	for _, c := range ad.Checks {
		if !c.OK() {
			f.Warnings = append(f.Warnings, Warning{"PK95 AD: " + c.Message, "domain", c.Tone == "bad"})
		}
	}
	return f, nil
}

func sambaCheck(st adStatus) Check {
	c := Check{Label: "Samba", Tone: "ok"}
	switch state := cmp.Or(st.Samba.State, "running"); state {
	case "starting", "backup": // on its way, not a problem
		return c
	case "running":
	default:
		c.Tone, c.Message = "warn", "Samba läuft nicht"
		if state == "restarting" {
			c.Message += " und wird neu gestartet"
		}
		if st.Samba.LastExit != "" {
			c.Message += ": " + st.Samba.LastExit
		} else {
			c.Message += "."
		}
		return c
	}
	names := []struct{ key, label string }{{"ldap", "LDAP"}, {"kerberos", "Kerberos"}, {"smb", "SMB"}, {"dns", "DNS"}}
	var down []string
	rest := maps.Clone(st.Samba.Services)
	for _, n := range names {
		if up, ok := rest[n.key]; ok && !up {
			down = append(down, n.label)
		}
		delete(rest, n.key)
	}
	for _, key := range slices.Sorted(maps.Keys(rest)) {
		if !rest[key] {
			down = append(down, strings.ToUpper(key))
		}
	}
	switch len(down) {
	case 0:
	case 1:
		c.Tone, c.Message = "warn", "Der Dienst "+down[0]+" antwortet nicht."
	default:
		c.Tone, c.Message = "warn", "Die Dienste "+strings.Join(down, ", ")+" antworten nicht."
	}
	return c
}

func ntpCheck(n *adNTP, clock *ADClock) Check {
	switch {
	case n.Available != nil && !*n.Available:
		return Check{"NTP", cmp.Or(n.Message, "NTP ist nicht verfügbar."), "warn"}
	case clock != nil && (clock.Status == "warn" || clock.Status == "error"):
		return Check{"NTP", cmp.Or(clock.Message, "Die Uhr weicht ab: "+clock.Line(nil)), clock.Tone()}
	}
	return Check{Label: "NTP", Tone: "ok"}
}

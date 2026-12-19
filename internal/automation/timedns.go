package automation

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"pk95core/internal/apps"
	"pk95core/internal/events"
)

// The address records of PK95 Time in PK95 DNS: A and AAAA of its DNS name → its server address, kept in
// step with its network. Core remembers which records are its own and only changes those; a name that
// already has another address stays as it is until the user hands the record over (AdoptTimeDNS).

// States of TimeDNS.
const (
	TimeOK         = "ok"
	TimeMissing    = "missing"  // records to write, only when nothing was written
	TimeConflict   = "conflict" // a record Core did not create
	TimeOff        = "off"      // switched off under Automatik
	TimeNotRunning = "no_time"
	TimeNoName     = "no_name" // no DNS name or no address
	TimeNoDNS      = "no_dns"
	TimeDNSStopped = "dns_stopped"
	TimeError      = "error"
)

// TimeDNS is the result of a comparison.
type TimeDNS struct {
	State   string
	Name    string
	Records []TimeRecord
	Changed []string
	Message string
}

// TimeRecord is one wanted record.
type TimeRecord struct {
	Type      string // A or AAAA
	Value     string
	State     string // ok, missing, other
	Found     string // what PK95 DNS has
	Adoptable bool   // a single plain record Core may take over
}

const timeSetting = "time_dns_records"

// timeRecords are Core's records for PK95 Time.
type timeRecords struct {
	Name string           `json:"name"`
	IDs  map[string]int64 `json:"ids"`
}

func (r *timeRecords) UnmarshalJSON(raw []byte) error {
	var v struct {
		Name string
		IDs  json.RawMessage
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return err
	}
	*r = timeRecords{Name: v.Name, IDs: map[string]int64{}}
	if string(v.IDs) == "[]" || len(v.IDs) == 0 { // PHP's empty map
		return nil
	}
	return json.Unmarshal(v.IDs, &r.IDs)
}

// TimeRecordIDs are the records in PK95 DNS that Core keeps for PK95 Time.
func (s *Service) TimeRecordIDs(ctx context.Context) ([]int64, error) {
	var stored timeRecords
	_, err := s.store.State(ctx, timeSetting, &stored)
	return slices.Collect(maps.Values(stored.IDs)), err
}

// CheckTimeDNS compares without changing anything.
func (s *Service) CheckTimeDNS(ctx context.Context) TimeDNS {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.syncTimeDNS(ctx, false)
}

// SyncTimeDNS brings PK95 DNS in line with the network of PK95 Time.
func (s *Service) SyncTimeDNS(ctx context.Context) (TimeDNS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.syncTimeDNS(ctx, true)
	return r, s.recordTimeDNS(ctx, r)
}

func (s *Service) recordTimeDNS(ctx context.Context, r TimeDNS) error {
	if len(r.Changed) == 0 {
		return nil
	}
	_, err := s.events.Add(ctx, events.Event{App: "time", Type: "core.time.dns", Severity: events.Info, Title: "DNS-Eintrag von PK95 Time angepasst",
		Body: "PK95 Core hat in PK95 DNS geändert: " + strings.Join(r.Changed, ", ") + ".", Data: map[string]any{"name": r.Name}})
	return err
}

func (s *Service) syncTimeDNS(ctx context.Context, write bool) (out TimeDNS) {
	fail := func(err error) TimeDNS {
		out.State, out.Message = TimeError, err.Error()
		return out
	}
	as := func(state string) TimeDNS { out.State = state; return out }

	on := false
	if err := s.store.Setting(ctx, "automation_dns", &on); err != nil {
		return fail(err)
	}
	if !on {
		return as(TimeOff)
	}
	dns, err := s.app(ctx, "dns", "")
	if err != nil {
		return fail(err)
	}
	stored := timeRecords{IDs: map[string]int64{}}
	if _, err := s.store.State(ctx, timeSetting, &stored); err != nil {
		return fail(err)
	}
	time, err := s.app(ctx, "time", "")
	if err != nil {
		return fail(err)
	}
	if time == nil {
		installed, err := s.installed(ctx, "time")
		if err != nil {
			return fail(err)
		}
		if !installed && write { // its records go with the app
			s.forgetTimeDNS(ctx, dns, &stored, &out)
		}
		return as(TimeNotRunning)
	}

	var network struct {
		Name string  `json:"dns_name"`
		IPv4 *string `json:"ipv4"`
		IPv6 *string `json:"ipv6"`
	}
	res, err := time.Get(ctx, "/api/network", nil)
	if err := read(res, err, &network); err != nil {
		return fail(err)
	}
	out.Name = strings.TrimRight(strings.ToLower(strings.TrimSpace(network.Name)), ".")
	wanted := map[string]string{}
	if network.IPv4 != nil && strings.TrimSpace(*network.IPv4) != "" {
		wanted["A"] = strings.TrimSpace(*network.IPv4)
		if network.IPv6 != nil && strings.TrimSpace(*network.IPv6) != "" {
			wanted["AAAA"] = strings.TrimSpace(*network.IPv6)
		}
	}
	if dns == nil {
		installed, err := s.installed(ctx, "dns")
		if err != nil {
			return fail(err)
		}
		if installed {
			return as(TimeDNSStopped)
		}
		return as(TimeNoDNS)
	}
	if write && stored.Name != "" && (stored.Name != out.Name || len(wanted) == 0) {
		s.forgetTimeDNS(ctx, dns, &stored, &out)
	}
	if out.Name == "" || len(wanted) == 0 {
		return as(TimeNoName)
	}
	if err := s.compareTimeDNS(ctx, dns, wanted, &stored, write, &out); err != nil {
		return fail(err)
	}
	out.State = TimeOK
	for _, r := range out.Records {
		if r.State == "other" {
			return as(TimeConflict)
		}
		if r.State == TimeMissing {
			out.State = TimeMissing
		}
	}
	return out
}

func (s *Service) compareTimeDNS(ctx context.Context, dns *apps.Client, wanted map[string]string, stored *timeRecords, write bool, out *TimeDNS) (err error) {
	named, legacy, err := recordsOf(ctx, dns, out.Name)
	if legacy {
		err = errors.New("Diese Version von PK95 DNS kennt noch keine DNS-Einträge. Bitte PK95 DNS aktualisieren.")
	}
	if err != nil {
		return err
	}
	if stored.Name != out.Name {
		if stored.Name != "" && len(stored.IDs) > 0 && write {
			return errors.New("Die Einträge unter dem alten Namen " + stored.Name + " ließen sich noch nicht entfernen.")
		}
		*stored = timeRecords{IDs: map[string]int64{}}
	}
	if write {
		defer func() { // also what was done before a failure must be remembered
			stored.Name = out.Name
			if len(stored.IDs) == 0 {
				stored.Name = ""
			}
			err = cmp.Or(err, s.store.PutSetting(ctx, timeSetting, stored))
		}()
	}
	for _, kind := range []string{"A", "AAAA"} {
		same := slices.DeleteFunc(slices.Clone(named), func(r dnsRecord) bool { return r.Type != kind })
		ours := oursOf(same, stored.IDs[kind])
		value, want := wanted[kind]
		r := TimeRecord{Type: kind, Value: value, State: TimeOK, Found: value}
		cname := slices.IndexFunc(named, func(r dnsRecord) bool { return r.Type == "CNAME" })
		switch {
		case !want: // no address of this family any more
			if ours != nil && write {
				if err := deleteTimeRecord(ctx, dns, ours.ID); err != nil {
					return err
				}
				out.Changed = append(out.Changed, kind+" "+out.Name+" entfernt")
			}
			delete(stored.IDs, kind)
			continue
		case ours != nil:
			stored.IDs[kind] = ours.ID
			if !strings.EqualFold(ours.Value, value) {
				if !write {
					r.State, r.Found = TimeMissing, ours.Value
				} else if _, err := ok(dns.Put(ctx, recordPath(ours.ID), timeRecordBody(out.Name, kind, value, ours))); err != nil {
					return err
				} else {
					out.Changed = append(out.Changed, kind+" "+out.Name+" → "+value)
				}
			}
		default:
			delete(stored.IDs, kind)
			switch {
			case cname >= 0:
				r.State, r.Found = "other", "CNAME → "+named[cname].Value
			case len(same) == 1 && strings.EqualFold(same[0].Value, value):
				r.Adoptable = true // the right address, but not Core's
			case len(same) > 0:
				var found []string
				for _, x := range same {
					found = append(found, x.Value)
				}
				r.State, r.Found, r.Adoptable = "other", strings.Join(found, ", "), len(same) == 1
			case write:
				var created dnsRecord
				res, err := dns.Post(ctx, "/api/records", timeRecordBody(out.Name, kind, value, nil))
				if err := read(res, err, &created); err != nil {
					return err
				}
				stored.IDs[kind] = created.ID
				out.Changed = append(out.Changed, kind+" "+out.Name+" → "+value)
			default:
				r.State, r.Found = TimeMissing, ""
			}
		}
		out.Records = append(out.Records, r)
	}
	return nil
}

// AdoptTimeDNS hands the single A or AAAA record of the name that Core did not create over to Core: it
// gets the server address and Core's mark; TTL, PTR and the switch stay.
func (s *Service) AdoptTimeDNS(ctx context.Context) (TimeDNS, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := s.syncTimeDNS(ctx, false)
	dns, err := s.app(ctx, "dns", "")
	if err != nil || dns == nil || before.Name == "" || !slices.Contains([]string{TimeOK, TimeMissing, TimeConflict}, before.State) {
		return before, err
	}
	fail := func(err error) (TimeDNS, error) {
		before.State, before.Message = TimeError, err.Error()
		return before, nil
	}
	named, _, err := recordsOf(ctx, dns, before.Name)
	if err != nil {
		return fail(err)
	}
	stored := timeRecords{IDs: map[string]int64{}}
	if _, err := s.store.State(ctx, timeSetting, &stored); err != nil {
		return before, err
	}
	if stored.Name != before.Name {
		stored = timeRecords{Name: before.Name, IDs: map[string]int64{}}
	}
	var adopted []string
	for _, r := range before.Records {
		same := slices.DeleteFunc(slices.Clone(named), func(x dnsRecord) bool { return x.Type != r.Type })
		if !r.Adoptable || len(same) != 1 {
			continue
		}
		if _, err := ok(dns.Put(ctx, recordPath(same[0].ID), timeRecordBody(before.Name, r.Type, r.Value, &same[0]))); err != nil {
			return fail(err)
		}
		stored.IDs[r.Type] = same[0].ID
		if err := s.store.PutSetting(ctx, timeSetting, stored); err != nil {
			return before, err
		}
		adopted = append(adopted, r.Type+" "+before.Name+" → "+r.Value)
	}
	after := s.syncTimeDNS(ctx, true)
	after.Changed = append(adopted, after.Changed...)
	return after, s.recordTimeDNS(ctx, after)
}

// forgetTimeDNS deletes Core's remembered records, only those still marked as Core's. What does not work
// stays remembered for the next run.
func (s *Service) forgetTimeDNS(ctx context.Context, dns *apps.Client, stored *timeRecords, out *TimeDNS) {
	if len(stored.IDs) > 0 {
		if dns == nil {
			return
		}
		named, legacy, err := recordsOf(ctx, dns, stored.Name)
		if err != nil || legacy {
			return
		}
		for _, r := range named {
			if r.ManagedBy != "core" || stored.IDs[r.Type] != r.ID {
				continue
			}
			if deleteTimeRecord(ctx, dns, r.ID) != nil {
				return
			}
			out.Changed = append(out.Changed, r.Type+" "+stored.Name+" entfernt")
		}
	} else if stored.Name == "" {
		return
	}
	empty := timeRecords{IDs: map[string]int64{}}
	if s.store.PutSetting(ctx, timeSetting, empty) == nil {
		*stored = empty
	}
}

func deleteTimeRecord(ctx context.Context, dns *apps.Client, id int64) error {
	res, err := dns.Delete(ctx, recordPath(id))
	if err == nil && res.Status == http.StatusNotFound {
		return nil
	}
	_, err = ok(res, err)
	return err
}

// oursOf finds Core's record among those of one type: the remembered one, or the only one with Core's
// mark when its id was lost.
func oursOf(same []dnsRecord, id int64) *dnsRecord {
	var marked []*dnsRecord
	for i := range same {
		if same[i].ManagedBy == "core" {
			if id != 0 && same[i].ID == id {
				return &same[i]
			}
			marked = append(marked, &same[i])
		}
	}
	if id == 0 && len(marked) == 1 {
		return marked[0]
	}
	return nil
}

func timeRecordBody(name, kind, value string, existing *dnsRecord) map[string]any {
	body := map[string]any{"name": name, "type": kind, "value": value, "ttl": 300, "ptr": false, "enabled": true, "managed_by": "core"}
	if existing != nil {
		body["ttl"], body["ptr"], body["enabled"] = existing.TTL, existing.PTR, existing.Enabled
	}
	return body
}

// Notice is the result for the user who pressed a button.
func (r TimeDNS) Notice() (success bool, text string) {
	changed := ""
	if len(r.Changed) > 0 {
		changed = "In PK95 DNS geändert: " + strings.Join(r.Changed, ", ") + "."
	}
	switch r.State {
	case TimeOK:
		return true, cmp.Or(changed, "Die DNS-Einträge für "+r.Name+" sind aktuell.")
	case TimeConflict:
		return false, strings.TrimSpace(fmt.Sprintf("%s %s hat in PK95 DNS einen Eintrag, den Core nicht angelegt hat. Core lässt ihn unverändert.", changed, r.Name))
	case TimeOff:
		return false, "Lokale DNS-Einträge sind unter Automatik ausgeschaltet."
	case TimeNoDNS, TimeDNSStopped:
		return false, "PK95 DNS läuft gerade nicht."
	case TimeNoName:
		return false, "PK95 Time hat keinen DNS-Namen oder keine Adresse."
	case TimeNotRunning:
		return false, "PK95 Time läuft gerade nicht."
	}
	return false, cmp.Or(r.Message, "Der Abgleich mit PK95 DNS ist fehlgeschlagen.")
}

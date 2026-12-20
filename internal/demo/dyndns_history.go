package demo

import (
	"cmp"
	"slices"
	"strconv"
)

// dynEvent is a line of the history.
type dynEvent struct {
	ID         int    `json:"id"`
	At         int64  `json:"at"`
	Kind       string `json:"kind"`
	EntryID    int    `json:"entry_id"`
	Hostname   string `json:"hostname"`
	Provider   string `json:"provider"`
	Family     string `json:"family"`
	OldIP      string `json:"old_ip"`
	NewIP      string `json:"new_ip"`
	Trigger    string `json:"trigger"`
	Result     string `json:"result"`
	Code       string `json:"code"`
	Message    string `json:"message"`
	DurationMS int    `json:"duration_ms"`

	ago int // seconds before now
}

// dynOutcome is how an update ended.
type dynOutcome struct{ result, code, message string }

var dynGood = dynOutcome{"ok", "good", "Aktualisiert."}

func (d dyndns) historyPage(r *Request) M {
	limit := max(1, min(200, dnsInt(dnsParam(r, "limit", "50"))))
	before := dnsInt(dnsParam(r, "before", "0"))
	entry, kind, result := dnsParam(r, "entry_id", ""), dnsParam(r, "kind", ""), dnsParam(r, "result", "")
	items := []dynEvent{}
	for _, h := range d.history(r) {
		if (before <= 0 || h.ID < before) && (entry == "" || h.EntryID == dnsInt(entry)) &&
			(kind == "" || h.Kind == kind) && (result == "" || h.Result == result) {
			items = append(items, h)
		}
	}
	page := items[:min(limit, len(items))]
	next := 0
	if len(items) > limit {
		next = page[len(page)-1].ID
	}
	return M{"items": page, "next_before": next}
}

// lastChange is when the IPv4 address last changed.
func (dyndns) lastChange(r *Request, history []dynEvent) int64 {
	for _, h := range history {
		if h.Kind == "ip_change" && h.Family == "ipv4" {
			return h.At
		}
	}
	return dynMS(r, dynInstalled)
}

// history is everything since the installation: the first detection, the first update of every name, then
// a new IPv4 address from the provider every 3 to 5 days (each followed by the updates of the active
// names), one outage at deSEC with its retry, one update by hand and a night the FRITZ!Box did not answer.
// Ids rise with time; newest first.
func (dyndns) history(r *Request) []dynEvent {
	rng := newRandom("dyndns.history")
	var events []dynEvent
	item := func(ago int, kind string) dynEvent {
		return dynEvent{ago: ago, Kind: kind, Family: "ipv4", Result: "ok"}
	}
	update := func(ago, id int, old, new, trigger string, outcome dynOutcome) dynEvent {
		e, _ := dynEntryOf(id)
		account, _ := dynAccountOf(e.account)
		u := item(ago, "update")
		u.EntryID, u.Hostname, u.Provider, u.Family = id, e.host, account.provider, e.version
		u.OldIP, u.NewIP, u.Trigger = old, new, trigger
		u.Result, u.Code, u.Message = outcome.result, outcome.code, outcome.message
		u.DurationMS = rng.Int(160, 920)
		return u
	}

	// the IPv4 addresses the line had, oldest first, ending with today's
	var changes []int
	for ago := 20*3600 + 740; ago < dynInstalled-2*86400; ago += rng.Int(3*86400, 5*86400) + rng.Int(-5400, 5400) {
		changes = append(changes, ago)
	}
	ips := []string{dynIPv4}
	for len(ips) <= len(changes) {
		if ip := "198.51.100." + strconv.Itoa(rng.Int(2, 250)); !slices.Contains(ips, ip) {
			ips = append(ips, ip)
		}
	}
	first := ips[len(ips)-1]

	// installation: first detection and the first update of every name
	detected := func(ago int, family, ip string) {
		e := item(ago, "ip_change")
		e.Family, e.NewIP, e.Message = family, ip, "Erstmals erkannt."
		events = append(events, e)
	}
	detected(dynInstalled, "ipv4", first)
	detected(dynInstalled-1, "ipv6_prefix", dynPrefix64)
	detected(dynInstalled-2, "ipv6", dynIPv6)
	for _, e := range dynEntries {
		events = append(events, update(dynInstalled-3600-e.id*240-9, e.id, "", first, "change", dynGood))
	}

	for i, ago := range changes {
		old, now := ips[i+1], ips[i]
		e := item(ago, "ip_change")
		e.OldIP, e.NewIP, e.Message = old, now, "Neue IPv4-Adresse."
		events = append(events, e)
		// the DuckDNS name took part until it was switched off
		n := 0
		for _, entry := range dynEntries {
			if !entry.enabled && ago <= dynDisabledAgo {
				continue
			}
			at := ago - 2 - n*2
			n++
			if i == 3 && entry.id == 5 {
				// deSEC had a short outage: error, then the retry two minutes later
				events = append(events, update(at, entry.id, old, now, "change", dynOutcome{"error", "http_502", "Störung beim Anbieter (HTTP 502)."}))
				events = append(events, update(at-124, entry.id, old, now, "retry", dynGood))
				continue
			}
			events = append(events, update(at, entry.id, old, now, "change", dynGood))
		}
	}

	// an update by hand after the NAS got a new network card, a night without detection
	events = append(events, update(46*3600+1260, 3, "", ips[1], "manual",
		dynOutcome{"ok", "nochg", "Unverändert (der Anbieter hatte die Adresse schon)."}))
	if len(changes) > 4 {
		e := item(changes[4]+9*3600, "detect_failed")
		e.Result, e.Message = "error", "Keine Quelle hat eine IPv4-Adresse geliefert. Nächster Versuch bei der nächsten Prüfung."
		events = append(events, e)
	}

	slices.SortStableFunc(events, func(a, b dynEvent) int { return cmp.Compare(b.ago, a.ago) })
	for n := range events {
		events[n].ID, events[n].At = 1201+n, dynMS(r, events[n].ago)
	}
	slices.Reverse(events)
	return events
}

package demo

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"

	"pk95core/internal/format"
)

// ---- lists ---------------------------------------------------------------------------------------

func dnsListOf(id int) dnsList {
	if i := slices.IndexFunc(dnsLists, func(l dnsList) bool { return l.id == id }); i >= 0 {
		return dnsLists[i]
	}
	return dnsList{id: id, name: "Liste", url: "https://example.org/list.txt", kind: "block", enabled: true}
}

// dnsListRow is a list as the app answers it, with fields of a request laid over it.
func dnsListRow(r *Request, id int, override M) M {
	l := dnsListOf(id)
	var updated int64
	if l.minutesAgo > 0 {
		updated = dnsMS(r, l.minutesAgo*60)
	}
	row := M{"id": id, "name": l.name, "url": l.url, "kind": l.kind, "enabled": l.enabled, "rule_count": l.rules,
		"updated_at": updated, "last_error": "", "updating": false}
	maps.Copy(row, override)
	return row
}

func (dns) lists(r *Request) L {
	rows := slices.Clone(dnsLists)
	slices.SortFunc(rows, func(a, b dnsList) int {
		return cmp.Or(strings.Compare(a.kind, b.kind), strings.Compare(dnsLower(a.name), dnsLower(b.name)))
	})
	out := L{}
	for _, l := range rows {
		out = append(out, dnsListRow(r, l.id, nil))
	}
	return out
}

// ---- zones and records ------------------------------------------------------------------------------

func (d dns) zone(r *Request) M {
	records := 0
	for _, rec := range dnsAllRecords(r) {
		if rec["zone_id"] == 1 {
			records++
		}
	}
	return M{"id": 1, "name": "muster.internal", "ttl": 300, "primary_ns": "ns.muster.internal", "enabled": true,
		"serial": dnsSerial(r, 2), "created_at": dnsMS(r, 86400*58), "record_count": records}
}

// dnsSerial is the serial of the zone, YYYYMMDDnn of some days ago.
func dnsSerial(r *Request, daysAgo int) int {
	day := r.Now.AddDate(0, 0, -daysAgo)
	return day.Year()*1_000_000 + int(day.Month())*10_000 + day.Day()*100 + 3
}

// dnsZoneOf is the id of the zone a name belongs to, 0 for none.
func dnsZoneOf(name string) int {
	if name = dnsLower(name); name == "muster.internal" || strings.HasSuffix(name, ".muster.internal") {
		return 1
	}
	return 0
}

func dnsAllRecords(r *Request) []M {
	out := make([]M, 0, len(dnsRecords))
	for _, rec := range dnsRecords {
		ttl := cmp.Or(rec.ttl, 300)
		out = append(out, M{"id": rec.id, "zone_id": dnsZoneOf(rec.name), "name": rec.name, "type": rec.typ, "value": rec.value, "ttl": ttl,
			"priority": 0, "weight": 0, "port": rec.port, "ptr": rec.ptr, "enabled": !rec.off, "managed_by": dnsManager(rec.core),
			"created_at": dnsMS(r, 86400*rec.days)})
	}
	return out
}

func dnsManager(core bool) string {
	if core {
		return "core"
	}
	return ""
}

func (dns) records(r *Request) L {
	zone, hasZone := r.Query["zone_id"]
	kind, name := dnsParam(r, "type", ""), dnsParam(r, "name", "")
	q := dnsLower(dnsTrim(dnsParam(r, "q", "")))
	var rows []M
	for _, rec := range dnsAllRecords(r) {
		value := rec["value"].(string)
		if (!hasZone || zone[len(zone)-1] == "" || rec["zone_id"] == dnsInt(zone[len(zone)-1])) &&
			(kind == "" || rec["type"] == kind) && (name == "" || rec["name"] == dnsLower(name)) &&
			(q == "" || strings.Contains(rec["name"].(string), q) || strings.Contains(dnsLower(value), q)) {
			rows = append(rows, rec)
		}
	}
	slices.SortFunc(rows, func(a, b M) int {
		return cmp.Or(strings.Compare(a["name"].(string), b["name"].(string)), strings.Compare(a["type"].(string), b["type"].(string)),
			cmp.Compare(a["priority"].(int), b["priority"].(int)), strings.Compare(a["value"].(string), b["value"].(string)))
	})
	out := L{}
	for _, rec := range rows {
		out = append(out, rec)
	}
	return out
}

// ---- services, clients -------------------------------------------------------------------------------

func dnsServicesAnswer(blocked any) M {
	services := L{}
	for _, s := range dnsServices {
		services = append(services, M{"id": s.id, "name": s.name, "group": s.group})
	}
	return M{"services": services, "blocked": blocked}
}

// dnsClientName is the name of the configured client, else the reverse-DNS name, else "".
func dnsClientName(ip string) string {
	for _, c := range dnsClients {
		if slices.Contains(c.ids, ip) {
			return c.name
		}
	}
	if i := slices.IndexFunc(dnsDevices, func(dev dnsDevice) bool { return dev.ip == ip }); i >= 0 {
		return dnsDevices[i].host
	}
	return ""
}

func (dns) clients(r *Request) L {
	out := L{}
	for _, c := range dnsClients {
		services := c.services
		if services == nil {
			services = []string{}
		}
		out = append(out, M{"id": c.id, "name": c.name, "ids": c.ids,
			"use_global_settings": !c.own, "filtering_enabled": c.filter,
			"safesearch":          M{"enabled": c.safe, "google": true, "bing": true, "duckduckgo": true, "youtube": true, "yandex": true, "pixabay": true},
			"use_global_services": c.services == nil, "blocked_services": services, "created_at": dnsMS(r, 86400*c.daysAgo)})
	}
	return out
}

// recent are the clients of the last 24 hours, most queries first.
func (d dns) recent(r *Request) L {
	q, b, _ := d.sums(r, 24)
	var rows []M
	officeEnd := dnsLastOffice(r)
	for _, c := range d.clientCounts(24, q, b) {
		dev := dnsDevices[slices.IndexFunc(dnsDevices, func(dev dnsDevice) bool { return dev.ip == c.IP })]
		rng := newRandom("dns.seen." + c.IP)
		var seen int64
		switch {
		case c.IP == dnsPrinter:
			seen = dnsMS(r, dnsPrinterDown)
		case dev.kind == 'c':
			seen = officeEnd - int64(rng.Int(0, 1500))*1000
		case dev.kind == 'm':
			seen = dnsMS(r, rng.Int(30, 2400))
		default:
			seen = dnsMS(r, rng.Int(1, 45))
		}
		clientID, clientName := 0, ""
		for _, cl := range dnsClients {
			if slices.Contains(cl.ids, c.IP) {
				clientID, clientName = cl.id, cl.name
				break
			}
		}
		queries, blocked := c.Count, c.Blocked
		if c.IP == dnsPrinter {
			queries, blocked = min(c.Count, 38), 1
		}
		rows = append(rows, M{"ip": c.IP, "hostname": dev.host, "client_id": clientID, "name": clientName, "queries": queries,
			"blocked": blocked, "last_seen": seen})
	}
	slices.SortStableFunc(rows, func(a, b M) int { return cmp.Compare(b["queries"].(int), a["queries"].(int)) })
	out := L{}
	for _, row := range rows {
		out = append(out, row)
	}
	return out
}

// dnsLastOffice is now during office hours, else the end of the last office day (ms).
func dnsLastOffice(r *Request) int64 {
	t := r.Now.In(format.Zone)
	for i := 0; i < 24*8; i++ {
		if dnsWeekdayOf(t) <= 5 && t.Hour() >= 7 && t.Hour() < 18 {
			if i == 0 {
				return r.Now.UnixMilli()
			}
			return time.Date(t.Year(), t.Month(), t.Day(), 17, 59, 0, 0, format.Zone).UnixMilli()
		}
		t = t.Add(-time.Hour)
	}
	return r.Now.UnixMilli()
}

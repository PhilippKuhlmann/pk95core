package demo

import (
	"math"
	"strconv"
)

// The outage of Paperless, in seconds before now: four minutes, about six hours ago.
const (
	proxyOutageStart = 6*3600 + 4*60
	proxyOutageEnd   = 6 * 3600
)

func proxySecurity(now int64) M {
	ban := func(ip, country, reason string, strikes int, detail, host string, minutesAgo int64) M {
		created := now - minutesAgo*60_000
		expires := int64(0) // never: banned by hand
		if reason != "manual" {
			expires = created + map[int]int64{1: 1, 2: 7, 3: 30}[strikes]*3_600_000
		}
		return M{"ip": ip, "country": country, "reason": reason, "strikes": strikes, "detail": detail, "host": host,
			"created_at": created, "expires_at": expires}
	}
	bans := L{
		ban("198.51.100.230", "DE", "repeat", 1, "30× /api/token/ in 52 s", "paperless.muster.example", 12),
		ban("192.0.2.41", "IN", "waf", 1, "12 Blocks der Web-Firewall", "git.muster.example", 21),
		ban("203.0.113.77", "NL", "auth", 1, "24 fehlgeschlagene Anmeldungen", "vault.muster.example", 38),
		ban("192.0.2.188", "US", "scan", 2, "/.env", "nextcloud.muster.example", 130),
		ban("203.0.113.9", "VN", "not_found", 2, "41 verschiedene Pfade mit 404", "wiki.muster.example", 300),
		ban("203.0.113.212", "BR", "unknown_hosts", 3, "dev.muster.example, staging.muster.example, mail.muster.example", "", 660),
		ban("203.0.113.150", "SG", "scan", 3, "/wp-login.php", "status.muster.example", 1200),
		ban("192.0.2.99", "US", "manual", 1, "Von Hand gesperrt: wiederholte Spam-Anfragen", "", 12*1440),
	}
	return M{
		"mode": "block", "blocked": L{"CN", "KP", "IR", "RU"}, "allowed": L{}, "queued": false, "running": "",
		"firewall": M{"mode": "block", "countries": L{"CN", "KP", "IR", "RU"}, "networks": 9843, "applied_at": now - 2*proxyDay - 5_400_000,
			"dropped": 184_233 + now/60_000%500},
		"guard": M{"enabled": true, "window_minutes": 10, "scan_hits": 3, "not_found": 30, "auth_fails": 10, "unknown_hosts": 5,
			"repeat_hits": 30, "waf_blocks": 10, "ban_hours": 1, "exempt": L{proxyPublicIP, "192.0.2.77"}, "notify": true},
		"bans": bans, "bans_total": len(bans),
		"ban_status":         M{"applied_at": now - 12*60_000, "dropped": 4127},
		"hide_server":        true,
		"blocklist_networks": 61_646,
	}
}

func proxyBlocklists(now int64) M {
	fetched := now - 17*60_000
	list := func(id, name, description string, count int, extra M) M {
		m := M{"id": id, "name": name, "description": description, "urls": L{}, "enabled": false, "count": count, "fetched_at": int64(0)}
		if count > 0 {
			m["fetched_at"] = fetched
		}
		for k, v := range extra {
			m[k] = v
		}
		return m
	}
	included := M{"included_by": "Gesamtliste"}
	return M{
		"lists": L{
			list("all", "Gesamtliste", "Spamhaus DROP, FireHOL, blocklist.de, DShield und Botnetze zusammen. Ohne Tor, Cloud-Netze und KI-Bots.", 61_234,
				M{"recommended": true, "enabled": true}),
			list("spamhaus", "Spamhaus DROP", "Netze, die vollständig von Kriminellen kontrolliert werden.", 1_412, included),
			list("firehol", "FireHOL", "FireHOL Level 1, eine Sammlung von Netzen mit sehr wenigen Fehlalarmen.", 4_486, included),
			list("blocklistde", "blocklist.de", "Adressen, die andere Server in den letzten Tagen wegen Angriffen gemeldet haben. Trifft selten auch befallene Privatanschlüsse.", 54_917, included),
			list("dshield", "DShield", "Die Netze, aus denen gerade am meisten gescannt wird.", 20, included),
			list("botnets", "Botnetze", "Steuerserver von Botnetzen, vom Feodo Tracker (abuse.ch).", 399, included),
			list("tor", "Tor", "Alle Tor-Ausgangsknoten.", 0, M{"warning": "Sperrt auch alle harmlosen Tor-Nutzer."}),
			list("cloud", "Cloud-Netze", "AWS, Google Cloud, Oracle Cloud und DigitalOcean. Andere Anbieter, etwa Azure oder Hetzner, sind nicht dabei.", 0,
				M{"warning": "Sperrt auch nützliche Dienste aus diesen Netzen, etwa externes Monitoring, Webhooks und VPNs. Solche Adressen gehören unter „Nie sperren“."}),
			list("aibots", "KI-Bots", "OpenAI und Perplexity. Anbieter, die keine Adressen veröffentlichen, erkennt diese Liste nicht.", 412, M{"enabled": true}),
		},
		"status": M{"networks": 61_646, "dropped": 23_871 + now/120_000%300, "applied_at": fetched},
	}
}

// proxyHealth is the reachability of the hosts: a timeline of the last day in half-hour buckets and the
// status changes.
func proxyHealth(now int64) M {
	const bucket = 1_800_000
	to := (now/bucket + 1) * bucket
	outageFrom, outageTo := now-proxyOutageStart*1000, now-proxyOutageEnd*1000
	hosts := L{}
	for _, h := range proxyHosts {
		if h.kind != "proxy" {
			continue
		}
		enabled := h.enabled()
		timeline := L{}
		for ts := to - proxyDay; ts < to; ts += bucket {
			total := 0
			if enabled {
				total = int(math.Min(30, math.Max(0, float64(now-ts)/60_000)))
			}
			failed := 0
			if h.id == 5 && ts < outageTo && ts+bucket > outageFrom {
				failed = 4
			}
			timeline = append(timeline, M{"ts": ts, "ok": max(0, total-failed), "total": total})
		}
		since, status := now-int64(h.created-1)*proxyDay, 0
		if h.id == 5 {
			since = outageTo
		}
		var avg, up24, up7, up30 any
		latency := 0.0
		if enabled {
			status = 200
			base := float64(h.latency)
			latency = base + float64(float64(proxyHash01("lat"+strconv.Itoa(h.id)+strconv.FormatInt(now/60_000, 10))*base)*0.4)
			avg = base * 1.1
			up24, up7, up30 = 100.0, 100.0, 100.0
			switch h.id {
			case 5:
				up24, up7, up30 = 99.72, 99.96, 99.99
			case 3:
				up7, up30 = 99.88, 99.97
			case 7:
				up30 = 99.91
			case 1:
				up30 = 99.98
			}
		}
		hosts = append(hosts, M{
			"host_id": h.id, "domains": h.domains, "target": h.scheme + "://" + h.upstream + ":" + strconv.Itoa(h.port), "enabled": enabled,
			"maintenance": false, "known": enabled, "up": enabled, "since": since, "fails": 0, "last_ts": now - 1000*int64(7+h.id*4),
			"status": status, "latency_ms": latency, "error": "", "uptime_24h": up24, "uptime_7d": up7, "uptime_30d": up30, "avg_ms": avg, "timeline": timeline,
		})
	}
	event := func(id, hostID int, ago int64, up bool, detail string) M {
		return M{"id": id, "host_id": hostID, "domain": proxyHosts[hostID-1].domains[0], "ts": now - ago, "up": up, "detail": detail}
	}
	return M{"now": now, "hosts": hosts, "events": L{
		event(18, 5, proxyOutageEnd*1000, true, "HTTP 200"),
		event(17, 5, proxyOutageStart*1000, false, "Verbindung abgelehnt"),
		event(16, 3, 4*proxyDay+7_200_000, true, "HTTP 200"),
		event(15, 3, 4*proxyDay+7_920_000, false, "Zeitüberschreitung nach 5 s"),
		event(14, 7, 9*proxyDay+3_600_000, true, "HTTP 200"),
		event(13, 7, 9*proxyDay+5_880_000, false, "Verbindung abgelehnt"),
		event(12, 1, 23*proxyDay+1_800_000, true, "HTTP 200"),
		event(11, 1, 23*proxyDay+2_520_000, false, "HTTP 503"),
	}}
}

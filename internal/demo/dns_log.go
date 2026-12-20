package demo

import (
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

const (
	// the first query log id is at this moment (ms), every entry is dnsGap later than the one before
	dnsEpoch = 1_700_000_000_000
	dnsGap   = 850

	// how many log ids a filtered page may look through
	dnsScan = 9000
)

// dnsEntry is one query of the log; the same id is always the same query.
type dnsEntry struct {
	ID         int     `json:"id"`
	TS         int64   `json:"ts"`
	ClientIP   string  `json:"client_ip"`
	ClientName string  `json:"client_name"`
	Name       string  `json:"name"`
	QType      string  `json:"qtype"`
	Status     string  `json:"status"`
	Reason     string  `json:"reason"`
	Rule       string  `json:"rule"`
	ListID     int     `json:"list_id"`
	ListName   string  `json:"list_name"`
	Service    string  `json:"service"`
	Upstream   string  `json:"upstream"`
	RCode      string  `json:"rcode"`
	Answer     string  `json:"answer"`
	ElapsedMS  float64 `json:"elapsed_ms"`
	Cached     bool    `json:"cached"`
	Country    string  `json:"country"`
}

func (d dns) querylog(r *Request) any {
	limit := max(1, min(500, dnsInt(dnsParam(r, "limit", "50"))))
	head := int((r.Now.UnixMilli() - dnsEpoch - dnsGap) / dnsGap)
	start := head
	if before := dnsInt(dnsParam(r, "before", "0")); before > 0 {
		start = min(head, before-1)
	}
	search := dnsLower(dnsTrim(dnsParam(r, "search", "")))
	client := dnsTrim(dnsParam(r, "client", ""))
	var statuses []string
	switch dnsParam(r, "status", "all") {
	case "blocked":
		statuses = []string{"blocked", "blocked_service", "blocked_country"}
	case "country":
		statuses = []string{"blocked_country"}
	case "allowed":
		statuses = []string{"ok", "allowed"}
	case "rewritten":
		statuses = []string{"rewrite", "safesearch"}
	case "failed":
		statuses = []string{"error", "refused"}
	}
	filtered := search != "" || client != "" || statuses != nil

	items := []dnsEntry{}
	scanned := 0
	for id := start; len(items) < limit && id > 0 && (scanned < dnsScan || !filtered); id, scanned = id-1, scanned+1 {
		e := d.entry(r, id)
		if strings.Contains(e.Name, search) && (client == "" || client == e.ClientIP || client == e.ClientName) &&
			(statuses == nil || slices.Contains(statuses, e.Status)) {
			items = append(items, e)
		}
	}
	next := 0
	if len(items) == limit && (scanned < dnsScan || !filtered) {
		next = items[len(items)-1].ID
	}
	return M{"items": items, "next_before": next}
}

// pick returns the index of one of the weights, chosen with its weight.
func dnsPick(r *random, weights []float64) int {
	total := 0.0
	for _, w := range weights {
		total += w
	}
	x := r.Float(0, total)
	for i, w := range weights {
		if x -= w; x < 0 {
			return i
		}
	}
	return len(weights) - 1
}

func (d dns) entry(r *Request, id int) dnsEntry {
	rng := newRandom("dns.q." + strconv.Itoa(id))
	ts := dnsEpoch + int64(id)*dnsGap + int64(rng.Int(0, dnsGap-200))
	local := dnsLocal(ts)
	office := dnsWeekdayOf(local) <= 5 && local.Hour() >= 7 && local.Hour() < 18
	// drucker-eg is down (Uptime): silent for the last hours
	down := ts > dnsMS(r, dnsPrinterDown)
	weights := make([]float64, len(dnsDevices))
	for i, dev := range dnsDevices {
		weights[i] = dev.share
		switch {
		case dev.ip == dnsPrinter && down:
			weights[i] = 0
		case dev.kind == 'c' && !office:
			weights[i] *= 0.03
		case dev.kind == 'm' && !office:
			weights[i] *= 0.4
		}
	}
	dev := dnsDevices[dnsPick(rng, weights)]
	e := dnsEntry{ID: id, TS: ts, ClientIP: dev.ip, ClientName: dnsClientName(dev.ip), QType: "A", Status: "ok", RCode: "NOERROR"}
	e.ElapsedMS = dnsRound(rng.Float(0.04, 0.25), 2)
	special, roll := rng.Float(0, 1), rng.Float(0, 1)
	filtering := dev.ip != "192.168.10.2" && dev.ip != "192.168.10.3"

	if special < 0.0025 && dev.kind != 's' {
		e.Name, e.QType, e.Status, e.Reason, e.RCode = "muster.example", "ANY", "refused", "any", "NOTIMP"
		return e
	}
	if special < 0.0065 && filtering && (dev.kind == 'c' || dev.kind == 'm') {
		c := dnsCountryBlocked[rng.Int(0, len(dnsCountryBlocked)-1)]
		e.Name, e.Status, e.Reason, e.Answer, e.Country = c.name, "blocked_country", "country", "0.0.0.0", c.country
		return e
	}
	if roll < dev.blockRate && filtering {
		var pool []dnsBlockedName
		var weights []float64
		for _, n := range dnsBlocked {
			if strings.IndexByte(n.kinds, dev.kind) >= 0 {
				pool, weights = append(pool, n), append(weights, float64(n.weight))
			}
		}
		n := pool[dnsPick(rng, weights)]
		e.Name, e.Rule, e.Answer = n.name, n.rule, "0.0.0.0"
		if dev.kind == 'm' && rng.Float(0, 1) < 0.3 {
			e.QType, e.Answer = "AAAA", "::"
		}
		if rng.Float(0, 1) < 0.7 {
			e.Country = n.country
		}
		switch n.kind {
		case "service":
			e.Status, e.Reason, e.Service = "blocked_service", "service", n.service
		case "custom":
			e.Status, e.Reason = "blocked", "custom"
		default:
			e.Status, e.Reason, e.ListID, e.ListName = "blocked", "list", n.list, dnsListOf(n.list).name
		}
		return e
	}

	var pool []dnsAnswered
	var poolWeights []float64
	for _, a := range dnsAllowed {
		if strings.IndexByte(a.kinds, dev.kind) >= 0 {
			pool, poolWeights = append(pool, a), append(poolWeights, float64(a.weight))
		}
	}
	a := pool[dnsPick(rng, poolWeights)]
	e.Name = a.name
	qtypeRoll, cachedRoll := rng.Float(0, 1), rng.Float(0, 1)
	upstream := dnsCloud
	if rng.Float(0, 1) < 0.58 {
		upstream = dnsQuad9
	}
	ms := dnsRound(rng.Float(6.5, 46), 1)

	switch {
	case a.via == "record" || a.via == "zone":
		e.Status, e.Reason, e.Answer = "rewrite", a.via, a.v4
		return e
	case a.via == "ad":
		if strings.HasPrefix(a.name, "_") {
			e.QType = "SRV"
		}
		e.Upstream, e.Answer, e.ElapsedMS = dnsADUp, a.v4, dnsRound(ms/14, 2)
		return e
	case dev.ip == "192.168.10.110" && (a.name == "www.google.com" || a.name == "www.youtube.com"):
		e.Status, e.Reason = "safesearch", "safesearch"
		e.Answer = "CNAME restrictmoderate.youtube.com, 216.239.38.119"
		if a.name == "www.google.com" {
			e.Answer = "CNAME forcesafesearch.google.com, 216.239.38.120"
		}
		return e
	}
	e.Answer, e.Country = a.v4, a.country
	switch {
	case a.v6 != "" && qtypeRoll < 0.3:
		e.QType, e.Answer = "AAAA", a.v6
	case dev.kind == 'm' && qtypeRoll < 0.42:
		e.QType, e.Answer, e.Country = "HTTPS", `HTTPS 1 . alpn="h3,h2"`, ""
	}
	if a.via == "allow" {
		e.Status, e.Reason, e.ListID, e.ListName, e.Rule = "allowed", "list", 6, dnsListOf(6).name, "@@||"+a.name+"^"
	}
	if cachedRoll < 0.58 {
		e.Cached = true
	} else {
		e.Upstream, e.ElapsedMS = upstream, ms
	}
	return e
}

// ---- rules and check ---------------------------------------------------------------------------------

var dnsNewline = regexp.MustCompile(`\r\n|[\n\r\f\v]`)

func dnsRulesAnswer(text string) M {
	count := 0
	for _, line := range dnsNewline.Split(text, -1) {
		if line = dnsTrim(line); line != "" && !strings.HasPrefix(line, "!") && !strings.HasPrefix(line, "#") {
			count++
		}
	}
	return M{"text": text, "rule_count": count, "invalid": L{}}
}

// dnsQuick is the rules after a quick action (POST /api/rules/quick).
func dnsQuick(domain, action string) string {
	domain = dnsLower(dnsTrim(domain))
	lines := slices.DeleteFunc(dnsNewline.Split(dnsRules, -1), func(line string) bool {
		line = dnsTrim(line)
		return line == "||"+domain+"^" || line == "@@||"+domain+"^"
	})
	switch action {
	case "block":
		lines = append(lines, "||"+domain+"^")
	case "allow":
		lines = append(lines, "@@||"+domain+"^")
	}
	return strings.Join(lines, "\n")
}

var (
	dnsDomain = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)+$`)
	dnsDomRul = regexp.MustCompile(`^\|\|([^^]+)\^$`)
)

// check answers what the filter would do, from the names, rules and lists of the demo.
func (dns) check(r *Request) any {
	client := dnsParam(r, "client", "")
	name := dnsLower(strings.TrimRight(dnsTrim(dnsParam(r, "name", "")), "."))
	if !dnsDomain.MatchString(name) {
		return Answer{Status: http.StatusUnprocessableEntity, Body: M{"error": "Bitte Eingaben prüfen.", "fields": M{"name": "Ungültige Domain"}}}
	}
	qtype := dnsUpper(dnsParam(r, "type", "A"))
	if qtype == "" || qtype == "0" {
		qtype = "A"
	}
	out := M{"name": name, "type": qtype, "client_ip": client, "client_name": "", "status": "ok", "reason": "", "rule": "",
		"list_id": 0, "list_name": "", "service": "", "answer": ""}
	if client != "" {
		out["client_name"] = dnsClientName(client)
	}
	answer := func(fields M) M { return dnsUnion(fields, out) }
	under := func(rule string) bool {
		m := dnsDomRul.FindStringSubmatch(rule)
		return m != nil && (name == m[1] || strings.HasSuffix(name, "."+m[1]))
	}

	for _, rec := range dnsAllRecords(r) {
		if rec["enabled"] == true && rec["name"] == name {
			reason, value := "record", rec["value"].(string)
			if rec["zone_id"] != 0 {
				reason = "zone"
			}
			if rec["type"] != "A" {
				value = rec["type"].(string) + " " + value
			}
			return answer(M{"status": "rewrite", "reason": reason, "answer": value})
		}
	}
	for _, line := range dnsNewline.Split(dnsRules, -1) {
		line = dnsTrim(line)
		if strings.HasPrefix(line, "@@") && under(line[2:]) {
			return answer(M{"status": "allowed", "reason": "custom", "rule": line})
		}
		if strings.HasPrefix(line, "||") && !strings.Contains(line, "$") && under(line) {
			return answer(M{"status": "blocked", "reason": "custom", "rule": line, "answer": "0.0.0.0"})
		}
	}
	for _, n := range dnsBlocked {
		if name != n.name && !under(n.rule) {
			continue
		}
		hit := M{"status": "blocked", "reason": n.kind, "rule": n.rule, "answer": "0.0.0.0"}
		switch n.kind {
		case "service":
			hit["status"], hit["service"] = "blocked_service", n.service
		case "list":
			hit["reason"], hit["list_id"], hit["list_name"] = "list", n.list, dnsListOf(n.list).name
		}
		return answer(hit)
	}
	if name == "www.google.com" && client == "192.168.10.110" {
		return answer(M{"status": "safesearch", "reason": "safesearch", "answer": "CNAME forcesafesearch.google.com"})
	}
	return out
}

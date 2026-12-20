package automation

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"pk95core/internal/apps"
	"pk95core/internal/events"
)

// dnsRecord is a record of PK95 DNS. Core marks its own ones with managed_by "core".
type dnsRecord struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Type      string `json:"type"`
	Value     string `json:"value"`
	TTL       int    `json:"ttl"`
	PTR       bool   `json:"ptr"`
	Enabled   bool   `json:"enabled"`
	ManagedBy string `json:"managed_by"`
}

// recordsOf returns the records of a name; legacy says that this is PK95 DNS 1.0, which only knows
// /api/rewrites (domain → address).
func recordsOf(ctx context.Context, dns *apps.Client, name string) (list []dnsRecord, legacy bool, err error) {
	res, err := dns.Get(ctx, "/api/records", url.Values{"name": {name}})
	if err == nil && res.Status == http.StatusNotFound {
		return nil, true, nil
	}
	err = read(res, err, &list)
	return slices.DeleteFunc(list, func(r dnsRecord) bool { return !strings.EqualFold(r.Name, name) }), false, err
}

func recordPath(id int64) string { return "/api/records/" + strconv.FormatInt(id, 10) }

// SyncDNS catches up the local records of all links: it creates missing ones and moves Core's records to
// a changed LAN address, also those of PK95 Time. open are the domains that still have none.
func (s *Service) SyncDNS(ctx context.Context) (changed int, open []string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if changed, open, err = s.syncDNS(ctx); err != nil {
		return changed, open, err
	}
	time := s.syncTimeDNS(ctx, true)
	if time.Name != "" && (time.State == TimeConflict || time.State == TimeError) {
		open = append(open, time.Name)
	}
	return changed + len(time.Changed), open, s.recordTimeDNS(ctx, time)
}

func (s *Service) syncDNS(ctx context.Context) (changed int, open []string, err error) {
	links, err := s.links(ctx, `WHERE state != ? AND proxy_host_id IS NOT NULL AND domain != '' ORDER BY id`, Removed)
	if err != nil {
		return 0, nil, err
	}
	for _, l := range links {
		id, answer, message := l.RecordID, l.Answer, l.DNSMessage
		if err := s.ensureRecord(ctx, l); err != nil {
			return changed, open, err
		}
		if id != l.RecordID || answer != l.Answer || message != l.DNSMessage {
			if err := s.save(ctx, l); err != nil {
				return changed, open, err
			}
		}
		if l.RecordID != 0 && (id != l.RecordID || answer != l.Answer) {
			changed++
			s.record(ctx, l, "core.link.dns", events.Info, l.Name+": lokaler DNS-Eintrag "+l.Domain+" → "+l.Answer, "")
		}
		if l.DNSMessage != "" {
			open = append(open, l.Domain)
		}
	}
	return changed, open, nil
}

// ensureRecord creates the local record of a link or moves it to the current LAN address. What goes wrong
// in PK95 DNS stands in DNSMessage. The caller saves the link.
func (s *Service) ensureRecord(ctx context.Context, l *Link) error {
	on := false
	if err := s.store.Setting(ctx, "automation_dns", &on); err != nil || !on || l.Domain == "" || l.HostID == 0 {
		return err
	}
	dns, err := s.app(ctx, "dns", "")
	if err != nil {
		return err
	}
	if dns == nil {
		installed, err := s.installed(ctx, "dns")
		l.DNSMessage = "PK95 DNS ist nicht installiert: kein lokaler DNS-Eintrag. Installierst du DNS später, legt Core ihn an."
		if installed {
			l.DNSMessage = "PK95 DNS läuft gerade nicht: noch kein lokaler DNS-Eintrag. Core legt ihn an, sobald DNS wieder läuft."
		}
		return err
	}
	ip, err := s.LANAddress(ctx)
	if err != nil {
		return err
	}
	if ip == "" {
		l.DNSMessage = "Die LAN-IP des Proxy ist nicht bekannt: kein lokaler DNS-Eintrag. Trag sie unter Automatik ein."
		return nil
	}
	if l.RecordID != 0 && l.Answer == ip {
		l.DNSMessage = ""
		return nil
	}
	if err := writeRecord(ctx, dns, l, ip); err != nil {
		l.DNSMessage = "Lokaler DNS-Eintrag nicht angelegt: " + err.Error() + " Core versucht es erneut."
	}
	return nil
}

func writeRecord(ctx context.Context, dns *apps.Client, l *Link, ip string) error {
	named, legacy, err := recordsOf(ctx, dns, l.Domain)
	if err != nil {
		return err
	}
	if legacy {
		return writeRewrite(ctx, dns, l, ip)
	}
	body := map[string]any{"name": l.Domain, "type": "A", "value": ip, "ttl": 300, "enabled": true, "managed_by": "core"}
	if strings.Contains(ip, ":") {
		body["type"] = "AAAA"
	}
	if l.RecordID != 0 {
		if i := slices.IndexFunc(named, func(r dnsRecord) bool { return r.ID == l.RecordID }); i >= 0 && isCores(named[i], l) {
			if _, err := ok(dns.Put(ctx, recordPath(l.RecordID), body)); err != nil {
				return err
			}
			l.Answer, l.DNSMessage = ip, ""
			return nil
		}
		// deleted or renamed in PK95 DNS: created again below; or taken over there: left alone below
		l.RecordID = 0
	}
	// other types (TXT, MX) of the name do not compete with an address
	if i := slices.IndexFunc(named, func(r dnsRecord) bool { return slices.Contains([]string{"A", "AAAA", "CNAME"}, r.Type) }); i >= 0 {
		l.Answer, l.DNSMessage = "", fmt.Sprintf("Für %s gibt es in PK95 DNS schon einen Eintrag (%s → %s). Core lässt ihn unverändert.",
			l.Domain, named[i].Type, named[i].Value)
		return nil
	}
	var created dnsRecord
	res, err := dns.Post(ctx, "/api/records", body)
	if err := read(res, err, &created); err != nil {
		return err
	}
	l.RecordID, l.Answer, l.DNSMessage = created.ID, ip, ""
	return nil
}

// writeRewrite is writeRecord for PK95 DNS 1.0.
func writeRewrite(ctx context.Context, dns *apps.Client, l *Link, ip string) error {
	type rewrite struct {
		ID             int64
		Domain, Answer string
	}
	body := map[string]any{"domain": l.Domain, "answer": ip, "enabled": true}
	if l.RecordID != 0 {
		res, err := dns.Put(ctx, "/api/rewrites/"+strconv.FormatInt(l.RecordID, 10), body)
		if err != nil || res.Status != http.StatusNotFound {
			if _, err := ok(res, err); err != nil {
				return err
			}
			l.Answer, l.DNSMessage = ip, ""
			return nil
		}
		l.RecordID = 0
	}
	var list []rewrite
	res, err := dns.Get(ctx, "/api/rewrites", nil)
	if err := read(res, err, &list); err != nil {
		return err
	}
	for _, r := range list {
		if strings.EqualFold(r.Domain, l.Domain) {
			l.Answer, l.DNSMessage = "", fmt.Sprintf("Für %s gibt es in PK95 DNS schon einen lokalen Eintrag (→ %s). Core lässt ihn unverändert.",
				l.Domain, r.Answer)
			return nil
		}
	}
	var created rewrite
	res, err = dns.Post(ctx, "/api/rewrites", body)
	if err := read(res, err, &created); err != nil {
		return err
	}
	l.RecordID, l.Answer, l.DNSMessage = created.ID, ip, ""
	return nil
}

// deleteRecord removes Core's record and returns why it did not. A record that is gone needs nothing.
func deleteRecord(ctx context.Context, dns *apps.Client, l *Link) string {
	path := recordPath(l.RecordID)
	named, legacy, err := recordsOf(ctx, dns, l.Domain)
	if err != nil {
		return "DNS-Eintrag nicht gelöscht: " + err.Error()
	}
	if legacy {
		path = "/api/rewrites/" + strconv.FormatInt(l.RecordID, 10)
	} else {
		i := slices.IndexFunc(named, func(r dnsRecord) bool { return r.ID == l.RecordID })
		if i < 0 {
			return ""
		}
		if !isCores(named[i], l) {
			return "DNS-Eintrag " + l.Domain + " bleibt: Er wurde in PK95 DNS übernommen."
		}
	}
	res, err := dns.Delete(ctx, path)
	if err == nil && !res.OK() && res.Status != http.StatusNotFound {
		err = fmt.Errorf("HTTP %d.", res.Status)
	}
	if err != nil {
		return "DNS-Eintrag nicht gelöscht: " + err.Error()
	}
	return ""
}

// isCores says whether Core may change or remove the record of a link: it carries Core's mark, or it
// comes from PK95 DNS 1.0 (no mark) and still has the address Core wrote.
func isCores(r dnsRecord, l *Link) bool {
	return r.ManagedBy == "core" || r.ManagedBy == "" && l.Answer != "" && r.Value == l.Answer
}

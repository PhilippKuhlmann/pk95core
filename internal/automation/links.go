package automation

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"pk95core/internal/store"
)

// States of a link.
const (
	Active     = "active"
	PendingDNS = "pending_dns" // the host is switched off: the domain does not point here yet
	Failed     = "failed"
	Removed    = "removed"
)

// StateNames are the states for people.
var StateNames = map[string]string{Active: "Aktiv", PendingDNS: "Wartet auf DNS", Failed: "Fehlgeschlagen", Removed: "Entfernt"}

// Link is what Core created for one app: host, record and monitors.
type Link struct {
	ID         int64 // 0 = not stored yet
	Source     string
	SourceID   int64
	Name       string
	Hostname   string
	Domain     string
	Target     string // address of the app in the own network
	HostID     int64  // in PK95 Proxy, 0 = none
	Monitors   []string
	State      string
	Message    string
	Checked    time.Time
	Created    time.Time
	RecordID   int64  // in PK95 DNS, 0 = none
	Answer     string // address Core wrote into the record
	DNSMessage string // why there is no record
}

// PublicDomain is the domain when a host exists for it.
func (l *Link) PublicDomain() string {
	if l.HostID == 0 {
		return ""
	}
	return l.Domain
}

// Links returns the newest links, the removed ones last.
func (s *Service) Links(ctx context.Context) ([]*Link, error) {
	return s.links(ctx, `ORDER BY state = 'removed', created_at DESC, id DESC LIMIT 100`)
}

// StatusLink is the link of the public status pages, nil when they were never set up.
func (s *Service) StatusLink(ctx context.Context) (*Link, error) {
	l, err := s.link(ctx, statusPages, 1)
	if err != nil || l.ID == 0 {
		return nil, err
	}
	return l, nil
}

// DeploymentLinks returns the links of PK95 ProxApps by the id of the deployment, also removed ones.
func (s *Service) DeploymentLinks(ctx context.Context) (map[int64]*Link, error) {
	list, err := s.links(ctx, `WHERE source_app = ?`, proxApps)
	out := make(map[int64]*Link, len(list))
	for _, l := range list {
		out[l.SourceID] = l
	}
	return out, err
}

// Forget deletes the entry of a removed link.
func (s *Service) Forget(ctx context.Context, id int64) error {
	_, err := s.store.DB.ExecContext(ctx, `DELETE FROM app_links WHERE id = ? AND state = ?`, id, Removed)
	return err
}

// link returns the stored link of a source, or a new one that is not stored yet.
func (s *Service) link(ctx context.Context, source string, sourceID int64) (*Link, error) {
	found, err := s.links(ctx, `WHERE source_app = ? AND source_id = ?`, source, sourceID)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return &Link{Source: source, SourceID: sourceID}, nil
	}
	return found[0], nil
}

func (s *Service) links(ctx context.Context, where string, args ...any) ([]*Link, error) {
	rows, err := s.store.DB.QueryContext(ctx, `SELECT id, source_app, source_id, name, hostname, domain, target, coalesce(proxy_host_id, 0),
		coalesce(monitor_ids, '[]'), state, coalesce(message, ''), checked_at, created_at, coalesce(dns_record_id, 0), dns_answer,
		coalesce(dns_message, '') FROM app_links `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Link
	for rows.Next() {
		l := &Link{}
		var monitors string
		var checked, created store.Time
		if err := rows.Scan(&l.ID, &l.Source, &l.SourceID, &l.Name, &l.Hostname, &l.Domain, &l.Target, &l.HostID, &monitors, &l.State,
			&l.Message, &checked, &created, &l.RecordID, &l.Answer, &l.DNSMessage); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(monitors), &l.Monitors); err != nil {
			return nil, fmt.Errorf("Monitore von %s: %w", l.Name, err)
		}
		l.Checked, l.Created = checked.Time, created.Time
		out = append(out, l)
	}
	return out, rows.Err()
}

// save stores the link completely.
func (s *Service) save(ctx context.Context, l *Link) error {
	now := s.store.Now()
	if l.Created.IsZero() {
		l.Created = now
	}
	monitors, err := json.Marshal(append([]string{}, l.Monitors...))
	if err != nil {
		return err
	}
	return s.store.DB.QueryRowContext(ctx, `INSERT INTO app_links (source_app, source_id, name, hostname, domain, target, proxy_host_id,
			monitor_ids, state, message, checked_at, created_at, updated_at, dns_record_id, dns_answer, dns_message)
		VALUES (?, ?, ?, ?, ?, ?, nullif(?, 0), ?, ?, nullif(?, ''), ?, ?, ?, nullif(?, 0), ?, nullif(?, ''))
		ON CONFLICT (source_app, source_id) DO UPDATE SET name = excluded.name, hostname = excluded.hostname, domain = excluded.domain,
			target = excluded.target, proxy_host_id = excluded.proxy_host_id, monitor_ids = excluded.monitor_ids, state = excluded.state,
			message = excluded.message, checked_at = excluded.checked_at, created_at = excluded.created_at, updated_at = excluded.updated_at,
			dns_record_id = excluded.dns_record_id, dns_answer = excluded.dns_answer, dns_message = excluded.dns_message
		RETURNING id`, l.Source, l.SourceID, l.Name, l.Hostname, l.Domain, l.Target, l.HostID, string(monitors), l.State, l.Message,
		store.DBTime(l.Checked), store.DBTime(l.Created), store.DBTime(now), l.RecordID, l.Answer, l.DNSMessage).Scan(&l.ID)
}

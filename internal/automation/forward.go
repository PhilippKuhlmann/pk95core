package automation

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"pk95core/internal/apps"
	"pk95core/internal/events"
	"pk95core/internal/tasks"
)

// States of a Forward.
const (
	ForwardPresent = "present"
	ForwardOther   = "other" // a rule for the realm with another target, it stays
	ForwardMissing = "missing"
	ForwardNoDNS   = "no_dns"
	ForwardError   = "error"
)

// Forward is the rule in PK95 DNS that sends the realm of PK95 AD to Samba's DNS.
type Forward struct {
	State    string
	Upstream string // what it should be
	Current  string
	Error    string
}

// Forward looks for the rule, and adds it (add) when PK95 DNS has none for the realm.
func (s *Service) Forward(ctx context.Context, realm string, port int, add bool) (Forward, error) {
	f := Forward{State: ForwardNoDNS, Upstream: fmt.Sprintf("127.0.0.1:%d", port)}
	dns, err := s.app(ctx, "dns", "")
	if err != nil || dns == nil {
		return f, err
	}
	if err := forward(ctx, dns, realm, add, &f); err != nil {
		f.State, f.Error = ForwardError, err.Error()
	}
	return f, nil
}

func forward(ctx context.Context, dns *apps.Client, realm string, add bool, f *Forward) error {
	var settings struct{ Conditional []map[string]any }
	res, err := dns.Get(ctx, "/api/settings", nil)
	if err := read(res, err, &settings); err != nil {
		return err
	}
	for _, rule := range settings.Conditional {
		domain, _ := rule["domain"].(string)
		if sameDomain(domain, realm) {
			f.Current, _ = rule["upstream"].(string)
			if f.State = ForwardOther; f.Current == f.Upstream {
				f.State = ForwardPresent
			}
			return nil
		}
	}
	if f.State = ForwardMissing; !add {
		return nil
	}
	rules := append(settings.Conditional, map[string]any{"domain": realm, "upstream": f.Upstream})
	if _, err := ok(dns.Put(ctx, "/api/settings", map[string]any{"conditional": rules})); err != nil {
		return err
	}
	f.State, f.Current = ForwardPresent, f.Upstream
	return nil
}

// Rule is a conditional forwarding of PK95 DNS.
type Rule struct{ Domain, Upstream string }

// Is says that a rule of PK95 DNS is this one.
func (r *Rule) Is(domain, upstream string) bool {
	return r != nil && sameDomain(domain, r.Domain) && strings.TrimSpace(upstream) == r.Upstream
}

// ADRule is the rule Core keeps for the running PK95 AD, nil without one, before its setup or when it does
// not answer. It is remembered for a minute: a page of PK95 DNS asks for it each time it renders.
func (s *Service) ADRule(ctx context.Context) *Rule {
	ad, err := s.app(ctx, "ad", "")
	if err != nil || ad == nil {
		return nil
	}
	s.adRule.Lock()
	defer s.adRule.Unlock()
	if s.adRule.rule != nil && time.Since(s.adRule.at) < time.Minute {
		return s.adRule.rule
	}
	domain := struct {
		Realm string `json:"realm"`
		Port  int    `json:"dns_port"`
	}{Port: 5300}
	res, err := ad.Get(ctx, "/api/domain", nil)
	if read(res, err, &domain) != nil || strings.TrimSpace(domain.Realm) == "" {
		return nil
	}
	s.adRule.rule, s.adRule.at = &Rule{Domain: strings.ToLower(strings.TrimSpace(domain.Realm)), Upstream: fmt.Sprintf("127.0.0.1:%d", domain.Port)}, time.Now()
	return s.adRule.rule
}

func sameDomain(a, b string) bool {
	clean := func(v string) string { return strings.TrimRight(strings.TrimSpace(v), ".") }
	return strings.EqualFold(clean(a), clean(b))
}

// runForward follows a freshly set up domain. The app knows its realm and DNS port best; when it does not
// answer, the event and the usual port do.
func (s *Service) runForward(ctx context.Context, t tasks.Task) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var domain struct {
		Realm string `json:"realm"`
		Port  int    `json:"dns_port"`
	}
	err := t.Options(&domain)
	var ad *apps.Client
	if err == nil {
		domain.Port = 5300
		ad, err = s.app(ctx, t.App, "")
	}
	if err != nil {
		slog.Error("DNS-Weiterleitung nicht angelegt", "err", err)
		return
	}
	if ad != nil {
		if res, err := ad.Get(ctx, "/api/domain", nil); err == nil && res.OK() {
			res.JSON(&domain) // keeps what the answer does not name
		}
	}
	realm := strings.ToLower(strings.TrimSpace(domain.Realm))
	if realm == "" {
		return
	}
	f, err := s.Forward(ctx, realm, domain.Port, true)
	if err != nil {
		f.State, f.Error = ForwardError, err.Error()
	}
	if f.State == ForwardError {
		s.events.Record(ctx, events.Event{App: t.App, Type: "core.dns_forward.failed", Severity: events.Warning,
			Title: "DNS-Weiterleitung für " + realm + " nicht angelegt",
			Body: "PK95 Core konnte in PK95 DNS die Weiterleitung " + realm + " → " + f.Upstream + " nicht eintragen: " + f.Error +
				" Auf der Seite Domäne von PK95 AD lässt sie sich mit „Eintragen“ nachholen.",
			Data: map[string]any{"realm": realm, "upstream": f.Upstream}})
	}
}

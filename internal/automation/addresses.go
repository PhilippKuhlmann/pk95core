package automation

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The own address and the domains are looked up from the outside: the resolver at home would answer with
// the local records and say yes although nobody reaches the domain from the internet.
const (
	traceURL = "https://1.1.1.1/cdn-cgi/trace"
	dohURL   = "https://cloudflare-dns.com/dns-query"
)

var traceIP = regexp.MustCompile(`(?m)^ip=([0-9.]+)\r?$`)

func (s *Service) ask(ctx context.Context, address, accept string) ([]byte, bool) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, false
	}
	req.Header.Set("Accept", accept)
	res, err := s.http.Do(req)
	if err != nil {
		return nil, false
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return raw, err == nil && res.StatusCode/100 == 2
}

// PublicAddress is the public IPv4 of the internet connection: the setting, else what the outside sees
// (asked every ten minutes at most). "" = unknown.
func (s *Service) PublicAddress(ctx context.Context) (string, error) {
	fixed, err := s.fixedAddress(ctx)
	if err != nil || fixed != "" {
		return fixed, err
	}
	a := &s.address
	a.Lock()
	defer a.Unlock()
	now := s.store.Now()
	if a.public != "" && now.Sub(a.publicAt) < 10*time.Minute {
		return a.public, nil
	}
	a.public = ""
	raw, _ := s.ask(ctx, traceURL, "text/plain")
	if m := traceIP.FindSubmatch(raw); m != nil {
		a.public, a.publicAt = string(m[1]), now
	}
	return a.public, nil
}

// KnownAddress is the public IPv4 as far as it is known already: nothing is asked for it.
func (s *Service) KnownAddress(ctx context.Context) (string, error) {
	fixed, err := s.fixedAddress(ctx)
	if err != nil || fixed != "" {
		return fixed, err
	}
	s.address.Lock()
	defer s.address.Unlock()
	return s.address.public, nil
}

func (s *Service) fixedAddress(ctx context.Context) (string, error) {
	fixed := ""
	err := s.store.Setting(ctx, "automation_public_ip", &fixed)
	return strings.TrimSpace(fixed), err
}

// resolve returns the IPv4 addresses of a domain in public DNS; false = the lookup failed.
func (s *Service) resolve(ctx context.Context, domain string) ([]string, bool) {
	raw, ok := s.ask(ctx, dohURL+"?"+url.Values{"name": {domain}, "type": {"A"}}.Encode(), "application/dns-json")
	var answer struct {
		Answer []struct {
			Type int
			Data string
		}
	}
	if !ok || json.Unmarshal(raw, &answer) != nil {
		return nil, false
	}
	var out []string
	for _, a := range answer.Answer {
		if a.Type == 1 {
			out = append(out, a.Data)
		}
	}
	return out, true
}

// checkDomain returns why a domain does not point to this installation, "" when it does.
func (s *Service) checkDomain(ctx context.Context, domain string) string {
	ip, err := s.PublicAddress(ctx)
	if err != nil {
		return err.Error() + "."
	}
	if ip == "" {
		return "Die öffentliche IP ist nicht bekannt. Trag sie unter Automatik ein."
	}
	found, ok := s.resolve(ctx, domain)
	switch {
	case !ok:
		return "Die DNS-Abfrage ist fehlgeschlagen."
	case len(found) == 0:
		return domain + " hat noch keinen DNS-Eintrag. Lege einen A-Eintrag auf " + ip + " an."
	case !slices.Contains(found, ip):
		return domain + " zeigt auf " + strings.Join(found, ", ") + ", nicht auf " + ip + "."
	}
	return ""
}

// Detection is the LAN address of the Docker host as a helper container saw it.
type Detection struct {
	IP    string
	At    time.Time // zero = never looked
	Error string
}

// LANAddress is the address the local records point to, that of the machine PK95 Proxy runs on: the
// setting, else the detected one. Core itself only sees its own Docker network. "" = unknown.
func (s *Service) LANAddress(ctx context.Context) (string, error) {
	fixed := ""
	if err := s.store.Setting(ctx, "automation_lan_ip", &fixed); err != nil {
		return "", err
	}
	if fixed = strings.TrimSpace(fixed); fixed != "" {
		return fixed, nil
	}
	return s.DetectLAN(ctx, false).IP, nil
}

// LastDetection is the last result without looking again.
func (s *Service) LastDetection() Detection {
	s.address.Lock()
	defer s.address.Unlock()
	return s.address.lan
}

var routeSource = regexp.MustCompile(`\bsrc\s+(\d{1,3}(?:\.\d{1,3}){3})\b`)

// DetectLAN asks the kernel of the Docker host which address it uses towards the internet. Each look starts
// a container, so a result holds for a day and a failure for five minutes, unless fresh.
func (s *Service) DetectLAN(ctx context.Context, fresh bool) Detection {
	s.detecting.Lock() // the others wait for this result
	defer s.detecting.Unlock()
	last, now, holds := s.LastDetection(), s.store.Now(), 24*time.Hour
	if last.IP == "" {
		holds = 5 * time.Minute
	}
	if !fresh && !last.At.IsZero() && now.Sub(last.At) < holds {
		return last
	}
	d := Detection{At: now}
	exit, output, err := s.docker.Run(ctx, s.helper, []string{"ip", "-4", "route", "get", "1.1.1.1"}, nil, 30*time.Second, "host")
	if err != nil {
		d.Error = err.Error()
	} else if m := routeSource.FindStringSubmatch(output); exit == 0 && m != nil {
		d.IP = m[1]
	} else if output = strings.TrimRight(strings.TrimSpace(output), "."); output != "" {
		d.Error = "Keine Route ins Internet gefunden: " + output + "."
	} else {
		d.Error = "Keine Route ins Internet gefunden."
	}
	s.address.Lock()
	defer s.address.Unlock()
	s.address.lan = d
	return d
}

package figures

import (
	"cmp"
	"context"
	"encoding/json"
	"math"
	"slices"
)

// report is a warning as PK95 File, DynDNS and Time send it.
type report struct {
	Code    string `json:"code"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

func (r report) warning(name, page string) Warning {
	return Warning{name + ": " + cmp.Or(r.Message, r.Code), page, r.Level == "critical"}
}

// ---- ProxApps ----------------------------------------------------------------------------------

// ProxApps are the figures of PK95 ProxApps.
type ProxApps struct{ Deployed, Active, Failed, Connections int }

// counts are numbers by name; an empty list stands for none.
type counts map[string]int

func (c *counts) UnmarshalJSON(raw []byte) error {
	if string(raw) == "[]" {
		return nil
	}
	return json.Unmarshal(raw, (*map[string]int)(c))
}

func (s *Service) proxapps(ctx context.Context, src *source) (*Figures, error) {
	type dashboard struct {
		View struct {
			Counts      counts            `json:"counts"`
			Connections []json.RawMessage `json:"connections"`
		} `json:"view"`
	}
	none := []string{}
	d, err := decode[dashboard](src.client.Post(ctx, "/api/bridge/dashboard", map[string]any{"mount": none, "query": none, "errors": none}))
	if err != nil {
		return nil, err
	}
	c := d.View.Counts
	return &Figures{ProxApps: &ProxApps{c["success"], c["queued"] + c["running"], c["failed"], len(d.View.Connections)}}, nil
}

// ---- File --------------------------------------------------------------------------------------

// File are the figures of PK95 File.
type File struct {
	Ready                  bool // false: the server is not set up
	State                  string
	Name                   string
	Shares, Sessions, Open int
	Total, Used, Free      int64
	FreePercent            *int
	DiskTone               string // "ok", "warn" or "bad"
	Versions               int    // "Vorgängerversionen"
	VersionsOK             bool
}

// UsedPercent of the storage.
func (f *File) UsedPercent() int { return min(100, int(math.Round(share(f.Used, f.Total)))) }

func (s *Service) file(ctx context.Context, src *source) (*Figures, error) {
	type status struct {
		State  string `json:"state"`
		Server struct {
			Name string `json:"fqdn"`
		} `json:"server"`
	}
	st, err := get[status](ctx, src, "/api/status", nil)
	if err != nil {
		return nil, err
	}
	if st.State != "ready" {
		w := Warning{"PK95 File: Dateiserver noch nicht eingerichtet", "server", false}
		switch st.State {
		case "joining":
			w.Text = "PK95 File: Der Dateiserver tritt gerade der Domäne bei."
		case "failed":
			w.Text, w.Bad = "PK95 File: Der Beitritt zur Domäne ist fehlgeschlagen.", true
		}
		return &Figures{File: &File{State: st.State}, Warnings: []Warning{w}}, nil
	}
	type dashboard struct {
		Shares   int `json:"shares"`
		Sessions int `json:"sessions"`
		Open     int `json:"open_files"`
		Storage  struct {
			Total       int64    `json:"total_bytes"`
			Used        int64    `json:"used_bytes"`
			Free        int64    `json:"free_bytes"`
			FreePercent *float64 `json:"free_percent"`
		} `json:"storage"`
		Snapshots struct {
			Count  int   `json:"count"`
			LastOK *bool `json:"last_ok"`
		} `json:"snapshots"`
		Warnings []report `json:"warnings"`
	}
	d, err := get[dashboard](ctx, src, "/api/dashboard", nil)
	if err != nil {
		return nil, err
	}
	file := &File{Ready: true, State: st.State, Name: st.Server.Name, Shares: d.Shares, Sessions: d.Sessions, Open: d.Open, Total: d.Storage.Total,
		Used: d.Storage.Used, Free: d.Storage.Free, DiskTone: "ok", Versions: d.Snapshots.Count, VersionsOK: d.Snapshots.LastOK == nil || *d.Snapshots.LastOK}
	if d.Storage.FreePercent != nil {
		pct := int(*d.Storage.FreePercent)
		file.FreePercent = &pct
	}
	f := &Figures{File: file}
	for _, w := range d.Warnings {
		if w.Code == "disk" && file.DiskTone == "ok" {
			file.DiskTone = "warn"
			if w.Level == "critical" {
				file.DiskTone = "bad"
			}
		}
		page := "server"
		if slices.Contains([]string{"soft_quota", "permissions", "snapshot"}, w.Code) {
			page = "shares"
		}
		f.Warnings = append(f.Warnings, w.warning("PK95 File", page))
	}
	return f, nil
}

// ---- DynDNS ------------------------------------------------------------------------------------

// DynDNS are the figures of PK95 DynDNS. Times are milliseconds, 0 = never.
type DynDNS struct {
	IPv4, IPv6, Prefix           string
	LastChange                   int64
	Entries, EntriesOK, Problems int
	AuthFailed                   int
	UpdatesOK, UpdatesFailed     int
}

// dyndnsPages: the warnings that belong on the dashboard; the others stay on the overview of the app.
var dyndnsPages = map[string]string{"auth_failed": "accounts", "blocked": "entries", "detection_failed": "overview", "cgnat": "overview"}

func (s *Service) dyndns(ctx context.Context, src *source) (*Figures, error) {
	type dashboard struct {
		IPv4       string `json:"ipv4"`
		IPv6       string `json:"ipv6"`
		Prefix     string `json:"ipv6_prefix"`
		LastChange int64  `json:"last_ip_change_at"`
		Entries    struct {
			Total    int `json:"total"`
			OK       int `json:"ok"`
			Problems int `json:"problems"`
		} `json:"entries"`
		Accounts struct {
			AuthFailed int `json:"auth_failed"`
		} `json:"accounts"`
		Updates struct {
			OK     int `json:"ok"`
			Failed int `json:"failed"`
		} `json:"updates_24h"`
	}
	type status struct {
		Warnings []report `json:"warnings"`
	}
	d, err := get[dashboard](ctx, src, "/api/dashboard", nil)
	if err != nil {
		return nil, err
	}
	st, err := get[status](ctx, src, "/api/status", nil)
	if err != nil {
		return nil, err
	}
	f := &Figures{DynDNS: &DynDNS{IPv4: d.IPv4, IPv6: d.IPv6, Prefix: d.Prefix, LastChange: d.LastChange, Entries: d.Entries.Total, EntriesOK: d.Entries.OK,
		Problems: d.Entries.Problems, AuthFailed: d.Accounts.AuthFailed, UpdatesOK: d.Updates.OK, UpdatesFailed: d.Updates.Failed}}
	for _, w := range st.Warnings {
		if page := dyndnsPages[w.Code]; page != "" {
			f.Warnings = append(f.Warnings, w.warning("PK95 DynDNS", page))
		}
	}
	return f, nil
}

// ---- Time --------------------------------------------------------------------------------------

// Time are the figures of PK95 Time.
type Time struct {
	Unconfigured       bool // the server has no address yet
	Sync, Reference    string
	Stratum            int
	OffsetMS           *float64
	IPv4               string
	Sources, Reachable int
	Clients            int
	Requests, Dropped  int64
}

// timePages: the page that deals with a warning; the others are on the overview.
var timePages = map[string]string{"ip_missing": "settings", "ip_conflict": "settings", "unsynced": "sources", "local": "sources",
	"source_unreachable": "sources", "few_sources": "sources", "mixed_smear": "sources"}

func (s *Service) time(ctx context.Context, src *source) (*Figures, error) {
	type dashboard struct {
		Sync struct {
			State     string   `json:"state"`
			Reference string   `json:"reference"`
			Stratum   int      `json:"stratum"`
			OffsetMS  *float64 `json:"offset_ms"`
		} `json:"sync"`
		Server struct {
			State string `json:"state"`
			IPv4  string `json:"ipv4"`
		} `json:"server"`
		Sources struct {
			Total     int `json:"total"`
			Reachable int `json:"reachable"`
		} `json:"sources"`
		Clients struct {
			Active   int   `json:"active_24h"`
			Requests int64 `json:"requests_24h"`
			Dropped  int64 `json:"dropped_24h"`
		} `json:"clients"`
		Warnings []report `json:"warnings"`
	}
	d, err := get[dashboard](ctx, src, "/api/dashboard", nil)
	if err != nil {
		return nil, err
	}
	f := &Figures{Time: &Time{Unconfigured: d.Server.State == "unconfigured", Sync: d.Sync.State, Reference: d.Sync.Reference, Stratum: d.Sync.Stratum,
		OffsetMS: d.Sync.OffsetMS, IPv4: d.Server.IPv4, Sources: d.Sources.Total, Reachable: d.Sources.Reachable, Clients: d.Clients.Active,
		Requests: d.Clients.Requests, Dropped: d.Clients.Dropped}}
	if f.Time.Unconfigured {
		f.Warnings = []Warning{{Text: "PK95 Time: Zeitserver noch nicht eingerichtet", Page: "overview"}}
		return f, nil
	}
	for _, w := range d.Warnings {
		f.Warnings = append(f.Warnings, w.warning("PK95 Time", cmp.Or(timePages[w.Code], "overview")))
	}
	return f, nil
}

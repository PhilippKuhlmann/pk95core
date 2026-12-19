package fileserver

import (
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// sessions are the computers connected to the server and the files they have open. Samba cannot close a
// single file: one that hangs is freed by ending its session.
type sessions struct {
	page
	Share string `live:"share" url:"freigabe" except:""` // only files of this share, "" = all

	items       []session
	files       []openFile
	filesFailed *modules.Failure
}

type session struct {
	ID        string   `json:"id"`
	User      string   `json:"user"`
	Machine   string   `json:"machine"`
	Hostname  string   `json:"hostname"`
	Protocol  string   `json:"protocol"`
	Encrypted bool     `json:"encrypted"`
	Signed    bool     `json:"signed"`
	Connected int64    `json:"connected_at"`
	Shares    []string `json:"shares"`
	OpenFiles int      `json:"open_files"`
}

// connection: "192.0.2.5 · SMB3.11 · signiert".
func (s *session) connection() string {
	text := s.Machine + " · " + strings.ReplaceAll(s.Protocol, "_", ".")
	switch {
	case s.Encrypted:
		return text + " · verschlüsselt"
	case s.Signed:
		return text + " · signiert"
	}
	return text
}

type openFile struct {
	Share  string `json:"share"`
	Path   string `json:"path"`
	User   string `json:"user"`
	Mode   string `json:"mode"`
	Opened int64  `json:"opened_at"`
}

var fileModes = []ui.Option{{Value: "read", Label: "Lesen"}, {Value: "write", Label: "Schreiben"}}

func (p *sessions) Render(c *live.Ctx) (templ.Component, error) {
	var list struct {
		Items []session `json:"items"`
	}
	if p.read(c, "/api/sessions", nil, &list) {
		p.items = list.Items
		query := url.Values{}
		if p.Share != "" {
			query.Set("share", p.Share)
		}
		var open struct {
			Items []openFile `json:"items"`
		}
		p.filesFailed = p.Load(c, "/api/open-files", query, &open)
		p.files = open.Items
	}
	return sessionsView(p), nil
}

// shareNames are the shares in use, for the filter.
func (p *sessions) shareNames() []ui.Option {
	var names []string
	if p.Share != "" {
		names = append(names, p.Share)
	}
	for _, s := range p.items {
		names = append(names, s.Shares...)
	}
	slices.Sort(names)
	return ui.Plain(slices.Compact(names)...)
}

func (p *sessions) disconnect(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/sessions/%s", args.String(0)), Done: "Sitzung getrennt. Windows verbindet beim nächsten Zugriff neu."})
	return err
}

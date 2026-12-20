package webproxy

import (
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/a-h/templ"

	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// streams pass a TCP or UDP port on to another machine, without a domain. The page also shows their counters
// and the latest connections.
type streams struct {
	modules.Page
	Editing string     `live:"editing,locked"` // "" = closed, "new" or the id of the stream
	Form    streamForm `live:"form"`

	answer streamsAnswer
	failed *modules.Failure
	server string // the name this page was opened with
}

type streamForm struct {
	Name       string      `json:"name"`
	Protocol   string      `json:"protocol"`
	Port       modules.Num `json:"listen_port"`
	Target     string      `json:"target_host"`
	TargetPort modules.Num `json:"target_port"`
	Access     string      `json:"access_mode"`
	Allow      string      `json:"ip_allow"`
	Enabled    bool        `json:"enabled"`
	Notes      string      `json:"notes"`
}

type streamsAnswer struct {
	OK      bool         `json:"service_ok"`
	Streams []stream     `json:"streams"`
	Recent  []connection `json:"recent"`
}

type stream struct {
	ID         int64         `json:"id"`
	Name       string        `json:"name"`
	Protocol   string        `json:"protocol"`
	Port       int64         `json:"listen_port"`
	Target     string        `json:"target_host"`
	TargetPort int64         `json:"target_port"`
	Access     string        `json:"access_mode"`
	Allow      []string      `json:"ip_allow"`
	Enabled    bool          `json:"enabled"`
	Notes      string        `json:"notes"`
	Status     *streamStatus `json:"status"` // nil until it has started
}

type streamStatus struct {
	TCP    string  `json:"tcp_error"`
	UDP    string  `json:"udp_error"`
	Active int64   `json:"active"`
	Total  int64   `json:"total"`
	Denied int64   `json:"denied"`
	In     float64 `json:"bytes_in"`
	Out    float64 `json:"bytes_out"`
}

type connection struct {
	At       int64   `json:"ts"`
	Name     string  `json:"name"`
	Protocol string  `json:"protocol"`
	IP       string  `json:"ip"`
	Country  string  `json:"country"`
	Denied   string  `json:"denied"`
	In       float64 `json:"bytes_in"`
	Out      float64 `json:"bytes_out"`
	Seconds  int64   `json:"seconds"`
}

var protocols = []ui.Option{{Value: "tcp", Label: "TCP"}, {Value: "udp", Label: "UDP"}, {Value: "both", Label: "TCP und UDP"}}

// who may use a stream, with what that means
var streamAccess = []ui.Option{
	{Value: "internal", Label: "Nur intern: aus deinen internen Netzen", Hint: "Verbindungen von anderswo werden sofort getrennt."},
	{Value: "public", Label: "Öffentlich: aus dem Internet erreichbar", Hint: "Der Dienst steht ohne Anmeldung durch das Panel im Internet. Das Ziel muss sich selbst absichern."},
	{Value: "custom", Label: "Eigene IP-Bereiche", Hint: "Verbindungen von anderswo werden sofort getrennt."},
}

func accessHint(mode string) string {
	for _, o := range streamAccess {
		if o.Value == mode {
			return o.Hint
		}
	}
	return ""
}

func (s *stream) target() string {
	return net.JoinHostPort(s.Target, strconv.FormatInt(s.TargetPort, 10))
}

func (s *stream) access() string {
	switch s.Access {
	case "internal":
		return "Nur intern"
	case "custom":
		return strings.Join(s.Allow, ", ")
	}
	return "Öffentlich"
}

// counters of a stream, zeros until it has started.
func (s *stream) counters() streamStatus {
	if s.Status == nil {
		return streamStatus{}
	}
	return *s.Status
}

func (s streamStatus) failure() string { return ui.When(s.TCP == "", s.UDP, s.TCP) }

func (p *streams) Render(c *live.Ctx) (templ.Component, error) {
	p.answer = streamsAnswer{}
	if p.failed = p.Load(c, "/api/streams", nil, &p.answer); p.failed != nil {
		p.answer = streamsAnswer{}
	}
	p.answer.Recent = p.answer.Recent[:min(30, len(p.answer.Recent))]
	p.server = c.Request.Host
	if name, _, err := net.SplitHostPort(p.server); err == nil {
		p.server = name
	}
	return streamsView(p), nil
}

// ---- actions -----------------------------------------------------------------------------------

func (p *streams) create(c *live.Ctx, _ live.Args) error {
	c.ClearErrors()
	p.Form, p.Editing = streamForm{Protocol: "tcp", Access: "internal", Enabled: true}, "new"
	return nil
}

func (p *streams) edit(c *live.Ctx, args live.Args) error {
	raw, err := p.find(c, args.Int(0))
	if raw == nil {
		return err
	}
	var s stream
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	c.ClearErrors()
	p.Form = streamForm{s.Name, s.Protocol, modules.Num(number(s.Port)), s.Target, modules.Num(number(s.TargetPort)), s.Access, strings.Join(s.Allow, "\n"), s.Enabled, s.Notes}
	p.Editing = number(s.ID)
	return nil
}

func (p *streams) cancel(*live.Ctx, live.Args) error {
	p.Editing = ""
	return nil
}

func (p *streams) save(c *live.Ctx, _ live.Args) error {
	if p.Editing == "" {
		return nil
	}
	f, allow := p.Form, []string{}
	if f.Access == "custom" {
		allow = lines(f.Allow)
	}
	r := modules.Request{Method: http.MethodPost, Path: "/api/streams", Done: "Gespeichert.", Body: map[string]any{
		"name": f.Name, "protocol": f.Protocol, "listen_port": whole(f.Port), "target_host": strings.TrimSpace(f.Target), "target_port": whole(f.TargetPort),
		"access_mode": f.Access, "ip_allow": allow, "enabled": f.Enabled, "notes": f.Notes,
	}}
	if p.Editing != "new" {
		r.Method, r.Path = http.MethodPut, modules.Path("/api/streams/%s", p.Editing)
	}
	c.ClearErrors()
	res, err := p.Send(c, r)
	if res != nil {
		p.Editing = ""
	}
	return err
}

// toggle turns a stream on or off. The app takes it only as a whole, without what it adds itself.
func (p *streams) toggle(c *live.Ctx, args live.Args) error {
	id := args.Int(0)
	raw, err := p.find(c, id)
	if raw == nil {
		return err
	}
	var s stream
	all, body := map[string]json.RawMessage{}, map[string]any{}
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	if err := json.Unmarshal(raw, &all); err != nil {
		return err
	}
	for _, field := range []string{"name", "protocol", "listen_port", "target_host", "target_port", "access_mode", "ip_allow", "notes"} {
		if v, ok := all[field]; ok {
			body[field] = v
		}
	}
	body["enabled"] = !s.Enabled
	_, err = p.Send(c, modules.Request{Method: http.MethodPut, Path: modules.Path("/api/streams/%s", number(id)), Body: body, Done: s.Name + ui.When(s.Enabled, " ist deaktiviert.", " ist aktiv.")})
	return err
}

func (p *streams) remove(c *live.Ctx, args live.Args) error {
	_, err := p.Send(c, modules.Request{Method: http.MethodDelete, Path: modules.Path("/api/streams/%s", number(args.Int(0))), Done: "Gelöscht."})
	return err
}

// find reads a stream, nil when it did not work.
func (p *streams) find(c *live.Ctx, id int64) (json.RawMessage, error) {
	res, err := p.Send(c, modules.Request{Method: http.MethodGet, Path: "/api/streams"})
	if res == nil {
		return nil, err
	}
	var d struct {
		Streams []json.RawMessage `json:"streams"`
	}
	if err := res.JSON(&d); err != nil {
		return nil, err
	}
	raw := entry(d.Streams, id)
	if raw == nil {
		c.Notice("error", "Den Stream gibt es nicht mehr.")
	}
	return raw, nil
}

// entry is the one with this id, as the app sent it.
func entry(list []json.RawMessage, id int64) json.RawMessage {
	for _, raw := range list {
		var v struct {
			ID int64 `json:"id"`
		}
		if json.Unmarshal(raw, &v) == nil && v.ID == id {
			return raw
		}
	}
	return nil
}

func number(n int64) string { return strconv.FormatInt(n, 10) }

// whole is the number in a field, 0 without one: the panel then says what is wrong.
func whole(n modules.Num) int64 {
	if v := n.Int(); v != nil {
		return *v
	}
	return 0
}

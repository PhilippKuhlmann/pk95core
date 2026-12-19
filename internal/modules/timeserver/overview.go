package timeserver

import (
	"fmt"
	"net/url"

	"github.com/a-h/templ"

	"pk95core/internal/chart"
	"pk95core/internal/format"
	"pk95core/internal/live"
	"pk95core/internal/modules"
	"pk95core/internal/ui"
)

// overview shows how well the clock is synchronized and whether the server answers. Until it has an
// address the wizard stands here.
type overview struct {
	wizard
	Range string `live:"range"`

	failed     *modules.Failure
	status     *status
	skew       *float64 // clock of the app minus that of Core, in ms
	netFailed  *modules.Failure
	offsets    []offset
	statFailed *modules.Failure
}

// offset is how far the clock was off at a time.
type offset struct {
	At        int64    `json:"at"`
	Offset    float64  `json:"offset_ms"`
	RMS       float64  `json:"rms_offset_ms"`
	Frequency *float64 `json:"frequency_ppm"`
	Stratum   int      `json:"stratum"`
	State     string   `json:"state"`
}

func (p *overview) unconfigured() bool {
	return p.status != nil && p.status.Server.State == "unconfigured"
}

func (p *overview) setRange(_ *live.Ctx, args live.Args) error {
	p.Range = periodOf(args)
	return nil
}

// setup is "Zeitserver einrichten" of the wizard.
func (p *overview) setup(c *live.Ctx, _ live.Args) error {
	_, err := p.saveNetwork(c)
	return err
}

func (p *overview) Render(c *live.Ctx) (templ.Component, error) {
	var st status
	if p.failed = p.Load(c, "/api/status", nil, &st); p.failed != nil {
		return overviewView(p), nil
	}
	p.status = &st
	if now := format.Parse(st.Now); !now.IsZero() {
		ms := float64(now.Sub(p.Now()).Milliseconds())
		p.skew = &ms
	}
	if p.unconfigured() && p.Defaults == nil {
		p.netFailed = p.open(c)
	}
	var stats struct {
		Offset []offset `json:"offset"`
	}
	p.statFailed = p.Load(c, "/api/stats", url.Values{"range": {p.Range}}, &stats)
	p.offsets = stats.Offset
	return overviewView(p), nil
}

func (p *overview) chart() *chart.Trace {
	values := make([]float64, len(p.offsets))
	for i, o := range p.offsets {
		values[i] = o.Offset
	}
	t := chart.Line(values, chart.Look{Width: 1000, Height: 220, Left: 62, Ticks: 4})
	for i, every := 0, t.Every(90); i < len(p.offsets); i += every {
		t.Label(i, axisTime(p.offsets[i].At, p.Range))
	}
	return t
}

// own says that there was no time source.
func (o offset) own() bool { return o.State == "local" || o.State == "unsynced" }

func (o offset) tip(period string) string {
	return fmt.Sprintf("%s\nAbweichung %s\nSchwankung %s\nFrequenz %s\nStratum %d · %s", tipTime(o.At, period), format.Drift(&o.Offset), format.Milliseconds(o.RMS), ppm(o.Frequency),
		o.Stratum, syncStates.of(o.State).label)
}

func signed(ms float64) string { return format.Drift(&ms) }

// words of chronyd and of the leap second
var (
	chronydStates = []ui.Option{{Value: "running", Label: "läuft"}, {Value: "starting", Label: "startet"}, {Value: "restarting", Label: "startet neu"}, {Value: "stopped", Label: "gestoppt"},
		{Value: "backup", Label: "angehalten (Sicherung)"}, {Value: "", Label: "–"}}
	leaps = []ui.Option{{Value: "normal", Label: "keine"}, {Value: "insert", Label: "wird eingefügt"}, {Value: "delete", Label: "wird entfernt"}, {Value: "unsynchronised", Label: "unbekannt"}, {Value: "", Label: "–"}}
)

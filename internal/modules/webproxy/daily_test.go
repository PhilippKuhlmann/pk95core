package webproxy

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestDaily(t *testing.T) {
	var a dailyAnswer
	if err := json.Unmarshal([]byte(`{"days":null,"since_page_tracking":"gestern","hosts":[
		{"host":"a.example.de","series":[{"date":"2026-11-14","pages":3,"visitors":1,"requests":9},{"date":"kein Tag","pages":50}]},
		{"host":"b.example.de","host_type":"neu","total":{"pages":7,"visitors":-2,"requests":8},"series":[{"date":"2026-11-13","pages":2,"visitors":2,"requests":4,"estimated":true}]},
		{"host":"","series":[]},{"host":"198.51.100.4","host_type":"ip","series":[]}]}`), &a); err != nil {
		t.Fatal(err)
	}
	d := a.daily()
	// the days come from the series when the answer has none, a total too
	if !slices.Equal(d.Days, []string{"2026-11-13", "2026-11-14"}) || d.Since != "" || !d.known() {
		t.Errorf("Tage: %v, seit %q", d.Days, d.Since)
	}
	if got := d.Hosts["a.example.de"].Total; got != (figuresOfDay{Pages: 3, Visitors: 1, Requests: 9}) {
		t.Errorf("Summe: %v", got)
	}
	if got := d.Hosts["b.example.de"].Total; got != (figuresOfDay{Pages: 7, Requests: 8}) {
		t.Errorf("Summe der App: %v", got)
	}
	for host, kind := range map[string]string{"a.example.de": "configured", "b.example.de": "configured", "": "none", "198.51.100.4": "ip"} {
		if got := d.Hosts[host].Type; got != kind {
			t.Errorf("%q ist %s statt %s", host, got, kind)
		}
	}
	// a host with two domains, added up per day
	both := d.of([]string{"a.example.de", "b.example.de"})
	if both.Total != (figuresOfDay{5, 3, 13, true}) || d.spoken(both) != "13.11. 2, 14.11. 3" || d.bar(both, "2026-11-14") != 100 || d.bar(both, "2026-11-13") != 67 {
		t.Errorf("zwei Domains: %v, %s", both.Total, d.spoken(both))
	}
	if none := d.of([]string{"c.example.de"}); none.Total != (figuresOfDay{}) || d.bar(none, "2026-11-14") != 8 {
		t.Errorf("ohne Aufrufe: %v", none.Total)
	}
	if got := both.Series["2026-11-13"].tip("2026-11-13"); got != "13.11.: 2 Seitenaufrufe, 2 Besucher, 4 Zugriffe\nGeschätzt, vor Einführung der Seitenzählung" {
		t.Errorf("Hinweis: %q", got)
	}
	if weekday("2026-11-14") != "Sa" || hostLabel("") != "ohne Host-Header" {
		t.Error("Wochentag oder Name falsch")
	}
	if heat(0, 100) != "" || heat(100, 100) != heatSteps[5] || heat(1, 100) != heatSteps[1] || heat(5, 0) != "" {
		t.Error("Stufen der Heatmap falsch")
	}
}

func TestMinute(t *testing.T) {
	var m minute[int]
	now := time.Now()
	m.put("a", now, 1)
	if v, ok := m.get("a", now.Add(59*time.Second)); !ok || v != 1 {
		t.Error("nach 59 Sekunden vergessen")
	}
	if _, ok := m.get("a", now.Add(time.Minute)); ok {
		t.Error("nach einer Minute noch da")
	}
	m.put("b", now.Add(2*time.Minute), 2)
	if len(m.kept) != 1 {
		t.Errorf("Altes bleibt liegen: %v", m.kept)
	}
}

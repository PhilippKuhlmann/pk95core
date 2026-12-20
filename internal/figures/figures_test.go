package figures

import (
	"reflect"
	"strings"
	"testing"

	"pk95core/internal/chart"
)

const at = 1762790400000

func n(v int64) *int64 { return &v }

func TestDNSChart(t *testing.T) {
	c := ChartDNS([]DNSBucket{{At: at, Queries: 400, Blocked: 100, Cached: n(200)}}, false, 1000, 220)
	// the axis ends at 400 and the plot is 190 px high from y=8, so 100 queries are 47.5 px
	if want := []chart.Part{{Key: 0, Y: 150.5, Height: 47.5}, {Key: 1, Y: 55.5, Height: 95}, {Key: 2, Y: 8, Height: 47.5}}; !c.Cached || !reflect.DeepEqual(c.Bars[0].Parts, want) {
		t.Errorf("Balken: %+v", c.Bars[0].Parts)
	}
	if !strings.HasSuffix(c.Tips[0], "\n400 Anfragen, davon 200 aus dem Cache, 100 blockiert") {
		t.Error(c.Tips[0])
	}

	// an older PK95 DNS does not count the cache
	c = ChartDNS([]DNSBucket{{At: at, Queries: 400, Blocked: 100}}, false, 1000, 220)
	if want := []chart.Part{{Key: 0, Y: 55.5, Height: 142.5}, {Key: 2, Y: 8, Height: 47.5}}; c.Cached || c.Bars[0].X != 509 || !reflect.DeepEqual(c.Bars[0].Parts, want) {
		t.Errorf("ohne Cache: %+v", c.Bars[0])
	}
	if !strings.HasSuffix(c.Tips[0], "\n400 Anfragen, davon 100 blockiert") {
		t.Error(c.Tips[0])
	}
}

func TestDNSChartHasNoNegativeParts(t *testing.T) {
	c := ChartDNS([]DNSBucket{
		{At: at, Queries: 100, Blocked: 30, Cached: n(500)},           // more from the cache than answered
		{At: at + 3600000, Queries: 100, Blocked: 150, Cached: n(20)}, // more blocked than asked
		{At: at + 7200000, Queries: 50, Blocked: 10, Cached: n(-5)},
		{At: at + 10800000, Queries: 50, Blocked: 10}, // a bucket without the field
	}, false, 1000, 220)
	for i, want := range []string{"100 Anfragen, davon 70 aus dem Cache, 30 blockiert", "100 Anfragen, davon 0 aus dem Cache, 100 blockiert",
		"50 Anfragen, davon 0 aus dem Cache, 10 blockiert", "50 Anfragen, davon 0 aus dem Cache, 10 blockiert"} {
		if _, got, _ := strings.Cut(c.Tips[i], "\n"); got != want {
			t.Errorf("%d: %s", i, got)
		}
		for _, p := range c.Bars[i].Parts {
			if p.Height <= 0 {
				t.Errorf("%d: %+v", i, p)
			}
		}
	}
	if len(c.Bars[0].Parts) != 2 || len(c.Bars[1].Parts) != 1 {
		t.Errorf("leere Teile: %+v", c.Bars[:2])
	}
	// nothing at all still gives an empty chart with an axis
	if c := ChartDNS(nil, true, 600, 140); len(c.Grid) == 0 || len(c.Bars) != 0 {
		t.Errorf("leer: %+v", c.Chart)
	}
}

func TestStepsOfTheAxis(t *testing.T) {
	for highest, want := range map[float64]float64{0: 1, 3: 1, 4: 1, 7: 2, 400: 100, 401: 200, 1900: 500, 2100: 1000} {
		if got := chart.NiceStep(highest, 4); got != want {
			t.Errorf("%v: %v statt %v", highest, got, want)
		}
	}
}

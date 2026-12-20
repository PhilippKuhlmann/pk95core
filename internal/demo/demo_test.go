package demo

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"testing"
	"time"

	"pk95core/internal/catalog"
)

// The numbers were made with PHP 8.5: new Randomizer(new Mt19937(crc32('demo'))).
func TestRandomIsThatOfPHP(t *testing.T) {
	r := newRandom("demo")
	for _, c := range [][3]int{{0, 9, 6}, {1, 6, 1}, {-5, 100, 49}, {0, 255, 57}, {10, 4294967305, 4205158768}, {0, 4294967295, 1135591707},
		{7, 7, 7}, {1, 1000000, 673401}} {
		if got := r.Int(c[0], c[1]); got != c[2] {
			t.Errorf("Int(%d, %d) = %d, PHP %d", c[0], c[1], got, c[2])
		}
	}
	for _, c := range [][3]float64{{0, 1, 0.7900467004092566}, {0.5, 2.5, 2.28900595750548}, {-3, 2, -0.37586160328120943},
		{-2, 3, 2.3433558882021566}, {10, 1000, 679.8843513117195}, {0.1, 0.3, 0.24057979430642273}, {-7.5, -2.25, -5.998716965547998}} {
		if got := r.Float(c[0], c[1]); got != c[2] {
			t.Errorf("Float(%v, %v) = %v, PHP %v", c[0], c[1], got, c[2])
		}
	}
	list := []int{1, 2, 3, 4, 5, 6, 7, 8}
	if shuffle(r, list); fmt.Sprint(list) != "[2 6 4 7 1 5 3 8]" {
		t.Error("shuffle:", list)
	}
	if got := hex.EncodeToString(r.Bytes(7)); got != "0abcc9a3e5e6c8" {
		t.Error("Bytes:", got)
	}
	if got := r.Int(0, 99); got != 46 {
		t.Error("danach:", got)
	}
	sum := 0.0
	for i := range 20000 {
		sum += r.Float(float64(-i)/7, float64(float64(i)*1.3)+0.1)
		sum += float64(r.Int(0, i+3))
	}
	if math.Abs(sum-216691593.53097415) > 1e-6 {
		t.Error("Summe:", sum)
	}
}

// shelf is a sample with a list, a nested list, an object of items and an action.
type shelf struct{}

func (shelf) Manifest() M { return M{"id": "shelf"} }

func (shelf) Get(r *Request) any {
	switch r.Path {
	case "/api/hosts":
		return L{M{"id": 1, "on": true, "tls": M{"min": "1.2", "hsts": true}}, M{"id": 2, "on": true}}
	case "/api/hosts/1":
		return M{"id": 1, "on": true}
	case "/api/zones/5/records":
		return M{"total": 2, "tags": L{M{"id": "x"}}, "records": L{M{"id": 12, "value": "a"}, M{"id": 13, "value": "b"}}}
	case "/api/monitors":
		return M{"web": M{"id": "web", "status": "up"}}
	case "/api/shares":
		return M{"items": L{M{"name": "Daten", "size": 1}}}
	}
	return nil
}

func (shelf) Write(r *Request) any {
	switch r.Path {
	case "/api/hosts":
		return created(M{"id": 3, "on": r.Body["on"]})
	case "/api/shares":
		return created(M{"name": "Neu"})
	case "/api/broken":
		return Answer{Status: 422, Body: M{"error": "nein"}}
	}
	if r.Method == "DELETE" {
		return noContent
	}
	return M{"ok": true}
}

func (shelf) Action(r *Request) (string, M) {
	if r.Path == "/api/monitors/web/pause" {
		return "/api/monitors/web", M{"status": "paused"}
	}
	return "", nil
}

func TestWritesAreRemembered(t *testing.T) {
	a := &app{sample: shelf{}, put: M{}, deleted: map[string]bool{}, created: map[string][]M{}}
	ask := func(method, path string, body M) string {
		status, answer := a.answer(&Request{Method: method, Path: path, Body: body, Now: time.Unix(0, 0), app: a})
		return fmt.Sprint(status, " ", encode(answer))
	}
	for _, c := range []struct {
		method, path string
		body         M
		want         string
	}{
		{"PUT", "/api/hosts/1", M{"on": false, "tls": M{"min": "1.3"}}, `200 {"ok":true}`},
		{"GET", "/api/hosts", nil, `200 [{"id":1,"on":false,"tls":{"hsts":true,"min":"1.3"}},{"id":2,"on":true}]`},
		{"GET", "/api/hosts/1", nil, `200 {"id":1,"on":false,"tls":{"min":"1.3"}}`},
		{"DELETE", "/api/hosts/1", nil, `204 null`},
		{"GET", "/api/hosts/1", nil, `404 {"error":"Nicht gefunden (Demo)."}`},
		{"POST", "/api/hosts", M{"on": true}, `201 {"id":3,"on":true}`},
		{"POST", "/api/hosts", M{"on": false}, `201 {"id":4,"on":false}`}, // the id was taken
		{"PUT", "/api/hosts/3", M{"on": 5.0}, `200 {"ok":true}`},
		{"GET", "/api/hosts", nil, `200 [{"id":2,"on":true},{"id":3,"on":5},{"id":4,"on":false}]`},
		{"PUT", "/api/records/12", M{"value": "c"}, `200 {"ok":true}`},
		{"DELETE", "/api/records/13", nil, `204 null`},
		{"GET", "/api/zones/5/records", nil, `200 {"records":[{"id":12,"value":"c"}],"tags":[{"id":"x"}],"total":2}`},
		{"POST", "/api/monitors/web/pause", nil, `200 {"ok":true}`},
		{"GET", "/api/monitors", nil, `200 {"web":{"id":"web","status":"paused"}}`},
		{"POST", "/api/shares", nil, `201 {"name":"Neu"}`},
		{"POST", "/api/shares", nil, `201 {"name":"Neu-2"}`},
		{"GET", "/api/shares", nil, `200 {"items":[{"name":"Daten","size":1},{"name":"Neu"},{"name":"Neu-2"}]}`},
		{"POST", "/api/broken", nil, `422 {"error":"nein"}`},
		{"GET", "/api/unknown", nil, `404 {"error":"Nicht gefunden (Demo)."}`},
		{"GET", "/core/health", nil, `200 {"ok":true}`},
	} {
		if got := ask(c.method, c.path, c.body); got != c.want {
			t.Errorf("%s %s\n got %s\nwant %s", c.method, c.path, got, c.want)
		}
	}
}

// The real samples remember what is written to them until the next start.
func TestSamplesRememberChanges(t *testing.T) {
	list, err := catalog.Load(os.DirFS("../../catalog"), catalog.Options{BindRoot: "/srv", HostAddress: "192.0.2.10"})
	if err != nil {
		t.Fatal(err)
	}
	b := New(list)
	ask := func(app, method, path string, body M) any {
		t.Helper()
		raw, _ := json.Marshal(body)
		r, err := http.NewRequest(method, list.Find(app).BaseURL()+path, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		res, err := b.RoundTrip(r)
		if err != nil || res.StatusCode >= 300 {
			t.Fatal(app, method, path, res.StatusCode, err)
		}
		var v any
		if err := json.NewDecoder(res.Body).Decode(&v); err != nil && res.StatusCode != http.StatusNoContent {
			t.Fatal(err)
		}
		return v
	}
	entry := func(v any, field string, value any) M {
		for _, e := range v.([]any) {
			if e.(M)[field] == value {
				return e.(M)
			}
		}
		return nil
	}

	hosts := ask("proxy", "GET", "/api/hosts", nil)
	host := entry(hosts, "id", 1.0)
	host["enabled"] = false
	ask("proxy", "PUT", "/api/hosts/1", host)
	ask("proxy", "DELETE", "/api/hosts/2", nil)
	ask("proxy", "POST", "/api/hosts", M{"domains": L{"neu.muster.example"}, "enabled": true})
	after := ask("proxy", "GET", "/api/hosts", nil)
	if len(after.([]any)) != len(hosts.([]any)) || entry(after, "id", 1.0)["enabled"] != false || entry(after, "id", 2.0) != nil || entry(after, "id", 3.0)["enabled"] != true {
		t.Error("die Hosts des Proxys vergessen Änderungen")
	}

	for _, v := range [][2]string{{"A", "192.168.10.13"}, {"AAAA", "2001:db8:4711:10::123"}} {
		made := ask("dns", "POST", "/api/records", M{"name": "zeit.muster.internal", "type": v[0], "value": v[1], "managed_by": "core"}).(M)
		if got := entry(ask("dns", "GET", "/api/records?name=zeit.muster.internal", nil), "type", v[0]); got["id"] != made["id"] {
			t.Errorf("%s: angelegt als %v, in der Liste %v", v[0], made["id"], got["id"])
		}
	}

	ask("proxy", "PUT", "/api/waf/settings", M{"use_internal_networks": false, "central": M{"paranoia": 3}})
	waf := ask("proxy", "GET", "/api/waf/settings", nil).(M)
	if waf["use_internal_networks"] != false || waf["central"].(M)["paranoia"] != 3.0 || len(waf["central"].(M)) < 2 || waf["exceptions"] == nil {
		t.Error("die Einstellungen der Web-Firewall:", waf)
	}

	if entry(ask("uptime", "GET", "/api/monitors", nil), "id", "router")["status"] == "paused" {
		t.Fatal("router ist schon angehalten")
	}
	ask("uptime", "POST", "/api/monitors/router/pause", nil)
	if entry(ask("uptime", "GET", "/api/monitors", nil), "id", "router")["status"] != "paused" {
		t.Error("der Monitor läuft weiter")
	}
	ask("uptime", "POST", "/api/monitors/router/resume", nil)
	if entry(ask("uptime", "GET", "/api/monitors", nil), "id", "router")["status"] == "paused" {
		t.Error("der Monitor bleibt angehalten")
	}
}

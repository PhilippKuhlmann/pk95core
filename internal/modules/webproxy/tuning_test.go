package webproxy

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"pk95core/internal/live"
)

const hostOfProxy = `{"mode":"neu","paranoia":2,"anomaly_threshold":5,"body_limit_kb":1024,"profiles":null,"detection_paranoia":null,"disabled_groups":null,"bypass_cidrs":["10.0.0.0/8"],
	"limits":{"allowed_methods":null,"allowed_content_types":null,"restricted_extensions":[],"max_args":255,"arg_length":null},
	"defaults":{"allowed_methods":["GET","HEAD","POST"],"allowed_content_types":["application/json","text/xml"],"restricted_extensions":[".bak",".sql"],"max_args":null},
	"suggested":{"max_args":255},"exceptions":[{"id":7,"rule_id":920350,"path_prefix":"/api/"},{"id":8,"rule_id":942100}]}`

func TestTuningForm(t *testing.T) {
	var w hostWAF
	if err := json.Unmarshal([]byte(hostOfProxy), &w); err != nil {
		t.Fatal(err)
	}
	f := w.form()
	// what the app does not say is the default of the rules; an empty list is one of the host
	if f.Mode != "detect" || f.Paranoia != "2" || f.Detection != "2" || f.Profiles == nil || f.Disabled == nil || f.Bypass != "10.0.0.0/8" {
		t.Errorf("Formular: %+v", f)
	}
	if l := f.Limits; !slices.Equal(l.Methods, []string{"GET", "HEAD", "POST"}) || l.Types != "application/json\ntext/xml" || l.Extensions != "" || l.Args != "255" || l.Length != "" {
		t.Errorf("Grenzwerte: %+v", l)
	}
	// two limits differ: no extension is refused, and the number of parameters
	if n := f.adjusted(w.Defaults); n != 2 {
		t.Errorf("%d angepasst", n)
	}
	if n := f.adjusted(nil); n != 0 {
		t.Errorf("%d angepasst ohne Vorgaben", n)
	}

	f.Limits = limitForm{Methods: []string{"delete", "get", "BREW"}, Types: "Text/XML; charset=utf-8\napplication/json\r\ntext/xml", Extensions: "PHP, .bak\n..bak", limitNumbers: limitNumbers{Args: " 12 ", Length: "viel"}}
	want := map[string]any{"allowed_methods": []string{"GET", "DELETE"}, "allowed_content_types": nil, "restricted_extensions": []string{".php", ".bak"},
		"max_args": int64(12), "arg_name_length": nil, "arg_length": "viel", "total_arg_length": nil, "max_file_size_kb": nil, "combined_file_sizes_kb": nil}
	if got := f.Limits.body(w.Defaults); !reflect.DeepEqual(got, want) {
		t.Errorf("Grenzwerte: %v", got)
	}
	// without a default known for it a list goes as it is, but no content type at all is always the default
	if got := (&limitForm{}).body(&limitValues{}); got["allowed_content_types"] != nil || got["allowed_methods"] == nil {
		t.Errorf("leere Grenzwerte: %v", got)
	}
}

func TestTuningBody(t *testing.T) {
	f := wafForm{tuningForm: formOf(tuningValues{}, nil), Mode: "block", Bypass: " 10.0.0.1 \n\n10.0.0.2"}
	fields := func(m map[string]any) []string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	six := []string{"anomaly_threshold", "body_limit_kb", "bypass_cidrs", "detection_paranoia", "disabled_groups", "inherit", "limits", "mode", "paranoia", "profiles"}
	for _, c := range []struct {
		name             string
		central, inherit bool
		defaults         *limitValues
		want             []string
	}{
		{"1.8", false, true, &limitValues{}, []string{"anomaly_threshold", "body_limit_kb", "mode", "paranoia", "profiles"}},
		{"erbt", true, true, &limitValues{}, []string{"bypass_cidrs", "inherit", "mode", "profiles"}},
		{"eigene", true, false, &limitValues{}, six},
		{"neu", true, false, nil, slices.DeleteFunc(slices.Clone(six), func(f string) bool { return f == "limits" })},
	} {
		if got := fields(f.body(c.central, c.inherit, c.defaults)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	if got := f.body(true, true, nil)["bypass_cidrs"]; !slices.Equal(got.([]string), []string{"10.0.0.1", "10.0.0.2"}) {
		t.Errorf("Netze: %v", got)
	}

	f.Paranoia = "3"
	if f.follow(); f.Detection != "3" {
		t.Errorf("Stufe zum Erkennen: %s", f.Detection)
	}
	f.Paranoia = "1"
	if f.follow(); f.Detection != "3" {
		t.Errorf("eine niedrigere Stufe ändert nichts: %s", f.Detection)
	}
}

func TestNameLines(t *testing.T) {
	e := live.Errors{"waf.bypass_cidrs.10": {"Zu groß."}, "waf.bypass_cidrs.1": {"Keine Adresse."}, "waf.mode": {"Unbekannt."}, "waf.limits.max_args": {"Zu klein."}}
	nameLines(e)
	want := live.Errors{"waf.bypass_cidrs": {"Zeile 2: Keine Adresse. Zeile 11: Zu groß."}, "waf.mode": {"Unbekannt."}, "waf.limits.max_args": {"Zu klein."}}
	if !reflect.DeepEqual(e, want) {
		t.Errorf("Fehler: %v", e)
	}
}

func TestExceptions(t *testing.T) {
	collections := []string{"ARGS", "REQUEST_HEADERS"}
	for target, want := range map[string]string{" ARGS:q ": "ARGS:q", "REQUEST_HEADERS:User-Agent": "REQUEST_HEADERS:User-Agent", "ARGS:a[0].b": "ARGS:a[0].b", "ARGS": "", "ARGS:": "", "ARGS:a b": "", "REQUEST_URI": "", "FILES:x": "", "": "",
		"ARGS:" + string(make([]byte, 100)): ""} {
		if got := exceptionTarget(target, collections); got != want {
			t.Errorf("%q: %q statt %q", target, got, want)
		}
	}
	for rule, want := range map[string]bool{"942100": true, "949110": false, "959100": false, "980130": false, "": false, "-1": false, "9 4": false, "+942100": false} {
		if excludable(rule) != want {
			t.Errorf("Regel %q", rule)
		}
	}
	for path, want := range map[string]string{"/a?b=c?d": "/a", "": "/", "?x": "/", "/a": "/a"} {
		if got := pathPrefix(path); got != want {
			t.Errorf("Pfad %q: %q", path, got)
		}
	}
	list := []wafException{{ID: "7", Path: "/api/"}, {ID: "8"}}
	if rest := without(list, "7"); len(rest) != 1 || rest[0].where() != "überall" || list[0].where() != "unter /api/" {
		t.Errorf("übrig: %v", rest)
	}
}

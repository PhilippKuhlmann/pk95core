package directory

import (
	"encoding/json"
	"testing"
)

func TestSettingState(t *testing.T) {
	options := []choice{{Value: json.RawMessage(`"fill"`), Label: "Füllen"}, {Value: json.RawMessage(`2`), Label: "Dienstag"}}
	for _, c := range []struct {
		s           setting
		value       any
		label, tone string
	}{
		{setting{Type: "int", Unit: "Uhr"}, "3", "3 Uhr", "blue"},
		{setting{Type: "int", Unit: "Uhr"}, "", "Nicht konfiguriert", "gray"},
		{setting{Type: "bool"}, "0", "Deaktiviert", "red"},
		{setting{Type: "bool"}, nil, "Nicht konfiguriert", "gray"},
		{setting{Type: "enum", Options: options}, "fill", "Füllen", "blue"},
		{setting{Type: "enum", Options: options}, "2", "Dienstag", "blue"},
		{setting{Type: "scripts"}, []script{{Path: "a.bat"}, {Path: "b.bat"}, {Path: " "}}, "2 Skripte", "blue"},
		{setting{Type: "scripts"}, []script{{}}, "Nicht konfiguriert", "gray"},
		{setting{Type: "text"}, "Äußerst lange Hinweise\nfür alle Mitarbeiter im Haus", "Äußerst lange Hinweise für alle Mitarbei...", "blue"},
	} {
		c.s.Key = "k"
		if got := c.s.state(values{"k": c.value}); got.Label != c.label || got.Tone != c.tone {
			t.Errorf("%s %v: %v", c.s.Type, c.value, got)
		}
	}
}

// A value comes back from the form as the app had it.
func TestSettingRoundTrip(t *testing.T) {
	options := []choice{{Value: json.RawMessage(`9007199254740993`)}, {Value: json.RawMessage(`"9"`)}}
	for _, c := range []struct{ kind, value, want string }{
		{"int", `5`, `5`}, {"int", `9007199254740993`, `9007199254740993`}, {"int", `null`, `null`}, {"int", `" zehn"`, `"zehn"`},
		{"bool", `false`, `false`}, {"bool", `true`, `true`}, {"bool", `null`, `null`}, {"bool", ``, `null`}, {"bool", `1`, `true`},
		{"enum", `9007199254740993`, `9007199254740993`}, {"enum", `"9"`, `"9"`}, {"enum", `"weg"`, `null`},
		{"text", `" a\n "`, `" a\n "`}, {"text", `"  "`, `null`}, {"string", `4711`, `"4711"`},
		{"scripts", `[{"path":" a.bat ","parameters":"/q"},{"path":""}]`, `[{"path":"a.bat","parameters":"/q"}]`}, {"scripts", `null`, `null`},
	} {
		s := setting{Key: "k", Type: c.kind, Options: options}
		got, _ := json.Marshal(s.body(values{"k": s.form(json.RawMessage(c.value))}))
		if string(got) != c.want {
			t.Errorf("%s %s: %s statt %s", c.kind, c.value, got, c.want)
		}
	}
}

func TestEditions(t *testing.T) {
	for _, c := range []struct {
		list []string
		want string
	}{
		{[]string{"education", "enterprise"}, "nur Enterprise/Education"}, {[]string{"pro", "unknown"}, "nur Pro"}, {[]string{"education", "pro", "enterprise"}, "ab Pro"},
		{[]string{"pro", "home"}, "nur Home/Pro"}, {nil, ""}, {[]string{"home", "pro", "enterprise", "education"}, ""},
	} {
		if got := editionsLabel(c.list); got != c.want {
			t.Errorf("%v: %q", c.list, got)
		}
	}
	o := choice{Label: "Sicherheit (nur Enterprise)", Editions: []string{"enterprise"}}
	if o.text() != o.Label {
		t.Error("die Editionen stehen doppelt da")
	}
}

// An item only the Windows tools can edit goes back byte for byte.
func TestFixedItem(t *testing.T) {
	raw := `{"uid":"{B2}","readonly":true,"letter":"p","filters":[{"from":9007199254740993,"to":1.50}]}`
	p := &policies{Fixed: texts{}}
	if err := p.unpack(drives, []json.RawMessage{json.RawMessage(raw)}); err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(p.pack(drives, &p.Lists.Drives[0])); string(got) != raw {
		t.Errorf("%s", got)
	}
	if p.Lists.Drives[0].Letter != "P" {
		t.Error("der Buchstabe steht klein da")
	}
}

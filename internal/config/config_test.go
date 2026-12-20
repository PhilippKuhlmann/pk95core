package config

import "testing"

func TestTimeZone(t *testing.T) {
	for _, c := range []struct{ own, tz, want string }{{"", "", "Europe/Berlin"}, {"", "Europe/Vienna", "Europe/Vienna"}, {"America/New_York", "Europe/Vienna", "America/New_York"}, {"Nirgendwo/Stadt", "", "Europe/Berlin"}} {
		dir := t.TempDir()
		cfg, err := Load(func(key string) string {
			return map[string]string{"PK95_TIMEZONE": c.own, "TZ": c.tz, "PK95_STORAGE": dir}[key]
		})
		if err != nil || cfg.Location.String() != c.want {
			t.Errorf("%v: %v, %v", c, cfg, err)
		}
	}
}

func TestDemoIsOnOnlyWhenSaid(t *testing.T) {
	for value, want := range map[string]bool{"1": true, "true": true, "Yes": true, " on ": true, "": false, "0": false, "off": false, "false": false, "no": false, "vielleicht": false} {
		dir := t.TempDir()
		c, err := Load(func(key string) string { return map[string]string{"PK95_DEMO": value, "PK95_STORAGE": dir}[key] })
		if err != nil {
			t.Fatal(err)
		}
		if c.Demo != want {
			t.Errorf("PK95_DEMO=%q: %v", value, c.Demo)
		}
	}
}

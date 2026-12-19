package version

import "testing"

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0}, {"v1.2.3", "1.2.3", 0}, {"1.10.0", "1.9.9", 1}, {"0.9.0", "1.0", -1},
		{"1.0.0", "1.0", 1}, {"1.0-rc1", "1.0", -1}, {"1.0.0-beta", "1.0.0-rc1", -1}, {"1.0.1", "1.0.1-dev", 1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("%s gegen %s: %d", c.a, c.b, got)
		}
		if got := Compare(c.b, c.a); got != -c.want {
			t.Errorf("%s gegen %s: %d", c.b, c.a, got)
		}
	}
}

func TestPickRespectsThePolicy(t *testing.T) {
	tags := []string{"1.0.0", "1.0.3", "v1.0.4", "1.1.0", "2.0.0", "latest", "sha-abc"}
	for policy, want := range map[string]string{"patch": "v1.0.4", "minor": "1.1.0", "all": "2.0.0", "notify": "2.0.0"} {
		if got := Pick(tags, "1.0.0", policy); got != want {
			t.Errorf("%s: %s", policy, got)
		}
	}
	if got := Pick(tags, "2.0.0", "all"); got != "" {
		t.Error(got)
	}
}

package dlna

import (
	"testing"
	"time"
)

func TestContentFeaturesString(t *testing.T) {
	a := ContentFeatures{
		Transcoded:      true,
		SupportTimeSeek: true,
	}.String()
	e := "DLNA.ORG_OP=10;DLNA.ORG_CI=1;DLNA.ORG_FLAGS=01700000000000000000000000000000"
	if e != a {
		t.Fatal(a)
	}
}

func TestParseNPTTime(t *testing.T) {
	cases := []struct {
		given    string
		expected time.Duration
	}{
		{"12", 12 * time.Second},
		{"12.5", 12500 * time.Millisecond},
		{"0:10:00.000", 10 * time.Minute},
		{"1:02:03", time.Hour + 2*time.Minute + 3*time.Second},
	}
	for _, c := range cases {
		a, err := ParseNPTTime(c.given)
		if err != nil || a != c.expected {
			t.Errorf("expected %v from %q but got %v, %v", c.expected, c.given, a, err)
		}
	}
	if _, err := ParseNPTTime("x"); err == nil {
		t.Error("expected an error from \"x\"")
	}
}

package ensemblemeteo

import (
	"testing"
)

// These tests are offline: they exercise the URI driver's pure string functions
// which need no network.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "ensemblemeteo" {
		t.Errorf("Scheme = %q, want ensemblemeteo", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "ensemblemeteo" {
		t.Errorf("Identity.Binary = %q, want ensemblemeteo", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		{"52.52,13.41", "latlon", "52.52,13.41"},
		{"-33.87, 151.21", "latlon", "-33.87, 151.21"},
		{"berlin", "query", "berlin"},
		{"New York", "query", "New York"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("latlon", "52.52,13.41")
	want := "https://ensemble-api.open-meteo.com/v1/ensemble?latitude=52.52&longitude=13.41"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("page", "foo")
	if err == nil {
		t.Error("expected error for unknown type, got nil")
	}
}

func TestClassifyEmptyInput(t *testing.T) {
	_, _, err := Domain{}.Classify("")
	if err == nil {
		t.Error("expected error for empty input, got nil")
	}
}

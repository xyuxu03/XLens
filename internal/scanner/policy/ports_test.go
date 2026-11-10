package policy

import (
	"testing"
)

func TestResolvePortPreset(t *testing.T) {
	tests := []struct {
		name              string
		preset, ports, tp string
		wantPorts         string
		wantTopPorts      string
	}{
		{"empty defaults to common", "", "", "", CommonPortsString(), ""},
		{"common preset", "common", "", "", CommonPortsString(), ""},
		{"top-1000", "top-1000", "", "", "", "top-1000"},
		{"full", "full", "", "", "", "full"},
		{"custom with ports", "custom", "22,80,443", "", "22,80,443", ""},
		{"custom empty falls back to common", "custom", "", "", CommonPortsString(), ""},
		{"explicit ports override preset", "top-1000", "22,80", "", "22,80", ""},
		{"explicit topports override preset", "common", "", "full", "", "full"},
		{"ports beats topports", "common", "22", "full", "22", ""},
		{"unknown preset falls back to common", "bogus", "", "", CommonPortsString(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotPorts, gotTop := ResolvePortPreset(tt.preset, tt.ports, tt.tp)
			if gotPorts != tt.wantPorts {
				t.Errorf("ports: got %q want %q", gotPorts, tt.wantPorts)
			}
			if gotTop != tt.wantTopPorts {
				t.Errorf("topPorts: got %q want %q", gotTop, tt.wantTopPorts)
			}
		})
	}
}

func TestCommonPortsStringNotEmptyAndContains22(t *testing.T) {
	s := CommonPortsString()
	if s == "" {
		t.Fatal("common ports string is empty")
	}
	if !contains(s, "22") {
		t.Errorf("common ports missing 22 (SSH), got: %s", s)
	}
	for _, want := range []int{80, 443, 3389, 3306, 6379, 445, 6443, 2082, 2083, 2086, 2087, 2096, 8880} {
		if !contains(s, itoa(want)) {
			t.Errorf("common ports missing %d, got: %s", want, s)
		}
	}
}

func TestJoinPortsDedup(t *testing.T) {
	got := joinPorts([]int{80, 80, 443, 443, 0, 99999})
	if got != "80,443" {
		t.Errorf("got %q want 80,443", got)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

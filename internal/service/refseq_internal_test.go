package service

import "testing"

// TestRefSeq: the public addressing form is a plain positive integer —
// no sign, no padding junk, no prefixes, no whitespace.
func TestRefSeq(t *testing.T) {
	for _, ok := range []string{"1", "42", "999999"} {
		if n, valid := refSeq(ok); !valid || n <= 0 {
			t.Errorf("refSeq(%q) = %d, %v; want positive, true", ok, n, valid)
		}
	}
	for _, bad := range []string{"", "0", "-1", "01x", "scan_abc", "proj_x", "1.5", " 1", "1 ", "0x10", "١٢"} {
		if _, valid := refSeq(bad); valid {
			t.Errorf("refSeq(%q) accepted; want rejected", bad)
		}
	}
}

package keenetic

import "testing"

// SPEC 6.13, 8.2 T67: dottedMask покрывает полные, частичные и пустые октеты.
func TestDottedMaskBoundaries(t *testing.T) {
	for _, tt := range []struct {
		bits int
		want string
	}{
		{0, "0.0.0.0"},
		{4, "240.0.0.0"},
		{8, "255.0.0.0"},
		{16, "255.255.0.0"},
		{24, "255.255.255.0"},
		{32, "255.255.255.255"},
	} {
		if got := dottedMask(tt.bits); got != tt.want {
			t.Errorf("dottedMask(%d) = %q; want %q", tt.bits, got, tt.want)
		}
	}
}

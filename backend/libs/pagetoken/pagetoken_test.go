package pagetoken

import "testing"

func TestRoundTrip(t *testing.T) {
	for _, v := range []int64{1, 121621975838752768} {
		if got, err := Decode("x1:", Encode("x1:", v)); err != nil || got != v {
			t.Errorf("round trip %d = %d, %v", v, got, err)
		}
	}
	for _, bad := range []string{"", "!!!", Encode("x1:", 0), Encode("x1:", -5), Encode("other:", 5), "Zzox"} {
		if _, err := Decode("x1:", bad); err == nil {
			t.Errorf("Decode(%q) accepted", bad)
		}
	}
}

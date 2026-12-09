package service

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeWebsite(t *testing.T) {
	for in, want := range map[string]string{
		"":                          "",
		"  ":                        "",
		"example.com":               "https://example.com",
		"http://example.com/a?b=1":  "http://example.com/a?b=1",
		" https://blog.example.tw ": "https://blog.example.tw",
	} {
		if got, err := normalizeWebsite(in); err != nil || got != want {
			t.Errorf("normalizeWebsite(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{
		"javascript:alert(1)", "ftp://example.com", "localhost", "https://user:pw@example.com",
		"https://exa mple.com", "https://.com", "example.com/" + strings.Repeat("a", 100), "https://example.com/a\nb",
	} {
		if _, err := normalizeWebsite(in); !errors.Is(err, ErrInvalidArgument) {
			t.Errorf("normalizeWebsite(%q) err = %v, want ErrInvalidArgument", in, err)
		}
	}
}

func TestUpdateLocationWebsite(t *testing.T) {
	svc, ctx := setup(t)
	p, err := svc.UpdateProfileFields(ctx, 1, ProfileUpdate{Location: ptr(" 台北 "), Website: ptr("example.com")})
	if err != nil || p.Location != "台北" || p.Website != "https://example.com" {
		t.Fatalf("update = %q %q, %v", p.Location, p.Website, err)
	}
	// 只改 bio 時其他欄位不變；空字串清除
	if p, _ = svc.UpdateProfileFields(ctx, 1, ProfileUpdate{Bio: ptr("hi")}); p.Location != "台北" {
		t.Errorf("location changed: %q", p.Location)
	}
	if p, _ = svc.UpdateProfileFields(ctx, 1, ProfileUpdate{Website: ptr("")}); p.Website != "" {
		t.Errorf("website not cleared: %q", p.Website)
	}
	if _, err := svc.UpdateProfileFields(ctx, 1, ProfileUpdate{Location: ptr(strings.Repeat("地", MaxLocationLen+1))}); !errors.Is(err, ErrInvalidArgument) {
		t.Errorf("long location: err = %v", err)
	}
}

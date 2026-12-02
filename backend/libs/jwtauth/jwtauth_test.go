package jwtauth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

type jwksServer struct {
	mu   sync.Mutex
	keys map[string]ed25519.PublicKey
	hits atomic.Int32
	*httptest.Server
}

func newJWKSServer(t *testing.T) *jwksServer {
	s := &jwksServer{keys: map[string]ed25519.PublicKey{}}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.hits.Add(1)
		s.mu.Lock()
		defer s.mu.Unlock()
		var out struct {
			Keys []map[string]string `json:"keys"`
		}
		for kid, k := range s.keys {
			out.Keys = append(out.Keys, map[string]string{
				"kty": "OKP", "crv": "Ed25519", "alg": "EdDSA", "use": "sig",
				"kid": kid, "x": base64.RawURLEncoding.EncodeToString(k),
			})
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *jwksServer) addKey(kid string) ed25519.PrivateKey {
	pub, priv, _ := ed25519.GenerateKey(nil)
	s.mu.Lock()
	s.keys[kid] = pub
	s.mu.Unlock()
	return priv
}

func sign(t *testing.T, priv ed25519.PrivateKey, kid string, mutate func(*jwt.RegisteredClaims)) string {
	return signVerified(t, priv, kid, false, mutate)
}

func signVerified(t *testing.T, priv ed25519.PrivateKey, kid string, verified bool, mutate func(*jwt.RegisteredClaims)) string {
	t.Helper()
	now := time.Now()
	c := jwt.RegisteredClaims{
		Subject:   "42",
		Issuer:    "twitterlike-auth",
		Audience:  jwt.ClaimStrings{"twitterlike"},
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)),
	}
	if mutate != nil {
		mutate(&c)
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodEdDSA, tokenClaims{RegisteredClaims: c, EmailVerified: verified})
	tok.Header["kid"] = kid
	s, err := tok.SignedString(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func newVerifier(url string) *Verifier {
	return NewVerifier(Config{JWKSURL: url, Issuer: "twitterlike-auth", Audience: "twitterlike"})
}

func TestVerify(t *testing.T) {
	srv := newJWKSServer(t)
	priv := srv.addKey("k1")
	v := newVerifier(srv.URL)
	ctx := context.Background()
	if err := v.refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if !v.Ready() {
		t.Fatal("not ready after refresh")
	}

	c, err := v.Verify(ctx, sign(t, priv, "k1", nil))
	if err != nil || c != (Claims{UserID: 42}) {
		t.Fatalf("Verify = %+v, %v", c, err)
	}
	c, err = v.Verify(ctx, signVerified(t, priv, "k1", true, nil))
	if err != nil || c != (Claims{UserID: 42, EmailVerified: true}) {
		t.Fatalf("Verify(verified) = %+v, %v", c, err)
	}

	_, otherPriv, _ := ed25519.GenerateKey(nil)
	bad := map[string]string{
		"expired":        sign(t, priv, "k1", func(c *jwt.RegisteredClaims) { c.ExpiresAt = jwt.NewNumericDate(time.Now().Add(-time.Hour)) }),
		"no exp":         sign(t, priv, "k1", func(c *jwt.RegisteredClaims) { c.ExpiresAt = nil }),
		"wrong audience": sign(t, priv, "k1", func(c *jwt.RegisteredClaims) { c.Audience = jwt.ClaimStrings{"other"} }),
		"wrong issuer":   sign(t, priv, "k1", func(c *jwt.RegisteredClaims) { c.Issuer = "evil" }),
		"bad subject":    sign(t, priv, "k1", func(c *jwt.RegisteredClaims) { c.Subject = "alice" }),
		"wrong key":      sign(t, otherPriv, "k1", nil),
		"garbage":        "not.a.jwt",
	}
	for name, tok := range bad {
		if _, err := v.Verify(ctx, tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}

	// alg=none 必須被拒
	none := jwt.NewWithClaims(jwt.SigningMethodNone, jwt.RegisteredClaims{Subject: "42"})
	none.Header["kid"] = "k1"
	s, _ := none.SignedString(jwt.UnsafeAllowNoneSignatureType)
	if _, err := v.Verify(ctx, s); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("alg none: err = %v", err)
	}
}

func TestUnknownKidTriggersRateLimitedRefetch(t *testing.T) {
	srv := newJWKSServer(t)
	srv.addKey("k1")
	v := newVerifier(srv.URL)
	now := time.Now()
	v.now = func() time.Time { return now }
	ctx := context.Background()
	if err := v.refresh(ctx); err != nil {
		t.Fatal(err)
	}

	// auth 換了新金鑰 k2
	priv2 := srv.addKey("k2")
	tok := sign(t, priv2, "k2", nil)

	// 剛抓過，限頻期間內不重抓 → 失敗
	if _, err := v.Verify(ctx, tok); err == nil {
		t.Fatal("expected failure within min refetch interval")
	}
	if got := srv.hits.Load(); got != 1 {
		t.Fatalf("jwks hits = %d, want 1", got)
	}

	// 超過限頻間隔後，未知 kid 觸發重抓 → 成功
	now = now.Add(11 * time.Second)
	if _, err := v.Verify(ctx, tok); err != nil {
		t.Fatalf("after refetch: %v", err)
	}
	if got := srv.hits.Load(); got != 2 {
		t.Fatalf("jwks hits = %d, want 2", got)
	}

	// 亂造的 kid 不會在限頻期間內反覆打 JWKS
	for range 50 {
		_, _ = v.Verify(ctx, sign(t, priv2, "bogus", nil))
	}
	if got := srv.hits.Load(); got != 2 {
		t.Fatalf("jwks hits after bogus kids = %d, want 2", got)
	}
}

func TestRefreshFailureKeepsOldKeys(t *testing.T) {
	srv := newJWKSServer(t)
	priv := srv.addKey("k1")
	v := newVerifier(srv.URL)
	now := time.Now()
	v.now = func() time.Time { return now }
	ctx := context.Background()
	if err := v.refresh(ctx); err != nil {
		t.Fatal(err)
	}
	srv.Close()
	now = now.Add(time.Minute)
	if err := v.refresh(ctx); err == nil {
		t.Fatal("expected refresh error with server down")
	}
	if _, err := v.Verify(ctx, sign(t, priv, "k1", nil)); err != nil {
		t.Fatalf("old key no longer works: %v", err)
	}
}

package google

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

type fakeGoogle struct {
	key *rsa.PrivateKey
	*httptest.Server
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	set := jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: key.Public(), KeyID: "g1", Algorithm: "RS256", Use: "sig"}}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(srv.Close)
	return &fakeGoogle{key: key, Server: srv}
}

func (f *fakeGoogle) sign(t *testing.T, claims jwt.MapClaims) string {
	t.Helper()
	base := jwt.MapClaims{
		"iss":            "https://accounts.google.com",
		"aud":            "web-client",
		"sub":            "1234567890",
		"email":          "alice@gmail.com",
		"email_verified": true,
		"name":           "Alice",
		"picture":        "https://example.com/a.png",
		"iat":            time.Now().Unix(),
		"exp":            time.Now().Add(time.Hour).Unix(),
	}
	for k, v := range claims {
		if v == nil {
			delete(base, k)
		} else {
			base[k] = v
		}
	}
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, base)
	tok.Header["kid"] = "g1"
	s, err := tok.SignedString(f.key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestVerify(t *testing.T) {
	g := newFakeGoogle(t)
	ctx := context.Background()
	v, err := NewVerifier(ctx, []string{"web-client", "ios-client"}, g.URL)
	if err != nil {
		t.Fatal(err)
	}

	c, err := v.Verify(ctx, g.sign(t, jwt.MapClaims{"nonce": "n1"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Claims{Subject: "1234567890", Email: "alice@gmail.com", EmailVerified: true, Name: "Alice", Picture: "https://example.com/a.png", Nonce: "n1"}
	if c != want {
		t.Fatalf("claims = %+v, want %+v", c, want)
	}

	ok := map[string]jwt.MapClaims{
		"issuer without scheme": {"iss": "accounts.google.com"},
		"ios client":            {"aud": "ios-client"},
		"email_verified string": {"email_verified": "true"},
	}
	for name, claims := range ok {
		if _, err := v.Verify(ctx, g.sign(t, claims)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	otherKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	forged := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss": Issuer, "aud": "web-client", "sub": "1", "exp": time.Now().Add(time.Hour).Unix(),
	})
	forged.Header["kid"] = "g1"
	forgedStr, _ := forged.SignedString(otherKey)

	bad := map[string]string{
		"wrong audience": g.sign(t, jwt.MapClaims{"aud": "someone-elses-app"}),
		"wrong issuer":   g.sign(t, jwt.MapClaims{"iss": "https://evil.example.com"}),
		"expired":        g.sign(t, jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}),
		"missing sub":    g.sign(t, jwt.MapClaims{"sub": nil}),
		"wrong key":      forgedStr,
		"garbage":        "a.b.c",
	}
	for name, tok := range bad {
		if _, err := v.Verify(ctx, tok); !errors.Is(err, ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}

func TestNewVerifierRequiresClientID(t *testing.T) {
	if _, err := NewVerifier(context.Background(), nil, ""); err == nil {
		t.Fatal("expected error without client ids")
	}
}

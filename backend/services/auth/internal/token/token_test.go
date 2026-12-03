package token

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func newIssuer(t *testing.T) *Issuer {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(nil)
	prevPub, _, _ := ed25519.GenerateKey(nil)
	iss, err := NewIssuer(IssuerConfig{
		Signing:  Key{ID: "k2", PrivateKey: priv},
		Previous: []PublicKey{{ID: "k1", Key: prevPub}},
		Issuer:   "twitterlike-auth",
		Audience: "twitterlike",
		TTL:      15 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	return iss
}

// keysFromJWKS 模擬 gateway：只靠 JWKS JSON 取得公鑰。
func keysFromJWKS(t *testing.T, raw []byte) map[string]ed25519.PublicKey {
	t.Helper()
	var set struct {
		Keys []struct{ Kty, Crv, X, Kid, Alg string }
	}
	if err := json.Unmarshal(raw, &set); err != nil {
		t.Fatal(err)
	}
	out := map[string]ed25519.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" || k.Alg != "EdDSA" {
			t.Fatalf("unexpected jwk %+v", k)
		}
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			t.Fatal(err)
		}
		out[k.Kid] = x
	}
	return out
}

func TestIssueVerifiableWithJWKS(t *testing.T) {
	iss := newIssuer(t)
	tok, exp, err := iss.Issue(12345, true, false)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := iss.JWKS()
	if err != nil {
		t.Fatal(err)
	}
	keys := keysFromJWKS(t, raw)
	if len(keys) != 2 {
		t.Fatalf("jwks has %d keys, want 2 (current + previous)", len(keys))
	}

	var claims Claims
	parsed, err := jwt.ParseWithClaims(tok, &claims, func(t *jwt.Token) (any, error) {
		return keys[t.Header["kid"].(string)], nil
	},
		jwt.WithValidMethods([]string{"EdDSA"}),
		jwt.WithIssuer("twitterlike-auth"),
		jwt.WithAudience("twitterlike"),
		jwt.WithExpirationRequired(),
	)
	if err != nil || !parsed.Valid {
		t.Fatalf("parse: %v", err)
	}
	if claims.Subject != "12345" || !claims.EmailVerified {
		t.Errorf("sub = %q, email_verified = %v", claims.Subject, claims.EmailVerified)
	}
	if !claims.ExpiresAt.Time.Equal(exp) {
		t.Errorf("exp = %v, returned %v", claims.ExpiresAt.Time, exp)
	}
}

func TestTamperedTokenRejected(t *testing.T) {
	iss := newIssuer(t)
	tok, _, _ := iss.Issue(1, false, false)
	raw, _ := iss.JWKS()
	keys := keysFromJWKS(t, raw)

	parts := strings.Split(tok, ".")
	claims, _ := base64.RawURLEncoding.DecodeString(parts[1])
	forged := strings.Replace(string(claims), `"sub":"1"`, `"sub":"2"`, 1)
	parts[1] = base64.RawURLEncoding.EncodeToString([]byte(forged))

	_, err := jwt.Parse(strings.Join(parts, "."), func(t *jwt.Token) (any, error) {
		return keys[t.Header["kid"].(string)], nil
	}, jwt.WithValidMethods([]string{"EdDSA"}))
	if err == nil {
		t.Fatal("tampered token verified")
	}
}

func TestParseSeed(t *testing.T) {
	seed := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, err := ParseSeed(seed); err != nil {
		t.Fatal(err)
	}
	if _, err := ParseSeed(base64.StdEncoding.EncodeToString(make([]byte, 31))); err == nil {
		t.Fatal("short seed accepted")
	}
}

func TestRefreshToken(t *testing.T) {
	a, ha, err := NewRefreshToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _, _ := NewRefreshToken()
	if a == b {
		t.Fatal("refresh tokens not random")
	}
	if string(HashRefreshToken(a)) != string(ha) {
		t.Fatal("hash mismatch")
	}
}

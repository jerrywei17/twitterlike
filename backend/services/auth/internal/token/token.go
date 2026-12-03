// Package token 簽發 access token（JWT, EdDSA）並提供 JWKS，
// 以及產生與雜湊不透明的 refresh token。
package token

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Key 是一把簽章金鑰。
type Key struct {
	ID         string // JWT header 的 kid
	PrivateKey ed25519.PrivateKey
}

// ParseSeed 從 base64（標準編碼）的 32 bytes Ed25519 seed 建立私鑰。
func ParseSeed(b64seed string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(b64seed)
	if err != nil {
		return nil, fmt.Errorf("token: decode seed: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("token: seed must be %d bytes, got %d", ed25519.SeedSize, len(seed))
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// PublicKey 是只用來驗章的公鑰（金鑰輪替時保留舊公鑰，讓尚未過期的 token 仍可驗證）。
type PublicKey struct {
	ID  string
	Key ed25519.PublicKey
}

type Issuer struct {
	signing  Key
	verify   []PublicKey // 含目前簽章金鑰的公鑰
	issuer   string
	audience string
	ttl      time.Duration
	now      func() time.Time
}

type IssuerConfig struct {
	Signing  Key
	Previous []PublicKey // 輪替前的舊公鑰，只發布在 JWKS
	Issuer   string
	Audience string
	TTL      time.Duration
}

func NewIssuer(c IssuerConfig) (*Issuer, error) {
	if c.Signing.ID == "" || len(c.Signing.PrivateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("token: signing key id and private key are required")
	}
	if c.TTL <= 0 {
		return nil, errors.New("token: ttl must be positive")
	}
	verify := append([]PublicKey{{
		ID:  c.Signing.ID,
		Key: c.Signing.PrivateKey.Public().(ed25519.PublicKey),
	}}, c.Previous...)
	return &Issuer{
		signing:  c.Signing,
		verify:   verify,
		issuer:   c.Issuer,
		audience: c.Audience,
		ttl:      c.TTL,
		now:      time.Now,
	}, nil
}

// Claims 是 access token 的內容。
type Claims struct {
	jwt.RegisteredClaims
	// email 是否已驗證（OIDC 標準 claim 名稱）。未驗證的帳號只能讀取。
	EmailVerified bool `json:"email_verified"`
	// 管理者；false 時省略。
	Admin bool `json:"admin,omitempty"`
}

// Issue 簽發 access token，sub = userID。
func (i *Issuer) Issue(userID int64, emailVerified, admin bool) (string, time.Time, error) {
	now := i.now()
	exp := now.Add(i.ttl)
	jti := make([]byte, 16)
	if _, err := rand.Read(jti); err != nil {
		return "", time.Time{}, err
	}
	t := jwt.NewWithClaims(jwt.SigningMethodEdDSA, Claims{
		RegisteredClaims: jwt.RegisteredClaims{
			Subject:   strconv.FormatInt(userID, 10),
			Issuer:    i.issuer,
			Audience:  jwt.ClaimStrings{i.audience},
			IssuedAt:  jwt.NewNumericDate(now),
			NotBefore: jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(exp),
			ID:        base64.RawURLEncoding.EncodeToString(jti),
		},
		EmailVerified: emailVerified,
		Admin:         admin,
	})
	t.Header["kid"] = i.signing.ID
	s, err := t.SignedString(i.signing.PrivateKey)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("token: sign: %w", err)
	}
	// JWT 的 exp 精度為秒；回傳與 token 內一致的時間。
	return s, exp.Truncate(time.Second), nil
}

// JWKS 回傳 RFC 7517 JSON Web Key Set（RFC 8037 OKP / Ed25519）。
func (i *Issuer) JWKS() ([]byte, error) {
	type jwk struct {
		Kty string `json:"kty"`
		Crv string `json:"crv"`
		X   string `json:"x"`
		Kid string `json:"kid"`
		Alg string `json:"alg"`
		Use string `json:"use"`
	}
	keys := make([]jwk, len(i.verify))
	for n, k := range i.verify {
		keys[n] = jwk{
			Kty: "OKP", Crv: "Ed25519", Alg: "EdDSA", Use: "sig",
			Kid: k.ID,
			X:   base64.RawURLEncoding.EncodeToString(k.Key),
		}
	}
	return json.Marshal(struct {
		Keys []jwk `json:"keys"`
	}{keys})
}

// NewRefreshToken 產生 256-bit 隨機 refresh token，回傳明文（給客戶端）與雜湊（存 DB）。
func NewRefreshToken() (plain string, hash []byte, err error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", nil, err
	}
	plain = base64.RawURLEncoding.EncodeToString(b)
	return plain, HashRefreshToken(plain), nil
}

// HashRefreshToken 回傳 refresh token 的 SHA-256。token 本身有 256-bit 熵，不需要加鹽或慢雜湊。
func HashRefreshToken(plain string) []byte {
	h := sha256.Sum256([]byte(plain))
	return h[:]
}

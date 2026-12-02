// Package google 驗證 Google 簽發的 ID token（OpenID Connect）。
package google

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/coreos/go-oidc/v3/oidc"
)

const (
	Issuer         = "https://accounts.google.com" // 也接受 "accounts.google.com"（go-oidc 內建處理）
	DefaultJWKSURL = "https://www.googleapis.com/oauth2/v3/certs"
)

var ErrInvalidToken = errors.New("google: invalid id token")

// Claims 是登入需要的 ID token 欄位。
type Claims struct {
	Subject       string // Google 帳號的穩定 ID；email 可能變更，識別一律用 Subject
	Email         string
	EmailVerified bool
	Name          string
	Picture       string
	Nonce         string
}

type Verifier struct {
	v         *oidc.IDTokenVerifier
	clientIDs []string
}

// NewVerifier 建立驗證器。clientIDs 是我們在 Google Cloud 建立的 OAuth client ID
// （Web、iOS、Android 各一個），ID token 的 aud 必須是其中之一。
// ctx 用於背景抓取 Google 公鑰，必須與服務同壽命（不可傳 request context）。
func NewVerifier(ctx context.Context, clientIDs []string, jwksURL string) (*Verifier, error) {
	if len(clientIDs) == 0 {
		return nil, errors.New("google: at least one client id is required")
	}
	if jwksURL == "" {
		jwksURL = DefaultJWKSURL
	}
	keys := oidc.NewRemoteKeySet(ctx, jwksURL)
	return &Verifier{
		v: oidc.NewVerifier(Issuer, keys, &oidc.Config{
			// aud 由我們自己比對多個 client ID。
			SkipClientIDCheck:    true,
			SupportedSigningAlgs: []string{oidc.RS256},
		}),
		clientIDs: clientIDs,
	}, nil
}

// Verify 驗證簽章、issuer、有效期限與 audience，回傳 claims。
func (g *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	tok, err := g.v.Verify(ctx, raw)
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if !slices.ContainsFunc(tok.Audience, func(a string) bool { return slices.Contains(g.clientIDs, a) }) {
		return Claims{}, fmt.Errorf("%w: unexpected audience %v", ErrInvalidToken, tok.Audience)
	}
	var c struct {
		Email         string    `json:"email"`
		EmailVerified boolOrStr `json:"email_verified"`
		Name          string    `json:"name"`
		Picture       string    `json:"picture"`
	}
	if err := tok.Claims(&c); err != nil {
		return Claims{}, fmt.Errorf("%w: claims: %v", ErrInvalidToken, err)
	}
	if tok.Subject == "" {
		return Claims{}, fmt.Errorf("%w: missing sub", ErrInvalidToken)
	}
	return Claims{
		Subject:       tok.Subject,
		Email:         c.Email,
		EmailVerified: bool(c.EmailVerified),
		Name:          c.Name,
		Picture:       c.Picture,
		Nonce:         tok.Nonce,
	}, nil
}

// boolOrStr 接受 true 或 "true"（Google 早期以字串表示 email_verified）。
type boolOrStr bool

func (b *boolOrStr) UnmarshalJSON(data []byte) error {
	var v bool
	if err := json.Unmarshal(data, &v); err == nil {
		*b = boolOrStr(v)
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	*b = s == "true"
	return nil
}

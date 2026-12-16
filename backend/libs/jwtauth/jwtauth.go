// Package jwtauth 驗證 auth 服務簽發的 access token（EdDSA JWT），
// 公鑰從 auth 的 JWKS 取得並快取。給 gateway / mobile-bff 使用。
package jwtauth

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var (
	ErrInvalidToken = errors.New("jwtauth: invalid token")
	ErrNoKeys       = errors.New("jwtauth: signing keys not loaded")
)

type Config struct {
	JWKSURL  string
	Issuer   string
	Audience string
	// 定期重新抓取 JWKS 的間隔，預設 5 分鐘。
	RefreshInterval time.Duration
	// 遇到未知 kid 時立即重抓，但兩次重抓至少間隔這麼久（防止以亂造 kid 打爆 auth），預設 10 秒。
	MinRefetchInterval time.Duration
	HTTPClient         *http.Client
}

type Verifier struct {
	cfg    Config
	parser *jwt.Parser

	mu        sync.RWMutex
	keys      map[string]ed25519.PublicKey
	lastFetch time.Time

	fetchMu sync.Mutex // 同一時間只有一個 goroutine 在抓 JWKS
	now     func() time.Time
}

func NewVerifier(cfg Config) *Verifier {
	if cfg.RefreshInterval == 0 {
		cfg.RefreshInterval = 5 * time.Minute
	}
	if cfg.MinRefetchInterval == 0 {
		cfg.MinRefetchInterval = 10 * time.Second
	}
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = &http.Client{Timeout: 5 * time.Second}
	}
	return &Verifier{
		cfg: cfg,
		parser: jwt.NewParser(
			jwt.WithValidMethods([]string{"EdDSA"}),
			jwt.WithIssuer(cfg.Issuer),
			jwt.WithAudience(cfg.Audience),
			jwt.WithExpirationRequired(),
			jwt.WithIssuedAt(),
			jwt.WithLeeway(30*time.Second),
		),
		now: time.Now,
	}
}

// Run 啟動時抓一次 JWKS，之後定期更新，直到 ctx 取消。抓取失敗會記錄並保留舊的公鑰。
func (v *Verifier) Run(ctx context.Context) error {
	t := time.NewTicker(v.cfg.RefreshInterval)
	defer t.Stop()
	retry := time.NewTimer(0)
	defer retry.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-retry.C:
		case <-t.C:
		}
		if err := v.refresh(ctx); err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "jwks refresh failed", "url", v.cfg.JWKSURL, "err", err)
			if !v.Ready() {
				retry.Reset(2 * time.Second) // 還沒有任何公鑰時快速重試
			}
		}
	}
}

// Ready 回報是否已載入公鑰（readiness 用）。
func (v *Verifier) Ready() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return len(v.keys) > 0
}

// Check 是 server.Check 形式的 readiness 檢查。
func (v *Verifier) Check(context.Context) error {
	if !v.Ready() {
		return ErrNoKeys
	}
	return nil
}

// Claims 是驗證通過的 access token 內容。
type Claims struct {
	UserID int64
	// 未驗證 email 的帳號只能讀取；缺少此 claim 的舊 token 視為未驗證。
	EmailVerified bool
	// 管理者（管理後台的 API）。
	Admin bool
}

type tokenClaims struct {
	jwt.RegisteredClaims
	EmailVerified bool `json:"email_verified"`
	Admin         bool `json:"admin,omitempty"`
}

// Verify 驗證 token 並回傳其內容。
func (v *Verifier) Verify(ctx context.Context, raw string) (Claims, error) {
	var claims tokenClaims
	_, err := v.parser.ParseWithClaims(raw, &claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		if kid == "" {
			return nil, errors.New("missing kid")
		}
		return v.key(ctx, kid)
	})
	if err != nil {
		return Claims{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	id, err := strconv.ParseInt(claims.Subject, 10, 64)
	if err != nil || id <= 0 {
		return Claims{}, fmt.Errorf("%w: bad subject", ErrInvalidToken)
	}
	return Claims{UserID: id, EmailVerified: claims.EmailVerified, Admin: claims.Admin}, nil
}

func (v *Verifier) key(ctx context.Context, kid string) (ed25519.PublicKey, error) {
	v.mu.RLock()
	k, ok := v.keys[kid]
	v.mu.RUnlock()
	if ok {
		return k, nil
	}
	// 未知 kid：可能是 auth 剛換金鑰，限頻重抓一次。
	v.mu.RLock()
	tooSoon := v.now().Sub(v.lastFetch) < v.cfg.MinRefetchInterval
	v.mu.RUnlock()
	if !tooSoon {
		if err := v.refresh(ctx); err != nil {
			slog.WarnContext(ctx, "jwks refetch for unknown kid failed", "kid", kid, "err", err)
		}
		v.mu.RLock()
		k, ok = v.keys[kid]
		v.mu.RUnlock()
		if ok {
			return k, nil
		}
	}
	return nil, fmt.Errorf("unknown kid %q", kid)
}

func (v *Verifier) refresh(ctx context.Context) error {
	v.fetchMu.Lock()
	defer v.fetchMu.Unlock()

	// 等鎖期間別人可能剛抓完。
	v.mu.RLock()
	fresh := !v.lastFetch.IsZero() && v.now().Sub(v.lastFetch) < v.cfg.MinRefetchInterval && len(v.keys) > 0
	v.mu.RUnlock()
	if fresh {
		return nil
	}

	keys, err := v.fetch(ctx)
	v.mu.Lock()
	v.lastFetch = v.now()
	if err == nil {
		v.keys = keys
	}
	v.mu.Unlock()
	return err
}

func (v *Verifier) fetch(ctx context.Context) (map[string]ed25519.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, v.cfg.JWKSURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := v.cfg.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("jwks: status %d", resp.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kty, Crv, X, Kid, Alg, Use string
		} `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&set); err != nil {
		return nil, fmt.Errorf("jwks: decode: %w", err)
	}
	keys := make(map[string]ed25519.PublicKey, len(set.Keys))
	for _, k := range set.Keys {
		if k.Kty != "OKP" || k.Crv != "Ed25519" || k.Kid == "" || (k.Use != "" && k.Use != "sig") {
			continue
		}
		x, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(x) != ed25519.PublicKeySize {
			continue
		}
		keys[k.Kid] = x
	}
	if len(keys) == 0 {
		return nil, errors.New("jwks: no usable keys")
	}
	return keys, nil
}

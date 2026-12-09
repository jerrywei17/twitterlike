// Package rpcclient 提供服務間呼叫用的 HTTP client（明文 HTTP/2，內部網路）。
package rpcclient

import (
	"net/http"
	"time"
)

// H2CTransport 以明文 HTTP/2 連線內部服務。
func H2CTransport() *http.Transport {
	var p http.Protocols
	p.SetUnencryptedHTTP2(true)
	return &http.Transport{
		Protocols:           &p,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
	}
}

// NewHTTPClient 回傳給 Connect client 使用的 http.Client。
// timeout 是每次呼叫的上限；呼叫端的 context 截止時間較短時以 context 為準。
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Transport: H2CTransport(), Timeout: timeout}
}

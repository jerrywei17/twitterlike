package storage

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

// MaxPresignExpiry 是 SigV4 簽章網址的最長有效期。
const MaxPresignExpiry = 7 * 24 * time.Hour

// getSigner 以 AWS Signature V4（query string）簽出 GET 網址，網址為 path-style（<endpoint>/<bucket>/<key>）。
// minio-go 的 Presign 一律以當下時間簽章，每次的網址都不同；這裡可指定簽章時間，讓同一時段內的網址相同、瀏覽器可以快取。
type getSigner struct {
	base, host, region   string
	accessKey, secretKey string
}

// PresignGet 簽出在 signedAt 之後 expires 內可讀取 key 的網址（客戶端看到的位址）。
// signedAt 相同時網址相同；signedAt 不可晚於現在（儲存服務會拒絕未來的簽章時間）。
func (s *Storage) PresignGet(key string, signedAt time.Time, expires time.Duration) (string, error) {
	return s.signer.presignGet(s.bucketFor(key), key, signedAt, expires)
}

func (g getSigner) presignGet(bucket, key string, signedAt time.Time, expires time.Duration) (string, error) {
	if expires <= 0 || expires > MaxPresignExpiry {
		return "", fmt.Errorf("presign: expires must be in (0, %s]", MaxPresignExpiry)
	}
	t := signedAt.UTC()
	amzDate := t.Format("20060102T150405Z")
	scope := t.Format("20060102") + "/" + g.region + "/s3/aws4_request"
	path := "/" + uriEncode(bucket, false) + "/" + uriEncode(key, false)

	q := url.Values{}
	q.Set("X-Amz-Algorithm", "AWS4-HMAC-SHA256")
	q.Set("X-Amz-Credential", g.accessKey+"/"+scope)
	q.Set("X-Amz-Date", amzDate)
	q.Set("X-Amz-Expires", strconv.FormatInt(int64(expires/time.Second), 10))
	q.Set("X-Amz-SignedHeaders", "host")
	query := canonicalQuery(q)

	canonical := strings.Join([]string{
		"GET", path, query,
		"host:" + g.host + "\n", // 標頭區塊以換行結束
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")
	sum := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + amzDate + "\n" + scope + "\n" + hex.EncodeToString(sum[:])

	k := hmacSHA256([]byte("AWS4"+g.secretKey), t.Format("20060102"))
	k = hmacSHA256(k, g.region)
	k = hmacSHA256(k, "s3")
	k = hmacSHA256(k, "aws4_request")
	sig := hex.EncodeToString(hmacSHA256(k, toSign))
	return g.base + path + "?" + query + "&X-Amz-Signature=" + sig, nil
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// canonicalQuery 依 key 排序，key 與值都以 uriEncode 編碼（url.Values.Encode 會把空白編成 +，不符合 SigV4）。
func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys) // 依位元組排序
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, uriEncode(k, true)+"="+uriEncode(q.Get(k), true))
	}
	return strings.Join(parts, "&")
}

// uriEncode 是 SigV4 的 URI 編碼：只保留 A–Z a–z 0–9 - _ . ~；路徑中的 / 不編碼（encodeSlash 為 false 時）。
func uriEncode(s string, encodeSlash bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == '/' && !encodeSlash:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

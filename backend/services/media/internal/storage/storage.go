// Package storage 包裝 S3 相容的物件儲存（本機 MinIO）。
package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"github.com/minio/minio-go/v7/pkg/lifecycle"
)

var (
	ErrNotFound = errors.New("object not found")
	ErrTooLarge = errors.New("object too large")
)

type Config struct {
	// 服務連線用的位址，例如 http://localhost:9000。
	Endpoint string `env:"S3_ENDPOINT,required"`
	// 簽給客戶端上傳的位址（客戶端看到的物件儲存位址）；未設定時同 S3_ENDPOINT。
	PublicEndpoint string `env:"S3_PUBLIC_ENDPOINT"`
	Region         string `env:"S3_REGION" envDefault:"us-east-1"`
	AccessKey      string `env:"S3_ACCESS_KEY,required"`
	SecretKey      string `env:"S3_SECRET_KEY,required,unset"`
	// 私人物件與未分類物件放的 bucket。
	Bucket string `env:"S3_BUCKET" envDefault:"media"`
	// 公開物件（New 的 publicPrefixes 底下）放的 bucket；未設定時全部放 Bucket，
	// 以 bucket policy 只公開這些前綴（本機 MinIO）。GCS 這類只能整個 bucket 設權限的儲存服務要另開一個公開 bucket。
	PublicBucket string `env:"S3_PUBLIC_BUCKET"`
}

type Storage struct {
	c       *minio.Client
	presign *minio.Client
	bucket  string
	// 空字串表示不拆 bucket。
	publicBucket   string
	publicPrefixes []string
	// 簽私有檔讀取網址用（PresignGet）。
	signer getSigner
}

// New 建立 Storage；publicPrefixes 底下的物件可公開讀取（有 PublicBucket 時放在那裡）。
func New(cfg Config, publicPrefixes ...string) (*Storage, error) {
	c, err := newClient(cfg, cfg.Endpoint)
	if err != nil {
		return nil, err
	}
	presign := c
	if cfg.PublicEndpoint != "" && cfg.PublicEndpoint != cfg.Endpoint {
		if presign, err = newClient(cfg, cfg.PublicEndpoint); err != nil {
			return nil, err
		}
	}
	public := cfg.PublicEndpoint
	if public == "" {
		public = cfg.Endpoint
	}
	u, err := url.Parse(public)
	if err != nil {
		return nil, fmt.Errorf("invalid S3 endpoint %q", public)
	}
	publicBucket := cfg.PublicBucket
	if publicBucket == cfg.Bucket {
		publicBucket = ""
	}
	return &Storage{
		c: c, presign: presign, bucket: cfg.Bucket,
		publicBucket: publicBucket, publicPrefixes: publicPrefixes,
		signer: getSigner{
			base: u.Scheme + "://" + u.Host, host: u.Host,
			region: cfg.Region, accessKey: cfg.AccessKey, secretKey: cfg.SecretKey,
		},
	}, nil
}

// bucketFor 回傳 key 所在的 bucket：拆 bucket 時公開前綴放公開 bucket，其餘（含未分類）放私人 bucket。
func (s *Storage) bucketFor(key string) string {
	if s.publicBucket != "" && s.isPublic(key) {
		return s.publicBucket
	}
	return s.bucket
}

func (s *Storage) isPublic(key string) bool {
	for _, p := range s.publicPrefixes {
		if strings.HasPrefix(key, p) {
			return true
		}
	}
	return false
}

// buckets 回傳用到的所有 bucket。
func (s *Storage) buckets() []string {
	if s.publicBucket == "" {
		return []string{s.bucket}
	}
	return []string{s.bucket, s.publicBucket}
}

func newClient(cfg Config, endpoint string) (*minio.Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("invalid S3 endpoint %q", endpoint)
	}
	// 指定 Region：簽章時不必先向儲存服務查詢 bucket 所在區域（簽給客戶端的位址服務本身可能連不到）。
	return minio.New(u.Host, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: u.Scheme == "https",
		Region: cfg.Region,
	})
}

// Upload 是簽好的上傳表單。
type Upload struct {
	URL    string
	Fields map[string]string
}

// PresignPost 簽出只能上傳到 key、大小在 1..maxBytes 之間、在 expires 前有效的 POST 表單。
func (s *Storage) PresignPost(ctx context.Context, key string, maxBytes int64, expires time.Time) (Upload, error) {
	p := minio.NewPostPolicy()
	for _, err := range []error{
		p.SetBucket(s.bucketFor(key)),
		p.SetKey(key),
		p.SetExpires(expires),
		p.SetContentLengthRange(1, maxBytes),
	} {
		if err != nil {
			return Upload{}, fmt.Errorf("post policy: %w", err)
		}
	}
	u, fields, err := s.presign.PresignedPostPolicy(ctx, p)
	if err != nil {
		return Upload{}, fmt.Errorf("presign post: %w", err)
	}
	return Upload{URL: u.String(), Fields: fields}, nil
}

// Get 讀取整個物件；不存在回傳 ErrNotFound，超過 maxBytes 回傳 ErrTooLarge。
func (s *Storage) Get(ctx context.Context, key string, maxBytes int64) ([]byte, error) {
	obj, err := s.c.GetObject(ctx, s.bucketFor(key), key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s.mapErr(err)
	}
	defer func() { _ = obj.Close() }()
	data, err := io.ReadAll(io.LimitReader(obj, maxBytes+1))
	if err != nil {
		return nil, s.mapErr(err)
	}
	if int64(len(data)) > maxBytes {
		return nil, ErrTooLarge
	}
	return data, nil
}

func (s *Storage) Put(ctx context.Context, key string, data []byte, contentType, cacheControl string) error {
	_, err := s.c.PutObject(ctx, s.bucketFor(key), key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
		ContentType:  contentType,
		CacheControl: cacheControl,
	})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Size 回傳物件大小；不存在回傳 ErrNotFound。
func (s *Storage) Size(ctx context.Context, key string) (int64, error) {
	info, err := s.c.StatObject(ctx, s.bucketFor(key), key, minio.StatObjectOptions{})
	if err != nil {
		return 0, s.mapErr(err)
	}
	return info.Size, nil
}

// Download 把物件寫到本機檔案 path（大檔不經過記憶體）；不存在回傳 ErrNotFound。
func (s *Storage) Download(ctx context.Context, key, path string) error {
	if err := s.c.FGetObject(ctx, s.bucketFor(key), key, path, minio.GetObjectOptions{}); err != nil {
		return s.mapErr(err)
	}
	return nil
}

// PutFile 上傳本機檔案。
func (s *Storage) PutFile(ctx context.Context, key, path, contentType, cacheControl string) error {
	_, err := s.c.FPutObject(ctx, s.bucketFor(key), key, path, minio.PutObjectOptions{ContentType: contentType, CacheControl: cacheControl})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Remove 刪除物件；不存在的視為成功。
func (s *Storage) Remove(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := s.c.RemoveObject(ctx, s.bucketFor(k), k, minio.RemoveObjectOptions{}); err != nil && !errors.Is(s.mapErr(err), ErrNotFound) {
			return fmt.Errorf("remove %s: %w", k, err)
		}
	}
	return nil
}

// Ping 確認儲存服務可連線且 bucket 存在（readiness）。
func (s *Storage) Ping(ctx context.Context) error {
	for _, b := range s.buckets() {
		ok, err := s.c.BucketExists(ctx, b)
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("bucket %q does not exist", b)
		}
	}
	return nil
}

// EnsureBucket 建立 bucket（已存在則略過）：公開前綴底下可公開讀取（拆 bucket 時整個公開 bucket 可讀），
// 私人 bucket 中 tempPrefix 底下的物件 1 天後自動刪除。
// 給本機開發與測試用；正式環境的 bucket、權限與 CDN 由基礎設施設定。
func (s *Storage) EnsureBucket(ctx context.Context, tempPrefix string) error {
	for _, b := range s.buckets() {
		if err := s.makeBucket(ctx, b); err != nil {
			return err
		}
	}
	publicBucket, prefixes := s.bucket, s.publicPrefixes
	if s.publicBucket != "" {
		publicBucket, prefixes = s.publicBucket, []string{""}
	}
	if len(prefixes) > 0 {
		resources := make([]string, len(prefixes))
		for i, p := range prefixes {
			resources[i] = fmt.Sprintf("arn:aws:s3:::%s/%s*", publicBucket, p)
		}
		res, err := json.Marshal(resources)
		if err != nil {
			return err
		}
		policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":%s}]}`, res)
		if err := s.c.SetBucketPolicy(ctx, publicBucket, policy); err != nil {
			return fmt.Errorf("set bucket policy: %w", err)
		}
	}
	lc := lifecycle.NewConfiguration()
	lc.Rules = []lifecycle.Rule{{
		ID:         "expire-temp",
		Status:     "Enabled",
		RuleFilter: lifecycle.Filter{Prefix: tempPrefix},
		Expiration: lifecycle.Expiration{Days: 1},
	}}
	if err := s.c.SetBucketLifecycle(ctx, s.bucketFor(tempPrefix), lc); err != nil {
		return fmt.Errorf("set bucket lifecycle: %w", err)
	}
	return nil
}

func (s *Storage) makeBucket(ctx context.Context, name string) error {
	ok, err := s.c.BucketExists(ctx, name)
	if err != nil {
		return fmt.Errorf("bucket exists: %w", err)
	}
	if ok {
		return nil
	}
	// 已經是自己的：其他副本同時建立，或 client 在連線中斷後重試了已成功的請求。
	if err := s.c.MakeBucket(ctx, name, minio.MakeBucketOptions{}); err != nil &&
		minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
		return fmt.Errorf("make bucket %s: %w", name, err)
	}
	return nil
}

func (s *Storage) mapErr(err error) error {
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return err
}

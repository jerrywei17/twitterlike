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
	Bucket         string `env:"S3_BUCKET" envDefault:"media"`
}

type Storage struct {
	c       *minio.Client
	presign *minio.Client
	bucket  string
	// 簽私有檔讀取網址用（PresignGet）。
	signer getSigner
}

func New(cfg Config) (*Storage, error) {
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
	return &Storage{c: c, presign: presign, bucket: cfg.Bucket, signer: getSigner{
		base: u.Scheme + "://" + u.Host, host: u.Host, bucket: cfg.Bucket,
		region: cfg.Region, accessKey: cfg.AccessKey, secretKey: cfg.SecretKey,
	}}, nil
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
		p.SetBucket(s.bucket),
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
	obj, err := s.c.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, s.mapErr(err)
	}
	defer obj.Close()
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
	_, err := s.c.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{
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
	info, err := s.c.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		return 0, s.mapErr(err)
	}
	return info.Size, nil
}

// Download 把物件寫到本機檔案 path（大檔不經過記憶體）；不存在回傳 ErrNotFound。
func (s *Storage) Download(ctx context.Context, key, path string) error {
	if err := s.c.FGetObject(ctx, s.bucket, key, path, minio.GetObjectOptions{}); err != nil {
		return s.mapErr(err)
	}
	return nil
}

// PutFile 上傳本機檔案。
func (s *Storage) PutFile(ctx context.Context, key, path, contentType, cacheControl string) error {
	_, err := s.c.FPutObject(ctx, s.bucket, key, path, minio.PutObjectOptions{ContentType: contentType, CacheControl: cacheControl})
	if err != nil {
		return fmt.Errorf("put %s: %w", key, err)
	}
	return nil
}

// Remove 刪除物件；不存在的視為成功。
func (s *Storage) Remove(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := s.c.RemoveObject(ctx, s.bucket, k, minio.RemoveObjectOptions{}); err != nil && !errors.Is(s.mapErr(err), ErrNotFound) {
			return fmt.Errorf("remove %s: %w", k, err)
		}
	}
	return nil
}

// Ping 確認儲存服務可連線且 bucket 存在（readiness）。
func (s *Storage) Ping(ctx context.Context) error {
	ok, err := s.c.BucketExists(ctx, s.bucket)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("bucket %q does not exist", s.bucket)
	}
	return nil
}

// EnsureBucket 建立 bucket（已存在則略過），設定 publicPrefixes 底下可公開讀取、tempPrefix 底下的物件 1 天後自動刪除。
// 給本機開發與測試用；正式環境的 bucket、權限與 CDN 由基礎設施設定。
func (s *Storage) EnsureBucket(ctx context.Context, tempPrefix string, publicPrefixes ...string) error {
	ok, err := s.c.BucketExists(ctx, s.bucket)
	if err != nil {
		return fmt.Errorf("bucket exists: %w", err)
	}
	if !ok {
		// 已經是自己的：其他副本同時建立，或 client 在連線中斷後重試了已成功的請求。
		if err := s.c.MakeBucket(ctx, s.bucket, minio.MakeBucketOptions{}); err != nil &&
			minio.ToErrorResponse(err).Code != "BucketAlreadyOwnedByYou" {
			return fmt.Errorf("make bucket: %w", err)
		}
	}
	resources := make([]string, len(publicPrefixes))
	for i, p := range publicPrefixes {
		resources[i] = fmt.Sprintf("arn:aws:s3:::%s/%s*", s.bucket, p)
	}
	res, err := json.Marshal(resources)
	if err != nil {
		return err
	}
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["s3:GetObject"],"Resource":%s}]}`, res)
	if err := s.c.SetBucketPolicy(ctx, s.bucket, policy); err != nil {
		return fmt.Errorf("set bucket policy: %w", err)
	}
	lc := lifecycle.NewConfiguration()
	lc.Rules = []lifecycle.Rule{{
		ID:         "expire-temp",
		Status:     "Enabled",
		RuleFilter: lifecycle.Filter{Prefix: tempPrefix},
		Expiration: lifecycle.Expiration{Days: 1},
	}}
	if err := s.c.SetBucketLifecycle(ctx, s.bucket, lc); err != nil {
		return fmt.Errorf("set bucket lifecycle: %w", err)
	}
	return nil
}

func (s *Storage) mapErr(err error) error {
	if minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return fmt.Errorf("%w: %v", ErrNotFound, err)
	}
	return err
}

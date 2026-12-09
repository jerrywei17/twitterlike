// Package s3test 在整合測試中提供 MinIO（S3 相容物件儲存）。
//
// 同一個測試執行檔只啟動一個 MinIO 容器，每個測試以 Bucket 取得自己的 bucket 名稱來隔離
// （理由同 pgtest：每個測試各開一個容器，整包測試平行跑時 Docker 來不及啟動）。
// 容器在測試行程結束後由 testcontainers 的 Ryuk 回收。
package s3test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// 官方映像已不再發布；Bitnami 凍結的舊版建置，鎖定版本（與 workspace docker-compose 相同）。
	image     = "bitnamilegacy/minio:2025.7.23-debian-12-r5"
	AccessKey = "minioadmin"
	SecretKey = "minioadmin"
)

var (
	startOnce sync.Once
	endpoint  string
	startErr  error
	seq       atomic.Int64
)

// New 回傳共用 MinIO 的 endpoint（例如 http://127.0.0.1:32768）；第一次呼叫時啟動容器。
// 測試之間以 Bucket 隔離。設定 -short 時跳過。
func New(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	startOnce.Do(func() { endpoint, startErr = start(context.Background()) })
	if startErr != nil {
		t.Fatalf("start minio: %v", startErr)
	}
	return endpoint
}

// Bucket 回傳這個測試專用、尚未建立的 bucket 名稱。
func Bucket(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("test-%d", seq.Add(1))
}

func start(ctx context.Context) (string, error) {
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			Env:          map[string]string{"MINIO_ROOT_USER": AccessKey, "MINIO_ROOT_PASSWORD": SecretKey},
			ExposedPorts: []string{"9000/tcp"},
			WaitingFor:   wait.ForHTTP("/minio/health/ready").WithPort("9000/tcp").WithStartupTimeout(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		if ctr != nil {
			_ = ctr.Terminate(ctx)
		}
		return "", err
	}
	return ctr.PortEndpoint(ctx, "9000/tcp", "http")
}

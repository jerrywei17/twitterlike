// Package s3test 在整合測試中啟動一次性的 MinIO（S3 相容物件儲存）。
package s3test

import (
	"context"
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

// New 啟動 MinIO 並回傳 endpoint（例如 http://127.0.0.1:32768）；測試結束時自動清理。設定 -short 時跳過。
func New(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	ctx := context.Background()
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			Env:          map[string]string{"MINIO_ROOT_USER": AccessKey, "MINIO_ROOT_PASSWORD": SecretKey},
			ExposedPorts: []string{"9000/tcp"},
			WaitingFor:   wait.ForHTTP("/minio/health/ready").WithPort("9000/tcp").WithStartupTimeout(time.Minute),
		},
		Started: true,
	})
	testcontainers.CleanupContainer(t, ctr)
	if err != nil {
		t.Fatalf("start minio: %v", err)
	}
	endpoint, err := ctr.PortEndpoint(ctx, "9000/tcp", "http")
	if err != nil {
		t.Fatal(err)
	}
	return endpoint
}

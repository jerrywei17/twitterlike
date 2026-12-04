// Package redistest 在整合測試中提供 Redis。
//
// 同一個測試執行檔只啟動一個 Redis 容器（理由同 pgtest：每個測試各開一個容器，整包測試平行跑時
// Docker 來不及啟動）。Redis 沒有適合的隔離單位（FLUSHALL 與 pub/sub channel 不分 DB），因此改為
// 讓使用 Redis 的測試輪流使用：New 清空資料後交給測試，直到測試結束才交給下一個測試。
// 同一個執行檔內使用 Redis 的測試即使標了 t.Parallel 也會依序執行。
// 容器在測試行程結束後由 testcontainers 的 Ryuk 回收。
package redistest

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const image = "redis:7" // 與 workspace docker-compose 相同

var (
	startOnce sync.Once
	addr      string
	startErr  error

	turn  = make(chan struct{}, 1) // 持有者才能使用 Redis
	mu    sync.Mutex
	owner *testing.T
)

// New 回傳連到共用 Redis、資料已清空的 client；同一時間只有一個測試能使用，測試結束時交還。
// 每個測試只能呼叫一次。設定 -short 時跳過。
func New(t *testing.T) *redis.Client {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	mu.Lock()
	if owner == t {
		mu.Unlock()
		t.Fatal("redistest.New: call it once per test and share the client")
	}
	mu.Unlock()

	ctx := context.Background()
	startOnce.Do(func() { addr, startErr = start(ctx) })
	if startErr != nil {
		t.Fatalf("start redis: %v", startErr)
	}

	turn <- struct{}{}
	mu.Lock()
	owner = t
	mu.Unlock()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	t.Cleanup(func() {
		_ = rdb.Close()
		mu.Lock()
		owner = nil
		mu.Unlock()
		<-turn
	})
	if err := rdb.FlushAll(ctx).Err(); err != nil {
		t.Fatalf("flush redis: %v", err)
	}
	return rdb
}

func start(ctx context.Context) (string, error) {
	ctr, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image:        image,
			ExposedPorts: []string{"6379/tcp"},
			// 只等 log 不夠：負載高時 host 端的 port 轉發可能還沒就緒，連線會被拒。
			WaitingFor: wait.ForAll(
				wait.ForLog("Ready to accept connections"),
				wait.ForListeningPort("6379/tcp"),
			).WithDeadline(2 * time.Minute),
		},
		Started: true,
	})
	if err != nil {
		if ctr != nil {
			_ = ctr.Terminate(ctx)
		}
		return "", err
	}
	endpoint, err := ctr.PortEndpoint(ctx, "6379/tcp", "")
	if err != nil {
		return "", err
	}
	// 確認 client 真的連得上。
	rdb := redis.NewClient(&redis.Options{Addr: endpoint})
	defer rdb.Close()
	deadline := time.Now().Add(30 * time.Second)
	for {
		err := rdb.Ping(ctx).Err()
		if err == nil {
			return endpoint, nil
		}
		if time.Now().After(deadline) {
			return "", err
		}
		time.Sleep(200 * time.Millisecond)
	}
}

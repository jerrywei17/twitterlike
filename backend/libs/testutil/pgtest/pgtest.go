// Package pgtest 在整合測試中提供一次性的 Postgres 資料庫並套用 migrations。
//
// 同一個測試執行檔（同一個套件）只啟動一個 Postgres 容器；每個測試從已套用
// migrations 的 template 複製出自己的資料庫，彼此隔離。整包測試平行跑時若每個
// 測試各開一個容器，數量多到 Docker 來不及啟動，測試會在等待容器時逾時。
// 容器在測試行程結束後由 testcontainers 的 Ryuk 回收。
package pgtest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/jerrywei17/twitterlike/backend/libs/pgxutil"
)

type server struct {
	ctr   *tcpostgres.PostgresContainer
	admin *pgxpool.Pool // 連到 postgres 資料庫，用來建立／刪除測試資料庫
}

var (
	startOnce sync.Once
	srv       *server
	startErr  error

	mu        sync.Mutex              // 保護 templates 與 seq；CREATE DATABASE … TEMPLATE 也在鎖內執行
	templates = map[[32]byte]string{} // migrations 內容的雜湊 → template 名稱
	seq       int
)

// New 回傳一個已套用 migrations 的空資料庫連線池；測試結束時關閉並刪除該資料庫。
// 設定 -short 時跳過（不需要 Docker 的快速測試）。
func New(t *testing.T, migrations fs.FS) *pgxpool.Pool {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: skipped with -short")
	}
	ctx := context.Background()
	startOnce.Do(func() { srv, startErr = start(ctx) })
	if startErr != nil {
		t.Fatalf("start postgres: %v", startErr)
	}

	mu.Lock()
	tmpl, err := srv.template(ctx, migrations)
	if err != nil {
		mu.Unlock()
		t.Fatal(err)
	}
	seq++
	name := fmt.Sprintf("test_%d", seq)
	_, err = srv.admin.Exec(ctx, fmt.Sprintf("CREATE DATABASE %s TEMPLATE %s", name, tmpl))
	mu.Unlock()
	if err != nil {
		t.Fatalf("create database: %v", err)
	}

	pool, err := srv.connect(ctx, name)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = srv.admin.Exec(context.Background(), fmt.Sprintf("DROP DATABASE IF EXISTS %s WITH (FORCE)", name))
	})
	return pool
}

// start 啟動 Postgres 並確認連得上。負載高時（Docker Desktop）容器已就緒，host 端的 port 轉發卻可能一直連不上：
// 這時換一個新容器重試，而不是一直等同一個。
func start(ctx context.Context) (*server, error) {
	var err error
	for range 3 {
		var s *server
		if s, err = startContainer(ctx); err == nil {
			return s, nil
		}
	}
	return nil, err
}

func startContainer(ctx context.Context) (*server, error) {
	ctr, err := tcpostgres.Run(ctx, "postgres:17",
		tcpostgres.WithDatabase("postgres"),
		// 只等 log（初始化完成後重啟，出現兩次）；能否從 host 連線由下面自行確認
		testcontainers.WithWaitStrategy(wait.ForLog("database system is ready to accept connections").WithOccurrence(2).WithStartupTimeout(2*time.Minute)),
		// 所有測試共用一個伺服器；fsync 關閉只為了加速，測試資料不需要耐久。
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "max_connections=300"),
	)
	if err != nil {
		if ctr != nil {
			_ = ctr.Terminate(ctx)
		}
		return nil, err
	}
	s := &server{ctr: ctr}
	deadline := time.Now().Add(20 * time.Second)
	for {
		// 每次嘗試都有逾時：port 轉發不通時連線可能一直卡住
		attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
		s.admin, err = s.connect(attempt, "postgres")
		cancel()
		if err == nil {
			return s, nil
		}
		if time.Now().After(deadline) {
			_ = ctr.Terminate(ctx)
			return nil, fmt.Errorf("postgres not reachable: %w", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (s *server) connect(ctx context.Context, db string) (*pgxpool.Pool, error) {
	dsn, err := s.ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, err
	}
	u.Path = "/" + db
	return pgxutil.NewPool(ctx, u.String())
}

// template 回傳已套用 migrations 的 template 資料庫名稱；每組 migrations 只建立一次。
// 呼叫端須持有 mu。
func (s *server) template(ctx context.Context, migrations fs.FS) (string, error) {
	key, err := fingerprint(migrations)
	if err != nil {
		return "", err
	}
	if name, ok := templates[key]; ok {
		return name, nil
	}
	name := fmt.Sprintf("template_%d", len(templates)+1)
	if _, err := s.admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return "", fmt.Errorf("create template: %w", err)
	}
	pool, err := s.connect(ctx, name)
	if err != nil {
		return "", err
	}
	err = pgxutil.Migrate(ctx, pool, migrations)
	pool.Close() // template 被複製時不能有其他連線
	if err != nil {
		return "", fmt.Errorf("migrate template: %w", err)
	}
	templates[key] = name
	return name, nil
}

// fingerprint 以檔名與內容計算 migrations 的雜湊（fs.FS 不一定能當 map 的 key，例如 fstest.MapFS）。
func fingerprint(fsys fs.FS) ([32]byte, error) {
	h := sha256.New()
	err := fs.WalkDir(fsys, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, path)
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00", path, len(data)) // hash.Hash 的 Write 不會失敗
		h.Write(data)
		return nil
	})
	var sum [32]byte
	if err != nil {
		return sum, fmt.Errorf("read migrations: %w", err)
	}
	copy(sum[:], h.Sum(nil))
	return sum, nil
}

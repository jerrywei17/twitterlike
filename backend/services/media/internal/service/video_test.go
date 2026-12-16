package service

import (
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/jerrywei17/twitterlike/backend/services/media/internal/storage"
)

func requireVideo(t *testing.T, svc *Service) {
	t.Helper()
	if !svc.VideoEnabled() {
		t.Skip("ffmpeg/ffprobe not installed")
	}
}

// ffmpegFile 以 ffmpeg 產生測試檔並讀出內容。
func ffmpegFile(t *testing.T, name string, args ...string) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	full := append([]string{"-v", "error", "-y"}, append(args, out)...)
	if b, err := exec.Command("ffmpeg", full...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %s: %v: %s", name, err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func fetch(t *testing.T, url string) (int, string) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	return res.StatusCode, res.Header.Get("Content-Type")
}

func TestVideoFlow(t *testing.T) {
	svc, ctx, _ := setup(t)
	requireVideo(t, svc)
	mp4 := ffmpegFile(t, "in.mp4", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=30", "-f", "lavfi", "-i", "sine",
		"-t", "2", "-c:v", "libx264", "-c:a", "aac")

	up, err := svc.CreateUpload(ctx, 1, PurposeTweetVideo)
	if err != nil {
		t.Fatal(err)
	}
	if up.MaxBytes != 4<<20 {
		t.Errorf("max bytes = %d", up.MaxBytes)
	}
	if code := post(t, up, mp4); code != http.StatusNoContent {
		t.Fatalf("upload status %d", code)
	}
	m, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil || m.State != StateProcessing {
		t.Fatalf("first complete = %+v, %v", m, err)
	}
	// 轉檔中重複呼叫：仍是 PROCESSING，不會重複開始
	if again, err := svc.CompleteUpload(ctx, 1, up.Media.ID); err != nil || again.State != StateProcessing {
		t.Fatalf("second complete = %+v, %v", again, err)
	}
	svc.WaitVideo()
	m, err = svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil || m.State != StateReady || m.Width != 640 || m.Height != 360 || m.DurationMs < 1900 {
		t.Fatalf("ready = %+v, %v", m, err)
	}
	if !strings.HasSuffix(svc.URL(m), "/videos/"+strconv.FormatInt(m.ID, 10)+".mp4") || !strings.HasSuffix(svc.PosterURL(m), ".jpg") {
		t.Errorf("urls = %s %s", svc.URL(m), svc.PosterURL(m))
	}
	if code, ct := fetch(t, svc.URL(m)); code != 200 || ct != "video/mp4" {
		t.Errorf("GET video = %d %s", code, ct)
	}
	if code, ct := fetch(t, svc.PosterURL(m)); code != 200 || ct != "image/jpeg" {
		t.Errorf("GET poster = %d %s", code, ct)
	}
	if _, err := svc.store.Size(ctx, uploadKey(m.ID)); !errors.Is(err, storage.ErrNotFound) {
		t.Errorf("upload not removed: %v", err)
	}

	// 用在貼文上，貼文刪除時 MP4 與封面一起刪
	if err := svc.AttachToTweet(ctx, 1, 99, []int64{m.ID}); err != nil {
		t.Fatal(err)
	}
	if n, err := svc.DeleteTweetMedia(ctx, 1, 99); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	for _, u := range []string{svc.URL(m), svc.PosterURL(m)} {
		if code, _ := fetch(t, u); code == 200 {
			t.Errorf("%s still served", u)
		}
	}
}

func TestGIFFlow(t *testing.T) {
	svc, ctx, _ := setup(t)
	requireVideo(t, svc)
	gif := ffmpegFile(t, "in.gif", "-f", "lavfi", "-i", "testsrc=size=200x120:rate=10", "-t", "1")
	up, _ := svc.CreateUpload(ctx, 1, PurposeTweetGIF)
	post(t, up, gif)
	if _, err := svc.CompleteUpload(ctx, 1, up.Media.ID); err != nil {
		t.Fatal(err)
	}
	svc.WaitVideo()
	m, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil || m.State != StateReady || m.Width != 200 || m.Height != 120 {
		t.Fatalf("ready = %+v, %v", m, err)
	}
}

func TestVideoFailures(t *testing.T) {
	svc, ctx, _ := setup(t)
	requireVideo(t, svc)
	gif := ffmpegFile(t, "in.gif", "-f", "lavfi", "-i", "testsrc=size=32x32:rate=5", "-t", "1")
	long := ffmpegFile(t, "long.mp4", "-f", "lavfi", "-i", "testsrc=size=32x32:rate=1", "-t", "141", "-c:v", "libx264")

	for _, tc := range []struct {
		name    string
		purpose int16
		data    []byte
		want    string
	}{
		{"text as video", PurposeTweetVideo, []byte("not a video"), FailureUnsupported},
		{"gif as video", PurposeTweetVideo, gif, FailureUnsupported},
		{"too long", PurposeTweetVideo, long, FailureTooLong},
		{"mp4 as gif", PurposeTweetGIF, long, FailureUnsupported},
	} {
		t.Run(tc.name, func(t *testing.T) {
			up, _ := svc.CreateUpload(ctx, 1, tc.purpose)
			post(t, up, tc.data)
			if _, err := svc.CompleteUpload(ctx, 1, up.Media.ID); err != nil {
				t.Fatal(err)
			}
			svc.WaitVideo()
			_, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
			if !errors.Is(err, ErrInvalidArgument) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %s", err, tc.want)
			}
			if m, _ := svc.Get(ctx, up.Media.ID); m.State != StateFailed || m.Failure != tc.want {
				t.Errorf("media = %+v", m)
			}
		})
	}

	// 還沒上傳
	up, _ := svc.CreateUpload(ctx, 1, PurposeTweetVideo)
	if _, err := svc.CompleteUpload(ctx, 1, up.Media.ID); !errors.Is(err, ErrNotUploaded) {
		t.Errorf("not uploaded err = %v", err)
	}
}

// 轉檔中斷（例如服務重啟）後逾時：再次呼叫 CompleteUpload 重新開始。
func TestVideoStaleRestart(t *testing.T) {
	svc, ctx, _ := setup(t)
	requireVideo(t, svc)
	mp4 := ffmpegFile(t, "in.mp4", "-f", "lavfi", "-i", "testsrc=size=64x64:rate=10", "-t", "1", "-c:v", "libx264")
	up, _ := svc.CreateUpload(ctx, 1, PurposeTweetVideo)
	post(t, up, mp4)
	old := pgtype.Timestamptz{Time: time.Now().Add(-time.Hour), Valid: true}
	if _, err := svc.pool.Exec(ctx, `UPDATE media SET state = 3, processing_at = $2 WHERE id = $1`, up.Media.ID, old); err != nil {
		t.Fatal(err)
	}
	m, err := svc.CompleteUpload(ctx, 1, up.Media.ID)
	if err != nil || m.State != StateProcessing || !m.ProcessingAt.Time.After(old.Time) {
		t.Fatalf("restart = %+v, %v", m, err)
	}
	svc.WaitVideo()
	if m, err := svc.CompleteUpload(ctx, 1, up.Media.ID); err != nil || m.State != StateReady {
		t.Fatalf("after restart = %+v, %v", m, err)
	}
}

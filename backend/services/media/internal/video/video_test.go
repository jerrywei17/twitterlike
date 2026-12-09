package video

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func requireFFmpeg(t *testing.T) {
	t.Helper()
	if !Available() {
		t.Skip("ffmpeg/ffprobe not installed")
	}
}

// gen 以 ffmpeg 的 lavfi 產生測試檔。
func gen(t *testing.T, name string, args ...string) string {
	t.Helper()
	out := filepath.Join(t.TempDir(), name)
	full := append([]string{"-v", "error", "-y"}, args...)
	if b, err := exec.Command("ffmpeg", append(full, out)...).CombinedOutput(); err != nil {
		t.Fatalf("gen %s: %v: %s", name, err, b)
	}
	return out
}

func TestTranscodeVideo(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()
	in := gen(t, "in.mp4", "-f", "lavfi", "-i", "testsrc=size=640x360:rate=30", "-f", "lavfi", "-i", "sine=frequency=440",
		"-t", "2", "-metadata", "title=secret", "-c:v", "libx264", "-c:a", "aac")
	opt := Options{Kind: Video, MaxSide: 320, MaxDuration: 140 * time.Second}

	info, err := Probe(ctx, in, Video)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 640 || info.Height != 360 || !info.HasAudio || info.Duration < 1900*time.Millisecond {
		t.Fatalf("probe = %+v", info)
	}
	if err := Check(info, opt); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if err := Transcode(ctx, in, out, info, opt); err != nil {
		t.Fatal(err)
	}
	got, err := Probe(ctx, out, Video)
	if err != nil {
		t.Fatal(err)
	}
	if got.Width != 320 || got.Height != 180 || !got.HasAudio {
		t.Errorf("output = %+v, want 320x180 with audio", got)
	}
	if b, _ := exec.Command("ffprobe", "-v", "error", "-show_entries", "format_tags=title", "-of", "csv=p=0", out).Output(); len(b) > 1 {
		t.Errorf("metadata kept: %q", b)
	}

	poster := filepath.Join(t.TempDir(), "poster.jpg")
	if err := Poster(ctx, out, poster); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(poster); len(b) < 3 || b[0] != 0xFF || b[1] != 0xD8 {
		t.Errorf("poster is not a JPEG")
	}
}

func TestRotationAndOddSize(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()
	plain := gen(t, "plain.mp4", "-f", "lavfi", "-i", "testsrc=size=321x241:rate=10", "-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv444p")
	// 手機直拍：畫面 321x241，標記旋轉 90 度
	rotated := gen(t, "rot.mp4", "-display_rotation", "90", "-i", plain, "-c", "copy")
	info, err := Probe(ctx, rotated, Video)
	if err != nil {
		t.Fatal(err)
	}
	if info.Width != 241 || info.Height != 321 || info.HasAudio {
		t.Fatalf("probe = %+v, want 241x321 without audio", info)
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if err := Transcode(ctx, rotated, out, info, Options{Kind: Video, MaxSide: 1280, MaxDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	got, err := Probe(ctx, out, Video)
	if err != nil {
		t.Fatal(err)
	}
	// 旋轉已套用到畫面，寬高為偶數（yuv420p 需要）
	if got.Width != 240 || got.Height != 320 || got.HasAudio {
		t.Errorf("output = %+v, want 240x320 without audio", got)
	}
}

func TestGIF(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()
	gif := gen(t, "a.gif", "-f", "lavfi", "-i", "testsrc=size=200x100:rate=10", "-t", "1.5")
	if _, err := Probe(ctx, gif, Video); !errors.Is(err, ErrUnsupported) {
		t.Errorf("GIF probed as video: %v", err)
	}
	info, err := Probe(ctx, gif, GIF)
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "out.mp4")
	if err := Transcode(ctx, gif, out, info, Options{Kind: GIF, MaxSide: 1280, MaxDuration: time.Minute}); err != nil {
		t.Fatal(err)
	}
	got, err := Probe(ctx, out, Video)
	if err != nil || got.Width != 200 || got.Height != 100 || got.HasAudio {
		t.Errorf("output = %+v, %v", got, err)
	}
}

func TestRejects(t *testing.T) {
	requireFFmpeg(t)
	ctx := context.Background()
	dir := t.TempDir()

	// 純文字、以及引用本機檔案的 HLS 播放清單（不允許的格式與協定）
	text := filepath.Join(dir, "a.txt")
	_ = os.WriteFile(text, []byte("hello"), 0o600)
	hls := filepath.Join(dir, "a.m3u8")
	_ = os.WriteFile(hls, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1,\nfile:///etc/passwd\n#EXT-X-ENDLIST\n"), 0o600)
	for _, p := range []string{text, hls} {
		if _, err := Probe(ctx, p, Video); !errors.Is(err, ErrUnsupported) {
			t.Errorf("Probe(%s) err = %v", filepath.Base(p), err)
		}
	}

	long := gen(t, "long.mp4", "-f", "lavfi", "-i", "testsrc=size=64x64:rate=5", "-t", "3")
	info, err := Probe(ctx, long, Video)
	if err != nil {
		t.Fatal(err)
	}
	if err := Check(info, Options{MaxDuration: time.Second}); !errors.Is(err, ErrTooLong) {
		t.Errorf("Check long err = %v", err)
	}
	if err := Check(Info{Width: 5000, Height: 100, Duration: time.Second}, Options{MaxDuration: time.Minute}); !errors.Is(err, ErrTooLarge) {
		t.Errorf("Check large err = %v", err)
	}
}

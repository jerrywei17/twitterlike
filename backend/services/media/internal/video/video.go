// Package video 以 ffmpeg／ffprobe 檢查與轉檔使用者上傳的影片與 GIF 動畫。
//
// 輸入是不受信任的檔案：只允許讀本機檔案（-protocol_whitelist file，避免 HLS／concat 播放清單讀取其他檔案或網址），
// 並只接受白名單內的容器格式，轉檔時強制以探測到的格式讀取。
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

var (
	// ErrUnsupported：不是支援的影片（或 GIF）、沒有影像軌、或解析失敗。
	ErrUnsupported = errors.New("unsupported video")
	// ErrTooLong：長度超過上限。
	ErrTooLong = errors.New("video is too long")
	// ErrTooLarge：解析度超過上限。
	ErrTooLarge = errors.New("video resolution is too large")
)

// MaxInputSide 是輸入影片的長邊上限（像素）；更大的轉檔太慢。
const MaxInputSide = 4096

// Kind 是輸入的種類。
type Kind int

const (
	// Video：有聲影片（MP4、MOV、WebM、MKV）。
	Video Kind = iota
	// GIF：GIF 動畫，輸出無聲。
	GIF
)

// Options 是轉檔參數。
type Options struct {
	Kind        Kind
	MaxSide     int           // 輸出的長邊上限
	MaxDuration time.Duration // 輸入長度上限
}

// Info 是影片的基本資訊（已套用旋轉：寬高是播放時看到的方向）。
type Info struct {
	Format   string // ffmpeg 的 demuxer 名稱
	Width    int
	Height   int
	Duration time.Duration
	HasAudio bool
}

// Available 回報 ffmpeg 與 ffprobe 是否可用。
func Available() bool {
	_, e1 := exec.LookPath("ffmpeg")
	_, e2 := exec.LookPath("ffprobe")
	return e1 == nil && e2 == nil
}

// 允許的容器：ffprobe 的 format_name → 轉檔時強制使用的 demuxer。
var formats = map[Kind]map[string]string{
	Video: {"mov,mp4,m4a,3gp,3g2,mj2": "mov", "matroska,webm": "matroska"},
	GIF:   {"gif": "gif"},
}

type probeOutput struct {
	Streams []struct {
		CodecType    string `json:"codec_type"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		SideDataList []struct {
			Rotation float64 `json:"rotation"`
		} `json:"side_data_list"`
		Tags struct {
			Rotate string `json:"rotate"`
		} `json:"tags"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
}

// Probe 讀取影片資訊；kind 決定接受哪些容器。
func Probe(ctx context.Context, path string, kind Kind) (Info, error) {
	out, err := run(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file",
		"-print_format", "json", "-show_streams", "-show_format", "file:"+path)
	if err != nil {
		return Info{}, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	var p probeOutput
	if err := json.Unmarshal(out, &p); err != nil {
		return Info{}, fmt.Errorf("%w: parse probe output: %v", ErrUnsupported, err)
	}
	demuxer, ok := formats[kind][p.Format.FormatName]
	if !ok {
		return Info{}, fmt.Errorf("%w: format %q", ErrUnsupported, p.Format.FormatName)
	}
	info := Info{Format: demuxer}
	for _, st := range p.Streams {
		switch st.CodecType {
		case "video":
			if info.Width != 0 {
				continue // 只看第一條影像軌（轉檔也只取它）
			}
			info.Width, info.Height = st.Width, st.Height
			rot := 0.0
			if len(st.SideDataList) > 0 {
				rot = st.SideDataList[0].Rotation
			} else if st.Tags.Rotate != "" {
				rot, _ = strconv.ParseFloat(st.Tags.Rotate, 64)
			}
			if r := int(math.Abs(rot)) % 180; r == 90 {
				info.Width, info.Height = info.Height, info.Width
			}
		case "audio":
			info.HasAudio = true
		}
	}
	if info.Width <= 0 || info.Height <= 0 {
		return Info{}, fmt.Errorf("%w: no video stream", ErrUnsupported)
	}
	if d, err := strconv.ParseFloat(p.Format.Duration, 64); err == nil && d > 0 {
		info.Duration = time.Duration(d * float64(time.Second))
	}
	return info, nil
}

// Check 驗證輸入的長度與解析度。
func Check(info Info, opt Options) error {
	if max(info.Width, info.Height) > MaxInputSide {
		return fmt.Errorf("%w: %dx%d, max side %d", ErrTooLarge, info.Width, info.Height, MaxInputSide)
	}
	if info.Duration <= 0 {
		return fmt.Errorf("%w: unknown duration", ErrUnsupported)
	}
	// 容器記錄的長度可能比實際多一點點
	if info.Duration > opt.MaxDuration+500*time.Millisecond {
		return fmt.Errorf("%w: %s, max %s", ErrTooLong, info.Duration.Round(100*time.Millisecond), opt.MaxDuration)
	}
	return nil
}

// Transcode 把 in 轉成適合網頁播放的 H.264 MP4（moov 在前、去除 metadata），長邊不超過 MaxSide。
// GIF 輸出無聲；影片有音軌時轉成 AAC 立體聲。
func Transcode(ctx context.Context, in, out string, info Info, opt Options) error {
	scale := fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease:force_divisible_by=2", opt.MaxSide, opt.MaxSide)
	args := []string{"-hide_banner", "-nostdin", "-v", "error", "-y",
		"-protocol_whitelist", "file", "-f", info.Format, "-i", "file:" + in,
		"-map", "0:v:0", "-map_metadata", "-1", "-map_chapters", "-1",
		"-vf", scale, "-fpsmax", "60",
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-profile:v", "high", "-pix_fmt", "yuv420p",
		"-t", strconv.FormatFloat(opt.MaxDuration.Seconds(), 'f', 3, 64),
	}
	if opt.Kind == Video && info.HasAudio {
		args = append(args, "-map", "0:a:0", "-c:a", "aac", "-b:a", "128k", "-ac", "2")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-sn", "-dn", "-movflags", "+faststart", "-f", "mp4", "file:"+out)
	if _, err := run(ctx, "ffmpeg", args...); err != nil {
		return fmt.Errorf("transcode: %w", err)
	}
	return nil
}

// Poster 取影片的第一格存成 JPEG。
func Poster(ctx context.Context, in, out string) error {
	_, err := run(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-v", "error", "-y",
		"-protocol_whitelist", "file", "-f", "mp4", "-i", "file:"+in,
		"-frames:v", "1", "-q:v", "3", "-map_metadata", "-1", "-f", "image2", "-c:v", "mjpeg", "file:"+out)
	if err != nil {
		return fmt.Errorf("poster: %w", err)
	}
	return nil
}

func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300] + "…"
		}
		return nil, fmt.Errorf("%s: %w: %s", name, err, msg)
	}
	return stdout.Bytes(), nil
}

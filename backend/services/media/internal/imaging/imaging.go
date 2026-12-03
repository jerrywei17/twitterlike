// Package imaging 把使用者上傳的圖片轉成固定格式：依 EXIF 轉正、置中裁成正方形、縮放、重新編碼為 JPEG。
// 重新編碼會丟掉所有 metadata（包含 EXIF 中的 GPS 位置）。
package imaging

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"

	// 註冊支援的解碼格式。
	_ "image/gif"
	_ "image/png"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// MaxPixels 是可接受的原圖像素上限（解碼前檢查，避免解壓縮炸彈耗盡記憶體）。
const MaxPixels = 50_000_000

var (
	ErrUnsupported = errors.New("unsupported image format")
	ErrTooLarge    = errors.New("image dimensions too large")
)

var allowedFormats = map[string]bool{"jpeg": true, "png": true, "gif": true, "webp": true}

// Square 把圖片置中裁成正方形並縮放成 size×size 的 JPEG。透明區域以白色填滿。
func Square(data []byte, size int) ([]byte, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !allowedFormats[format] {
		return nil, ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrUnsupported
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnsupported, err)
	}

	// 置中正方形在任何旋轉／翻轉下都對應到同一塊區域，所以先在原圖座標裁切縮放，最後再對小圖轉正。
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))

	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)

	if format == "jpeg" {
		dst = orient(dst, jpegOrientation(data))
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

// orient 依 EXIF orientation（1–8）把正方形圖片轉成正確方向。
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	n := src.Bounds().Dx()
	dst := image.NewRGBA(src.Bounds())
	for y := range n {
		for x := range n {
			var sx, sy int
			switch o {
			case 2: // 水平翻轉
				sx, sy = n-1-x, y
			case 3: // 旋轉 180°
				sx, sy = n-1-x, n-1-y
			case 4: // 垂直翻轉
				sx, sy = x, n-1-y
			case 5: // 沿主對角線翻轉
				sx, sy = y, x
			case 6: // 需順時針轉 90°
				sx, sy = y, n-1-x
			case 7: // 沿副對角線翻轉
				sx, sy = n-1-y, n-1-x
			case 8: // 需逆時針轉 90°
				sx, sy = n-1-y, x
			}
			dst.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return dst
}

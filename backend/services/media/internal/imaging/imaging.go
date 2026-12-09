// Package imaging 把使用者上傳的圖片轉成固定格式：依 EXIF 轉正、縮放（頭像另外置中裁成正方形）、重新編碼為 JPEG。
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
	src, format, err := load(data)
	if err != nil {
		return nil, err
	}
	// 置中正方形在任何旋轉／翻轉下都對應到同一塊區域，所以先在原圖座標裁切縮放，最後再對小圖轉正。
	b := src.Bounds()
	side := min(b.Dx(), b.Dy())
	crop := image.Rect(0, 0, side, side).Add(b.Min).Add(image.Pt((b.Dx()-side)/2, (b.Dy()-side)/2))
	dst := scale(src, crop, size, size)
	if format == "jpeg" {
		dst = orient(dst, jpegOrientation(data))
	}
	return encode(dst)
}

// Cover 把圖片轉正後置中裁成 w:h 的比例，再縮放成 w×h 的 JPEG（小圖會放大）。透明區域以白色填滿。
func Cover(data []byte, w, h int) ([]byte, error) {
	src, format, err := load(data)
	if err != nil {
		return nil, err
	}
	// 非正方形的裁切與轉正順序有關：先以原尺寸轉正，再裁切縮放。
	b := src.Bounds()
	full := scale(src, b, b.Dx(), b.Dy())
	if format == "jpeg" {
		full = orient(full, jpegOrientation(data))
	}
	fb := full.Bounds()
	cw, ch := fb.Dx(), fb.Dx()*h/w
	if ch > fb.Dy() {
		cw, ch = fb.Dy()*w/h, fb.Dy()
	}
	cw, ch = max(cw, 1), max(ch, 1)
	crop := image.Rect(0, 0, cw, ch).Add(fb.Min).Add(image.Pt((fb.Dx()-cw)/2, (fb.Dy()-ch)/2))
	return encode(scale(full, crop, w, h))
}

// Image 是 Fit 的結果。
type Image struct {
	Data          []byte
	Width, Height int
}

// Fit 保持比例，長邊超過 maxSide 時縮小（不放大），輸出轉正後的 JPEG。透明區域以白色填滿。
func Fit(data []byte, maxSide int) (Image, error) {
	src, format, err := load(data)
	if err != nil {
		return Image{}, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if long := max(w, h); long > maxSide {
		// 等比例縮放，短邊至少 1 像素
		w = max(1, int(float64(w)*float64(maxSide)/float64(long)+0.5))
		h = max(1, int(float64(h)*float64(maxSide)/float64(long)+0.5))
	}
	// 縮放是等比例的，與轉正的順序無關；先縮小再轉正可以少處理像素。
	dst := scale(src, b, w, h)
	if format == "jpeg" {
		dst = orient(dst, jpegOrientation(data))
	}
	out, err := encode(dst)
	if err != nil {
		return Image{}, err
	}
	return Image{Data: out, Width: dst.Bounds().Dx(), Height: dst.Bounds().Dy()}, nil
}

// load 檢查格式與尺寸後解碼。
func load(data []byte) (image.Image, string, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !allowedFormats[format] {
		return nil, "", ErrUnsupported
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, "", ErrUnsupported
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, "", ErrTooLarge
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("%w: %v", ErrUnsupported, err)
	}
	return src, format, nil
}

// scale 把 src 的 r 區域縮放到白底的 w×h 圖片。
func scale(src image.Image, r image.Rectangle, w, h int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, r, draw.Over, nil)
	return dst
}

func encode(img image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}

// orient 依 EXIF orientation（1–8）把圖片轉成正確方向；5–8 會交換寬高。
func orient(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	w, h := sw, sh
	if o >= 5 {
		w, h = sh, sw
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			var sx, sy int
			switch o {
			case 2: // 水平翻轉
				sx, sy = w-1-x, y
			case 3: // 旋轉 180°
				sx, sy = w-1-x, h-1-y
			case 4: // 垂直翻轉
				sx, sy = x, h-1-y
			case 5: // 沿主對角線翻轉
				sx, sy = y, x
			case 6: // 需順時針轉 90°
				sx, sy = y, w-1-x
			case 7: // 沿副對角線翻轉
				sx, sy = h-1-y, w-1-x
			case 8: // 需逆時針轉 90°
				sx, sy = h-1-y, x
			}
			dst.SetRGBA(x, y, src.RGBAAt(sx, sy))
		}
	}
	return dst
}

package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

var (
	red    = color.RGBA{255, 0, 0, 255}
	green  = color.RGBA{0, 255, 0, 255}
	blue   = color.RGBA{0, 0, 255, 255}
	yellow = color.RGBA{255, 255, 0, 255}
	white  = color.RGBA{255, 255, 255, 255}
)

// quadrants 回傳 n×n、左上紅、右上綠、左下藍、右下黃的圖。
func quadrants(n int) *image.RGBA { return quadrantsRect(n, n) }

func quadrantsRect(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := red
			switch {
			case x >= w/2 && y < h/2:
				c = green
			case x < w/2 && y >= h/2:
				c = blue
			case x >= w/2 && y >= h/2:
				c = yellow
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// withOrientation 在 SOI 之後插入只含 orientation 的 EXIF APP1 區段。
func withOrientation(jpg []byte, o uint16, bo binary.ByteOrder) []byte {
	tiff := make([]byte, 8+2+12+4)
	if bo == binary.LittleEndian {
		copy(tiff, "II")
	} else {
		copy(tiff, "MM")
	}
	bo.PutUint16(tiff[2:], 42)
	bo.PutUint32(tiff[4:], 8)
	bo.PutUint16(tiff[8:], 1)
	bo.PutUint16(tiff[10:], 0x0112)
	bo.PutUint16(tiff[12:], 3)
	bo.PutUint32(tiff[14:], 1)
	bo.PutUint16(tiff[18:], o)
	seg := append([]byte("Exif\x00\x00"), tiff...)
	app1 := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(app1[2:], uint16(len(seg)+2))
	app1 = append(app1, seg...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, app1...)
	return append(out, jpg[2:]...)
}

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if format != "jpeg" {
		t.Fatalf("output format = %s, want jpeg", format)
	}
	return img
}

func near(c color.Color, want color.RGBA) bool {
	r, g, b, _ := c.RGBA()
	d := func(a uint32, w uint8) bool { x := int(a>>8) - int(w); return x > -40 && x < 40 }
	return d(r, want.R) && d(g, want.G) && d(b, want.B)
}

var orientationCases = []struct {
	o              uint16
	tl, tr, bl, br color.RGBA
}{
	{1, red, green, blue, yellow},
	{2, green, red, yellow, blue},
	{3, yellow, blue, green, red},
	{4, blue, yellow, red, green},
	{5, red, blue, green, yellow},
	{6, blue, red, yellow, green},
	{7, yellow, green, blue, red},
	{8, green, yellow, red, blue},
}

func TestSquareOrientation(t *testing.T) {
	src := encodeJPEG(t, quadrants(200))
	for _, bo := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
		for _, c := range orientationCases {
			out, err := Square(withOrientation(src, c.o, bo), 100)
			if err != nil {
				t.Fatal(err)
			}
			img := decode(t, out)
			if img.Bounds().Dx() != 100 || img.Bounds().Dy() != 100 {
				t.Fatalf("size = %v", img.Bounds())
			}
			for _, p := range []struct {
				x, y int
				want color.RGBA
			}{{25, 25, c.tl}, {75, 25, c.tr}, {25, 75, c.bl}, {75, 75, c.br}} {
				if got := img.At(p.x, p.y); !near(got, p.want) {
					t.Errorf("%v orientation %d at (%d,%d) = %v, want %v", bo, c.o, p.x, p.y, got, p.want)
				}
			}
		}
	}
}

func TestSquareCropsCenter(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 300, 100))
	for y := range 100 {
		for x := range 300 {
			img.SetRGBA(x, y, []color.RGBA{red, green, blue}[x/100])
		}
	}
	out, err := Square(encodeJPEG(t, img), 50)
	if err != nil {
		t.Fatal(err)
	}
	got := decode(t, out)
	for _, p := range []image.Point{{5, 5}, {45, 45}, {25, 25}} {
		if !near(got.At(p.X, p.Y), green) {
			t.Errorf("at %v = %v, want green", p, got.At(p.X, p.Y))
		}
	}
}

func TestSquareTransparentPNGOnWhite(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 40, 40)) // 全透明
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	out, err := Square(b.Bytes(), 20)
	if err != nil {
		t.Fatal(err)
	}
	if got := decode(t, out).At(10, 10); !near(got, white) {
		t.Errorf("transparent pixel = %v, want white", got)
	}
}

func TestSquareRejects(t *testing.T) {
	if _, err := Square([]byte("not an image at all"), 10); !errors.Is(err, ErrUnsupported) {
		t.Errorf("garbage: err = %v, want ErrUnsupported", err)
	}
	truncated := encodeJPEG(t, quadrants(64))[:200]
	if _, err := Square(truncated, 10); !errors.Is(err, ErrUnsupported) {
		t.Errorf("truncated: err = %v, want ErrUnsupported", err)
	}
	if _, err := Square(pngHeader(20000, 20000), 10); !errors.Is(err, ErrTooLarge) {
		t.Errorf("huge: err = %v, want ErrTooLarge", err)
	}
}

// pngHeader 回傳只有簽章與 IHDR 的 PNG（足以讓 DecodeConfig 讀出尺寸）。
func pngHeader(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	chunk := binary.BigEndian.AppendUint32(nil, 13)
	chunk = append(chunk, "IHDR"...)
	chunk = append(chunk, ihdr...)
	chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
	return append([]byte("\x89PNG\r\n\x1a\n"), chunk...)
}

func TestJPEGOrientationMalformed(t *testing.T) {
	jpg := encodeJPEG(t, quadrants(16))
	for _, data := range [][]byte{
		nil,
		{0xFF, 0xD8},
		{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, // 長度超出資料
		append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x0A}, "Exif\x00\x00II*\x00"...),
		jpg,
	} {
		if got := jpegOrientation(data); got != 1 {
			t.Errorf("jpegOrientation(%x...) = %d, want 1", data[:min(len(data), 8)], got)
		}
	}
}

func TestFitOrientation(t *testing.T) {
	// 寬 300、高 120 的圖；5–8 轉正後變成直的
	src := encodeJPEG(t, quadrantsRect(300, 120))
	for _, c := range orientationCases {
		res, err := Fit(withOrientation(src, c.o, binary.BigEndian), 2048)
		if err != nil {
			t.Fatal(err)
		}
		img := decode(t, res.Data)
		w, h := 300, 120
		if c.o >= 5 {
			w, h = 120, 300
		}
		if img.Bounds().Dx() != w || img.Bounds().Dy() != h || res.Width != w || res.Height != h {
			t.Fatalf("orientation %d: size = %v (reported %dx%d), want %dx%d", c.o, img.Bounds(), res.Width, res.Height, w, h)
		}
		for _, p := range []struct {
			x, y int
			want color.RGBA
		}{{w / 4, h / 4, c.tl}, {3 * w / 4, h / 4, c.tr}, {w / 4, 3 * h / 4, c.bl}, {3 * w / 4, 3 * h / 4, c.br}} {
			if got := img.At(p.x, p.y); !near(got, p.want) {
				t.Errorf("orientation %d at (%d,%d) = %v, want %v", c.o, p.x, p.y, got, p.want)
			}
		}
	}
}

func TestFitSize(t *testing.T) {
	cases := []struct{ w, h, max, wantW, wantH int }{
		{4000, 1000, 2048, 2048, 512}, // 縮小、保持比例
		{1000, 4000, 2048, 512, 2048},
		{640, 480, 2048, 640, 480}, // 不放大
		{5000, 1, 2048, 2048, 1},   // 短邊至少 1
		{2048, 2048, 2048, 2048, 2048},
	}
	for _, c := range cases {
		res, err := Fit(encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, c.w, c.h))), c.max)
		if err != nil {
			t.Fatal(err)
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(res.Data))
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Width != c.wantW || cfg.Height != c.wantH || res.Width != c.wantW || res.Height != c.wantH {
			t.Errorf("%dx%d max %d → %dx%d (reported %dx%d), want %dx%d", c.w, c.h, c.max, cfg.Width, cfg.Height, res.Width, res.Height, c.wantW, c.wantH)
		}
	}
}

func TestFitRejects(t *testing.T) {
	if _, err := Fit([]byte("not an image"), 2048); !errors.Is(err, ErrUnsupported) {
		t.Errorf("garbage: err = %v, want ErrUnsupported", err)
	}
}

func TestCoverCropsCenter(t *testing.T) {
	// 300×300：上中下三條；裁成 3:1 時只留中間那條
	img := image.NewRGBA(image.Rect(0, 0, 300, 300))
	for y := range 300 {
		for x := range 300 {
			img.SetRGBA(x, y, []color.RGBA{red, green, blue}[y/100])
		}
	}
	out, err := Cover(encodeJPEG(t, img), 150, 50)
	if err != nil {
		t.Fatal(err)
	}
	got := decode(t, out)
	if got.Bounds().Dx() != 150 || got.Bounds().Dy() != 50 {
		t.Fatalf("size = %v", got.Bounds())
	}
	for _, p := range []image.Point{{5, 5}, {145, 45}, {75, 25}} {
		if !near(got.At(p.X, p.Y), green) {
			t.Errorf("at %v = %v, want green", p, got.At(p.X, p.Y))
		}
	}
}

func TestCoverOrientsBeforeCropping(t *testing.T) {
	// 寬 200、高 100 的圖，EXIF 6（順時針轉 90°）後是 100×200 的直圖：上半部是原圖的左半部
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			img.SetRGBA(x, y, []color.RGBA{red, blue}[x/100])
		}
	}
	out, err := Cover(withOrientation(encodeJPEG(t, img), 6, binary.BigEndian), 90, 30)
	if err != nil {
		t.Fatal(err)
	}
	got := decode(t, out)
	// 轉正後 100×200，置中裁 100×33（y 83–116）：跨越兩半的交界，上方是 red、下方是 blue
	if !near(got.At(45, 2), red) || !near(got.At(45, 27), blue) {
		t.Errorf("top = %v, bottom = %v", got.At(45, 2), got.At(45, 27))
	}
}

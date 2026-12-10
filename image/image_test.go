package image

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func solid(width, height int) image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.NRGBA{R: 200, G: 40, B: 40, A: 255})
		}
	}
	return img
}

func size(img image.Image) (int, int) {
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func TestFitImageToSquare(t *testing.T) {
	cases := []struct {
		name          string
		width, height int
		box           int
		wantW, wantH  int
	}{
		{"landscape", 800, 400, 300, 300, 150},
		{"portrait", 400, 800, 300, 150, 300},
		{"square", 1000, 1000, 256, 256, 256},
		{"thin edge never collapses", 3000, 2, 100, 100, 1},
		{"smaller is unchanged", 200, 100, 300, 200, 100},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w, h := size(FitImageToSquare(solid(tc.width, tc.height), tc.box))
			if w != tc.wantW || h != tc.wantH {
				t.Fatalf("got %dx%d, want %dx%d", w, h, tc.wantW, tc.wantH)
			}
		})
	}
}

func TestFitImageToHeightAndWidth(t *testing.T) {
	if w, h := size(FitImageToHeight(solid(800, 400), 200)); w != 400 || h != 200 {
		t.Errorf("FitImageToHeight: got %dx%d, want 400x200", w, h)
	}
	if w, h := size(FitImageToHeight(solid(800, 100), 200)); w != 800 || h != 100 {
		t.Errorf("FitImageToHeight on a short image: got %dx%d, want it unchanged", w, h)
	}
	if w, h := size(FitImageToWidth(solid(800, 400), 200)); w != 200 || h != 100 {
		t.Errorf("FitImageToWidth: got %dx%d, want 200x100", w, h)
	}
	if w, h := size(FitImageToWidth(solid(100, 400), 200)); w != 100 || h != 400 {
		t.Errorf("FitImageToWidth on a narrow image: got %dx%d, want it unchanged", w, h)
	}
}

func TestResizeBytesProducesAJPEGOfTheFittedSize(t *testing.T) {
	var src bytes.Buffer
	if err := png.Encode(&src, solid(640, 320)); err != nil {
		t.Fatal(err)
	}
	out, err := ResizeBytes(src.Bytes(), 128, THUMBNAIL_FIT_SQUARE, 0)
	if err != nil {
		t.Fatalf("ResizeBytes: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("output is not a JPEG: %v", err)
	}
	if w, h := size(img); w != 128 || h != 64 {
		t.Fatalf("got %dx%d, want 128x64", w, h)
	}
	// The colour survives the resample (no black frame from a wrong
	// source rectangle).
	r, g, b, _ := img.At(64, 32).RGBA()
	if r>>8 < 170 || g>>8 > 80 || b>>8 > 80 {
		t.Fatalf("centre pixel = %d,%d,%d, want about 200,40,40", r>>8, g>>8, b>>8)
	}
}

func TestFillImageCoversTheBoxAndCropsTheCentre(t *testing.T) {
	// A wide image: left third blue, middle third red, right third blue.
	src := image.NewNRGBA(image.Rect(0, 0, 900, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 900; x++ {
			c := color.NRGBA{B: 220, A: 255}
			if x >= 300 && x < 600 {
				c = color.NRGBA{R: 220, A: 255}
			}
			src.Set(x, y, c)
		}
	}
	thumb := FillImage(src, 300, 300)
	if w, h := size(thumb); w != 300 || h != 300 {
		t.Fatalf("got %dx%d, want 300x300", w, h)
	}
	// Only the red middle survives the centre crop.
	for _, x := range []int{5, 150, 294} {
		r, _, b, _ := thumb.At(x, 150).RGBA()
		if r>>8 < 180 || b>>8 > 40 {
			t.Fatalf("pixel %d = r%d b%d, want the red centre", x, r>>8, b>>8)
		}
	}

	// A tall image fills a wide box too.
	if w, h := size(FillImage(solid(200, 1000), 400, 100)); w != 400 || h != 100 {
		t.Fatalf("tall source: got %dx%d, want 400x100", w, h)
	}
}

func TestResizeBytesEdgeCases(t *testing.T) {
	if _, err := ResizeBytes(nil, 100, THUMBNAIL_FIT_SQUARE, 0); err == nil {
		t.Error("empty source: want an error")
	}
	src := []byte("not decoded when size <= 0")
	out, err := ResizeBytes(src, 0, THUMBNAIL_FIT_SQUARE, 0)
	if err != nil || !bytes.Equal(out, src) {
		t.Fatalf("size 0: got %q, %v; want the source unchanged", out, err)
	}
	out[0] = 'X'
	if src[0] == 'X' {
		t.Error("size 0: the result shares memory with the source, want a copy")
	}
	if _, err := ResizeBytes([]byte("garbage"), 100, THUMBNAIL_FIT_SQUARE, 0); err == nil {
		t.Error("undecodable source: want an error")
	}
}

func TestEncodeBytesRoundTripsEveryType(t *testing.T) {
	var src bytes.Buffer
	if err := png.Encode(&src, solid(40, 20)); err != nil {
		t.Fatal(err)
	}
	formats := map[ImageType]string{BMP: "bmp", GIF: "gif", JPG: "jpeg", PNG: "png", TIF: "tiff"}
	for typ, wantFormat := range formats {
		t.Run(string(typ), func(t *testing.T) {
			out, err := EncodeBytes(src.Bytes(), typ, 0)
			if err != nil {
				t.Fatalf("EncodeBytes: %v", err)
			}
			// Decoding it back also proves the decoder is registered.
			img, format, err := image.Decode(bytes.NewReader(out))
			if err != nil {
				t.Fatalf("decode %s output: %v", typ, err)
			}
			if format != wantFormat {
				t.Fatalf("format = %q, want %q", format, wantFormat)
			}
			if w, h := size(img); w != 40 || h != 20 {
				t.Fatalf("got %dx%d, want 40x20", w, h)
			}
		})
	}
	if _, err := EncodeBytes(src.Bytes(), ImageType("webp"), 0); err == nil {
		t.Error("unsupported target: want an error")
	}
}

func TestMimeForType(t *testing.T) {
	want := map[ImageType]string{
		JPG: "image/jpeg", PNG: "image/png", GIF: "image/gif", BMP: "image/bmp", TIF: "image/tiff",
		ImageType("webp"): "application/octet-stream",
	}
	for typ, mime := range want {
		if got := MimeForType(typ); got != mime {
			t.Errorf("MimeForType(%q) = %q, want %q", typ, got, mime)
		}
	}
}

// Package image resizes and re-encodes images in memory: fit into a box,
// cover-crop to an exact size, convert between formats.
//
// It never touches the filesystem: callers read and write the bytes through
// their own storage (local disk, S3, R2), so the same code serves all of them.
// Importing it registers the GIF, JPEG, PNG, BMP and TIFF decoders with
// image.Decode. Resampling is Catmull-Rom from golang.org/x/image/draw.
//
// Lifted from systicore_projects_backend; systicore_authenticator_backend and
// tarp-crm_backend carry the same API, so they move by changing the import.
package image

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	"golang.org/x/image/tiff"
)

// ImageType is the encoded format of a thumbnail.
type ImageType string

const (
	BMP ImageType = "bmp"
	GIF ImageType = "gif"
	JPG ImageType = "jpg"
	PNG ImageType = "png"
	TIF ImageType = "tif"
)

// ThumbnailFitMethod controls how the source image is fitted to the requested
// size box.
type ThumbnailFitMethod int

const (
	// THUMBNAIL_FIT_SQUARE fits the image into a size×size box, preserving
	// aspect ratio. Smaller images are returned unchanged.
	THUMBNAIL_FIT_SQUARE ThumbnailFitMethod = iota
	// THUMBNAIL_FIT_HEIGHT scales so the height equals size, width scales.
	THUMBNAIL_FIT_HEIGHT
	// THUMBNAIL_FIT_WIDTH scales so the width equals size, height scales.
	THUMBNAIL_FIT_WIDTH
)

// DefaultJPEGQuality is the default JPEG encode quality used by ResizeBytes
// when callers pass a non-positive quality value.
const DefaultJPEGQuality = 80

// FitImageToSquare resizes the image to fit inside a square-shaped container,
// preserving aspect ratio. The output's longer edge equals containerSize; the
// shorter edge scales proportionally (so a 800×400 source with containerSize=300
// becomes 300×150, not a distorted 300×300). If the image already fits inside
// the container it is returned unchanged.
//
// Note: Bounds().Dx()/Dy() is used (not Max.X/Y) so that images with a non-zero
// origin (e.g. cropped sub-images) are sized correctly.
func FitImageToSquare(img image.Image, containerSize int) image.Image {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if width <= containerSize && height <= containerSize {
		return img
	}
	if width >= height {
		return scale(img, img.Bounds(), containerSize, proportional(height, containerSize, width))
	}
	return scale(img, img.Bounds(), proportional(width, containerSize, height), containerSize)
}

// FitImageToHeight resizes so the image has a max height of maxHeight,
// preserving aspect ratio (the width follows the source ratio). If the image
// is shorter than maxHeight it is returned unchanged.
func FitImageToHeight(img image.Image, maxHeight int) image.Image {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if height <= maxHeight {
		return img
	}
	return scale(img, img.Bounds(), proportional(width, maxHeight, height), maxHeight)
}

// FitImageToWidth resizes so the image has a max width of maxWidth, preserving
// aspect ratio. If the image is narrower than maxWidth it is returned unchanged.
func FitImageToWidth(img image.Image, maxWidth int) image.Image {
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	if width <= maxWidth {
		return img
	}
	return scale(img, img.Bounds(), maxWidth, proportional(height, maxWidth, width))
}

// FillImage scales img to cover a width×height box and crops the overflow
// evenly from both sides, so the result is exactly width×height without
// distortion (a cover thumbnail).
func FillImage(img image.Image, width, height int) image.Image {
	b := img.Bounds()
	crop := b
	if b.Dx()*height > b.Dy()*width {
		cropWidth := proportional(b.Dy(), width, height)
		crop.Min.X = b.Min.X + (b.Dx()-cropWidth)/2
		crop.Max.X = crop.Min.X + cropWidth
	} else {
		cropHeight := proportional(b.Dx(), height, width)
		crop.Min.Y = b.Min.Y + (b.Dy()-cropHeight)/2
		crop.Max.Y = crop.Min.Y + cropHeight
	}
	return scale(img, crop, width, height)
}

// proportional scales edge by target/reference, rounded, never below 1 px.
func proportional(edge, target, reference int) int {
	if scaled := (edge*target + reference/2) / reference; scaled > 0 {
		return scaled
	}
	return 1
}

// scale resamples the src rectangle of img to width×height with the
// Catmull-Rom filter (golang.org/x/image/draw, which replaced
// github.com/disintegration/imaging: GHSA-q7pp-wcgr-pffx, unmaintained, no
// fixed release).
func scale(img image.Image, src image.Rectangle, width, height int) image.Image {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, src, draw.Src, nil)
	return dst
}

// ResizeBytes decodes src, resizes per fitMethod, and re-encodes as JPEG at
// the given quality. If size <= 0 the original bytes are returned untouched.
// If quality <= 0 the package default is used.
func ResizeBytes(src []byte, size int, fitMethod ThumbnailFitMethod, quality int) ([]byte, error) {
	if len(src) == 0 {
		return nil, errors.New("image: empty source")
	}
	if size <= 0 {
		out := make([]byte, len(src))
		copy(out, src)
		return out, nil
	}
	if quality <= 0 || quality > 100 {
		quality = DefaultJPEGQuality
	}

	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("image: decode: %w", err)
	}

	switch fitMethod {
	case THUMBNAIL_FIT_HEIGHT:
		img = FitImageToHeight(img, size)
	case THUMBNAIL_FIT_WIDTH:
		img = FitImageToWidth(img, size)
	default:
		img = FitImageToSquare(img, size)
	}

	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("image: encode jpeg: %w", err)
	}
	return buf.Bytes(), nil
}

// EncodeBytes re-encodes src as the requested ImageType. Quality only
// affects JPEG output.
func EncodeBytes(src []byte, targetType ImageType, quality int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(src))
	if err != nil {
		return nil, fmt.Errorf("image: decode: %w", err)
	}
	if quality <= 0 || quality > 100 {
		quality = DefaultJPEGQuality
	}

	var buf bytes.Buffer
	switch targetType {
	case JPG:
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality})
	case PNG:
		err = png.Encode(&buf, img)
	case GIF:
		err = gif.Encode(&buf, img, nil)
	case BMP:
		err = bmp.Encode(&buf, img)
	case TIF:
		err = tiff.Encode(&buf, img, nil)
	default:
		return nil, fmt.Errorf("image: unsupported target type %q", targetType)
	}
	if err != nil {
		return nil, fmt.Errorf("image: encode %s: %w", targetType, err)
	}
	return buf.Bytes(), nil
}

// MimeForType maps an ImageType to the canonical MIME type.
func MimeForType(t ImageType) string {
	switch t {
	case JPG:
		return "image/jpeg"
	case PNG:
		return "image/png"
	case GIF:
		return "image/gif"
	case BMP:
		return "image/bmp"
	case TIF:
		return "image/tiff"
	default:
		return "application/octet-stream"
	}
}

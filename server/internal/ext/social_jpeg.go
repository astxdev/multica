// Instagram only publishes JPEG, and art usually arrives as PNG, so the image
// Meta fetches is converted on the way out. The stored file is not changed.
package ext

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // registers the decoder
	"image/jpeg"
	_ "image/png" // registers the decoder
	"net/http"
)

const (
	jpegQuality = 92
	// Larger than any social art; refuses files built to exhaust memory.
	maxImagePixels = 40_000_000
)

// AsJPEG returns data as a JPEG, with transparency over white. A JPEG, and a
// format this server cannot decode, are returned unchanged.
func AsJPEG(data []byte) (out []byte, contentType string, err error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if errors.Is(err, image.ErrFormat) || format == "jpeg" {
		return data, http.DetectContentType(data), nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("read image: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, "", errors.New("image is too large")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", fmt.Errorf("decode image: %w", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
	draw.Draw(canvas, canvas.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), src, src.Bounds().Min, draw.Over)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: jpegQuality}); err != nil {
		return nil, "", fmt.Errorf("encode jpeg: %w", err)
	}
	return buf.Bytes(), "image/jpeg", nil
}

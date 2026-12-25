package ext

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestAsJPEG(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 10)) // fully transparent
	var source bytes.Buffer
	if err := png.Encode(&source, img); err != nil {
		t.Fatal(err)
	}
	out, contentType, err := AsJPEG(source.Bytes())
	if err != nil || contentType != "image/jpeg" {
		t.Fatalf("png: %q %v", contentType, err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil || decoded.Bounds().Dx() != 8 || decoded.Bounds().Dy() != 10 {
		t.Fatalf("not a jpeg of the same size: %v", err)
	}
	if got := color.GrayModel.Convert(decoded.At(4, 4)).(color.Gray); got.Y < 250 {
		t.Fatalf("transparency must become white, got %d", got.Y)
	}

	again, contentType, err := AsJPEG(out)
	if err != nil || contentType != "image/jpeg" || !bytes.Equal(again, out) {
		t.Fatal("a JPEG must pass unchanged")
	}
	other := []byte("not an image")
	if same, _, err := AsJPEG(other); err != nil || !bytes.Equal(same, other) {
		t.Fatal("an unknown format must pass unchanged")
	}
}

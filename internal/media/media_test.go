package media

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

func TestValidationAndThumbnail(t *testing.T) {
	var b bytes.Buffer
	if e := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 640, 400))); e != nil {
		t.Fatal(e)
	}
	raw := append([]byte(nil), b.Bytes()...)
	_, img, _, _, e := decode("sample.png", &b)
	if e != nil {
		t.Fatal(e)
	}
	thumb, e := thumbnail(img), error(nil)
	if e != nil {
		t.Fatal(e)
	}
	if thumb.Bounds().Dx() != 320 || thumb.Bounds().Dy() != 200 {
		t.Fatal(thumb.Bounds())
	}
	if e = Validate("fake.png", bytes.NewBufferString("<svg/>")); e == nil {
		t.Fatal("accepted SVG")
	}
	if e = Validate("bad.jpg", bytes.NewReader(raw)); e == nil {
		t.Fatal("accepted wrong extension")
	}
	if e = Validate("../bad.png", bytes.NewReader(raw)); e == nil {
		t.Fatal("accepted traversal")
	}
}

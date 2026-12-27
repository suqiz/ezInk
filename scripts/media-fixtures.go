// Generate synthetic media for local acceptance. No real photographs or location data.
package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: go run scripts/media-fixtures.go NEW_DIRECTORY")
	}
	dir := os.Args[1]
	if e := os.MkdirAll(dir, 0700); e != nil {
		panic(e)
	}
	write := func(name string, fn func(*os.File) error) {
		f, e := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			panic(e)
		}
		e = fn(f)
		f.Close()
		if e != nil {
			panic(e)
		}
	}
	photo := image.NewRGBA(image.Rect(0, 0, 2400, 1600))
	var seed uint32 = 42
	for y := 0; y < 1600; y++ {
		for x := 0; x < 2400; x++ {
			seed = 1664525*seed + 1013904223
			n := int(seed>>28) - 8
			photo.SetRGBA(x, y, color.RGBA{uint8(50 + x*150/2400 + n), uint8(70 + y*130/1600 + n), uint8(110 + (x+y)*70/4000 + n), 255})
		}
	}
	write("photo.jpg", func(f *os.File) error { return jpeg.Encode(f, photo, &jpeg.Options{Quality: 92}) })
	// Add an EXIF orientation tag and a synthetic private comment.
	b, e := os.ReadFile(filepath.Join(dir, "photo.jpg"))
	if e != nil {
		panic(e)
	}
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	exif = append(exif, []byte("synthetic private metadata")...)
	marker := []byte{0xff, 0xe1, 0, 0}
	binary.BigEndian.PutUint16(marker[2:], uint16(len(exif)+2))
	write("oriented.jpg", func(f *os.File) error {
		_, e := f.Write(append(append(append([]byte{}, b[:2]...), marker...), append(exif, b[2:]...)...))
		return e
	})
	shot := image.NewRGBA(image.Rect(0, 0, 1800, 1000))
	for y := 0; y < 1000; y++ {
		for x := 0; x < 1800; x++ {
			c := color.RGBA{248, 250, 252, 255}
			if y < 75 {
				c = color.RGBA{27, 50, 63, 255}
			} else if y%38 < 2 && x > 55 && x < 1700 {
				c = color.RGBA{180, 191, 198, 255}
			} else if y%38 > 10 && y%38 < 20 && x > 70 && x < 300+(y/38%7)*160 && x%13 < 8 {
				c = color.RGBA{36, 55, 70, 255}
			}
			shot.SetRGBA(x, y, c)
		}
	}
	write("screenshot.png", func(f *os.File) error { return png.Encode(f, shot) })
	trans := image.NewNRGBA(image.Rect(0, 0, 800, 600))
	for y := 0; y < 600; y++ {
		for x := 0; x < 800; x++ {
			if x > 100 && x < 700 && y > 100 && y < 500 {
				trans.SetNRGBA(x, y, color.NRGBA{0, 145, 155, uint8((x+y)%220 + 35)})
			}
		}
	}
	write("transparent.png", func(f *os.File) error { return png.Encode(f, trans) })
	write("small.png", func(f *os.File) error { return png.Encode(f, image.NewRGBA(image.Rect(0, 0, 32, 20))) })
	write("broken.png", func(f *os.File) error { _, e := fmt.Fprint(f, "invalid PNG"); return e })
	fmt.Println("Synthetic fixtures created")
}

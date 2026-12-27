package media

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"

	"ezink/internal/store"
)

// resize averages the source area covered by each output pixel in premultiplied
// color space. It preserves transparent edges and never enlarges the source.
func resize(src image.Image, w, h int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if w == sw && h == sh {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			x0, x1 := float64(x)*float64(sw)/float64(w), float64(x+1)*float64(sw)/float64(w)
			y0, y1 := float64(y)*float64(sh)/float64(h), float64(y+1)*float64(sh)/float64(h)
			var r, g, bl, a, total float64
			for sy := int(y0); sy < int(math.Ceil(y1)) && sy < sh; sy++ {
				wy := math.Min(y1, float64(sy+1)) - math.Max(y0, float64(sy))
				for sx := int(x0); sx < int(math.Ceil(x1)) && sx < sw; sx++ {
					weight := wy * (math.Min(x1, float64(sx+1)) - math.Max(x0, float64(sx)))
					cr, cg, cb, ca := src.At(sx+b.Min.X, sy+b.Min.Y).RGBA()
					r += float64(cr) * weight
					g += float64(cg) * weight
					bl += float64(cb) * weight
					a += float64(ca) * weight
					total += weight
				}
			}
			cv := func(v float64) uint8 { return uint8(math.Round(math.Min(255, v/total/257))) }
			dst.SetRGBA(x, y, color.RGBA{R: cv(r), G: cv(g), B: cv(bl), A: cv(a)})
		}
	}
	return dst
}
func dimensions(w, h, maxW, maxH int) (int, int) {
	scale := math.Min(1, math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h)))
	ow, oh := int(math.Round(float64(w)*scale)), int(math.Round(float64(h)*scale))
	if ow < 1 {
		ow = 1
	}
	if oh < 1 {
		oh = 1
	}
	return ow, oh
}
func thumbnail(src image.Image) image.Image {
	b := src.Bounds()
	w, h := dimensions(b.Dx(), b.Dy(), 320, 320)
	return resize(src, w, h)
}
func makeVariants(dir string, m store.Media, img image.Image) (out []store.Variant, err error) {
	b := img.Bounds()
	sw, sh := b.Dx(), b.Dy()
	type target struct {
		role string
		w, h int
	}
	tw, th := dimensions(sw, sh, 320, 320)
	targets := []target{{"thumb", tw, th}}
	seen := map[int]bool{}
	for _, width := range []int{480, 960, 1600} {
		if width > sw {
			width = sw
		}
		if seen[width] {
			continue
		}
		seen[width] = true
		height := int(math.Round(float64(sh) * float64(width) / float64(sw)))
		if height < 1 {
			height = 1
		}
		targets = append(targets, target{"body", width, height})
	}
	// Equal dimensions can share a file across roles.
	written := map[string]bool{}
	defer func() {
		if err != nil {
			for name, created := range written {
				if created {
					os.Remove(filepath.Join(dir, name))
				}
			}
		}
	}()
	for _, t := range targets {
		scaled := resize(img, t.w, t.h)
		var buf bytes.Buffer
		ext := ".jpg"
		mime := m.MIME
		if mime == "image/png" {
			ext = ".png"
			err = png.Encode(&buf, scaled)
		} else {
			err = jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: 84})
		}
		if err != nil {
			return nil, err
		}
		digest := hash(buf.Bytes())
		name := "v-" + m.ID + "-" + digest + ext
		if _, ok := written[name]; !ok {
			file := filepath.Join(dir, name)
			if old, e := os.ReadFile(file); e == nil && hash(old) == digest {
				written[name] = false
			} else {
				if e == nil {
					if e = os.Remove(file); e != nil {
						return nil, e
					}
				}
				if e = writeNew(file, buf.Bytes()); e != nil {
					return nil, e
				}
				written[name] = true
			}
		}
		out = append(out, store.Variant{Role: t.role, Width: t.w, Height: t.h, MIME: mime, Digest: digest, Storage: name})
	}
	return out, nil
}
func Select(vs []store.Variant, role string, width int) (store.Variant, error) {
	var list []store.Variant
	for _, v := range vs {
		if v.Role == role {
			list = append(list, v)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Width < list[j].Width })
	if len(list) == 0 {
		return store.Variant{}, fmt.Errorf("missing %s image", role)
	}
	for _, v := range list {
		if v.Width >= width {
			return v, nil
		}
	}
	return list[len(list)-1], nil
}

// BrandImage keeps a small, metadata-free PNG in the settings snapshot so
// drafts, backups and release rollbacks carry their own identity.
func BrandImage(name string, r io.Reader) ([]byte, error) {
	processing.Lock()
	defer processing.Unlock()
	_, img, _, _, err := decode(name, r)
	if err != nil {
		return nil, err
	}
	w, h := dimensions(img.Bounds().Dx(), img.Bounds().Dy(), 128, 128)
	var buf bytes.Buffer
	err = png.Encode(&buf, resize(img, w, h))
	return buf.Bytes(), err
}

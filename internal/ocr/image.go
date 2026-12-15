package ocr

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"

	_ "golang.org/x/image/webp"
)

// Image is a non-premultiplied RGBA raster, matching Canvas ImageData.
type Image struct {
	W   int
	H   int
	Pix []byte // len = W*H*4
}

func newImage(w, h int) *Image {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &Image{W: w, H: h, Pix: make([]byte, w*h*4)}
}

const maxDecodedPixels = 80_000_000

// decodeImage decodes PNG, JPEG or WebP bytes into RGBA pixels.
func decodeImage(data []byte) (*Image, error) {
	if len(data) < 8 {
		return nil, errors.New("图片数据为空")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("无法解析图片：%v", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxDecodedPixels {
		return nil, errors.New("图片尺寸过大")
	}
	var src image.Image
	switch format {
	case "jpeg":
		src, err = jpeg.Decode(bytes.NewReader(data))
	case "png":
		src, err = png.Decode(bytes.NewReader(data))
	default:
		src, _, err = image.Decode(bytes.NewReader(data))
	}
	if err != nil {
		return nil, fmt.Errorf("无法解析图片：%v", err)
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, errors.New("图片尺寸无效")
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return &Image{W: w, H: h, Pix: dst.Pix}, nil
}

func (im *Image) fillWhite() {
	for i := 0; i < len(im.Pix); i += 4 {
		im.Pix[i] = 255
		im.Pix[i+1] = 255
		im.Pix[i+2] = 255
		im.Pix[i+3] = 255
	}
}

// crop returns an integer-aligned copy of the rectangle, clamped to the image.
func (im *Image) crop(x, y, w, h int) *Image {
	if x < 0 {
		w += x
		x = 0
	}
	if y < 0 {
		h += y
		y = 0
	}
	if x+w > im.W {
		w = im.W - x
	}
	if y+h > im.H {
		h = im.H - y
	}
	if w <= 0 || h <= 0 {
		return newImage(0, 0)
	}
	out := newImage(w, h)
	for row := 0; row < h; row++ {
		srcOff := ((y+row)*im.W + x) * 4
		dstOff := row * w * 4
		copy(out.Pix[dstOff:dstOff+w*4], im.Pix[srcOff:srcOff+w*4])
	}
	return out
}

// rotateCCW90 rotates the image 90 degrees counter-clockwise, matching
// canvas translate(0, width); rotate(-PI/2); drawImage(...).
func (im *Image) rotateCCW90() *Image {
	out := newImage(im.H, im.W)
	for y := 0; y < im.H; y++ {
		for x := 0; x < im.W; x++ {
			nx := y
			ny := im.W - 1 - x
			src := (y*im.W + x) * 4
			dst := (ny*out.W + nx) * 4
			copy(out.Pix[dst:dst+4], im.Pix[src:src+4])
		}
	}
	return out
}

// scaleBilinear resizes the image with half-pixel-center bilinear sampling,
// the same interpolation OpenCV's INTER_LINEAR uses for recognition crops and
// a close match for canvas drawImage's smoothing.
func (im *Image) scaleBilinear(dw, dh int) *Image {
	if dw <= 0 || dh <= 0 || im.W <= 0 || im.H <= 0 {
		return newImage(0, 0)
	}
	if dw == im.W && dh == im.H {
		out := newImage(dw, dh)
		copy(out.Pix, im.Pix)
		return out
	}
	out := newImage(dw, dh)
	scaleX := float64(im.W) / float64(dw)
	scaleY := float64(im.H) / float64(dh)
	type tap struct {
		i0, i1 int
		f      float64
	}
	xtaps := make([]tap, dw)
	for x := 0; x < dw; x++ {
		sx := (float64(x)+0.5)*scaleX - 0.5
		if sx < 0 {
			sx = 0
		}
		if sx > float64(im.W-1) {
			sx = float64(im.W - 1)
		}
		x0 := int(math.Floor(sx))
		f := sx - float64(x0)
		x1 := x0 + 1
		if x1 >= im.W {
			x1 = im.W - 1
		}
		xtaps[x] = tap{x0, x1, f}
	}
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(im.H-1) {
			sy = float64(im.H - 1)
		}
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		if y1 >= im.H {
			y1 = im.H - 1
		}
		row0 := im.Pix[y0*im.W*4:]
		row1 := im.Pix[y1*im.W*4:]
		dstRow := out.Pix[y*dw*4:]
		for x := 0; x < dw; x++ {
			t := xtaps[x]
			w00 := (1 - t.f) * (1 - fy)
			w10 := t.f * (1 - fy)
			w01 := (1 - t.f) * fy
			w11 := t.f * fy
			p00 := row0[t.i0*4:]
			p10 := row0[t.i1*4:]
			p01 := row1[t.i0*4:]
			p11 := row1[t.i1*4:]
			d := dstRow[x*4:]
			for c := 0; c < 4; c++ {
				v := float64(p00[c])*w00 + float64(p10[c])*w10 + float64(p01[c])*w01 + float64(p11[c])*w11
				iv := int(math.Round(v))
				if iv < 0 {
					iv = 0
				} else if iv > 255 {
					iv = 255
				}
				d[c] = byte(iv)
			}
		}
	}
	return out
}

// scaleChannelBilinear resizes a single 8-bit channel with half-pixel-center
// bilinear sampling, like OpenCV's INTER_LINEAR (cv.resize default).
func scaleChannelBilinear(src []byte, sw, sh, dw, dh int) []byte {
	dst := make([]byte, dw*dh)
	if dw <= 0 || dh <= 0 || sw <= 0 || sh <= 0 {
		return dst
	}
	scaleX := float64(sw) / float64(dw)
	scaleY := float64(sh) / float64(dh)
	type tap struct {
		i0, i1 int
		f      float64
	}
	xtaps := make([]tap, dw)
	for x := 0; x < dw; x++ {
		sx := (float64(x)+0.5)*scaleX - 0.5
		if sx < 0 {
			sx = 0
		}
		if sx > float64(sw-1) {
			sx = float64(sw - 1)
		}
		x0 := int(math.Floor(sx))
		f := sx - float64(x0)
		x1 := x0 + 1
		if x1 >= sw {
			x1 = sw - 1
		}
		xtaps[x] = tap{x0, x1, f}
	}
	for y := 0; y < dh; y++ {
		sy := (float64(y)+0.5)*scaleY - 0.5
		if sy < 0 {
			sy = 0
		}
		if sy > float64(sh-1) {
			sy = float64(sh - 1)
		}
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		if y1 >= sh {
			y1 = sh - 1
		}
		row0 := src[y0*sw:]
		row1 := src[y1*sw:]
		dstRow := dst[y*dw:]
		for x := 0; x < dw; x++ {
			t := xtaps[x]
			w00 := (1 - t.f) * (1 - fy)
			w10 := t.f * (1 - fy)
			w01 := (1 - t.f) * fy
			w11 := t.f * fy
			v := float64(row0[t.i0])*w00 + float64(row0[t.i1])*w10 + float64(row1[t.i0])*w01 + float64(row1[t.i1])*w11
			iv := int(math.Round(v))
			if iv < 0 {
				iv = 0
			} else if iv > 255 {
				iv = 255
			}
			dstRow[x] = byte(iv)
		}
	}
	return dst
}

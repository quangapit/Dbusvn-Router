package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	_ "image/jpeg"
	"image/png"
)

// trayIconForSetIcon normalises an uploaded tray icon into ICO bytes.
//
// getlantern/systray on Windows hands the bytes to LoadImage as an .ico file,
// so a PNG/JPEG uploaded from the dashboard would not display without this
// conversion. Existing ICO bytes are passed through untouched; unsupported or
// corrupt images return an error so the caller keeps the embedded tray.ico.
func trayIconForSetIcon(data []byte) ([]byte, error) {
	if len(data) >= 6 && data[0] == 0 && data[1] == 0 && data[2] == 1 && data[3] == 0 {
		return data, nil
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	sizes := []int{16, 32, 48, 64, 256}
	entries := make([][]byte, 0, len(sizes))
	for _, size := range sizes {
		scaled := scaleTrayIcon(img, size)
		var buf bytes.Buffer
		if err := png.Encode(&buf, scaled); err != nil {
			return nil, err
		}
		entries = append(entries, buf.Bytes())
	}

	total := 6 + 16*len(entries)
	for _, entry := range entries {
		total += len(entry)
	}
	out := bytes.NewBuffer(make([]byte, 0, total))
	out.Write([]byte{0, 0, 1, 0})
	_ = binary.Write(out, binary.LittleEndian, uint16(len(entries)))
	offset := 6 + 16*len(entries)
	for i, entry := range entries {
		size := sizes[i]
		dim := byte(size)
		if size >= 256 {
			dim = 0
		}
		out.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(out, binary.LittleEndian, uint16(1))
		_ = binary.Write(out, binary.LittleEndian, uint16(32))
		_ = binary.Write(out, binary.LittleEndian, uint32(len(entry)))
		_ = binary.Write(out, binary.LittleEndian, uint32(offset))
		offset += len(entry)
	}
	for _, entry := range entries {
		out.Write(entry)
	}
	return out.Bytes(), nil
}

func scaleTrayIcon(src image.Image, size int) image.Image {
	bounds := src.Bounds()
	sw, sh := bounds.Dx(), bounds.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	if sw <= 0 || sh <= 0 {
		return dst
	}
	scale := float64(size) / float64(sw)
	if s := float64(size) / float64(sh); s < scale {
		scale = s
	}
	dw := int(float64(sw) * scale)
	dh := int(float64(sh) * scale)
	if dw < 1 {
		dw = 1
	}
	if dh < 1 {
		dh = 1
	}
	ox, oy := (size-dw)/2, (size-dh)/2
	for y := 0; y < dh; y++ {
		sy := bounds.Min.Y + y*sh/dh
		for x := 0; x < dw; x++ {
			sx := bounds.Min.X + x*sw/dw
			dst.Set(ox+x, oy+y, color.NRGBAModel.Convert(src.At(sx, sy)))
		}
	}
	return dst
}

package files_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"workbench/internal/files"
)

// The page keeps a picture's place free, so the size must be the one that people see.
func TestPictureSizes(t *testing.T) {
	t.Parallel()
	s := setUp(t, 1_000_000)
	for name, try := range map[string]struct {
		content       string
		width, height int
	}{
		"PNG":                      {pngOf(30, 20), 30, 20},
		"GIF":                      {gifOf(30, 20), 30, 20},
		"JPEG":                     {jpegOf(30, 20, nil), 30, 20},
		"JPEG, upside down":        {jpegOf(30, 20, turned(binary.BigEndian, 3)), 30, 20},
		"JPEG, a quarter turn":     {jpegOf(30, 20, turned(binary.BigEndian, 6)), 20, 30},
		"JPEG, the other way":      {jpegOf(30, 20, turned(binary.LittleEndian, 8)), 20, 30},
		"JPEG, a note of nonsense": {jpegOf(30, 20, turned(binary.LittleEndian, 77)), 30, 20},
		"JPEG, a broken note":      {jpegOf(30, 20, []byte("II*\x00\xff\xff\xff\xff")), 30, 20},
		"JPEG, a short note":       {jpegOf(30, 20, []byte("MM\x00*")), 30, 20},
		"WebP":                     {webpOf("VP8 ", "\x00\x00\x00\x9d\x01\x2a\x1e\x00\x14\x00"), 30, 20},
		"WebP, lossless":           {webpOf("VP8L", "\x2f\x1d\xc0\x04\x00\x00\x00\x00\x00\x00"), 30, 20},
		"WebP with extras":         {webpOf("VP8X", "\x00\x00\x00\x00\x1d\x00\x00\x13\x00\x00"), 30, 20},
		// These are only downloaded.
		"PNG without a width": {pngSaying(0, 20), 0, 0},
		"PNG, far too wide":   {pngSaying(30_001, 1), 0, 0},
		"PNG, a huge one":     {pngSaying(30_000, 30_000), 0, 0},
		"JPEG that ends":      {jpegOf(30, 20, nil)[:20], 0, 0},
		"WebP that ends":      {webpOf("VP8 ", "\x00"), 0, 0},
		"WebP, unknown kind":  {webpOf("VP9 ", "0123456789"), 0, 0},
	} {
		file := s.upload(t, name, try.content)
		if file.Width != try.width || file.Height != try.height || (file.Type == files.Unknown) != (try.width == 0) {
			t.Errorf("%s: %+v, want %d x %d", name, file, try.width, try.height)
		}
	}
}

func picture(width, height int) image.Image {
	return image.NewPaletted(image.Rect(0, 0, width, height), color.Palette{color.Black, color.White})
}

func pngOf(width, height int) string {
	var all bytes.Buffer
	must(png.Encode(&all, picture(width, height)))
	return all.String()
}

func gifOf(width, height int) string {
	var all bytes.Buffer
	must(gif.Encode(&all, picture(width, height), nil))
	return all.String()
}

// jpegOf puts a note into the picture, as a phone does.
func jpegOf(width, height int, note []byte) string {
	var all bytes.Buffer
	must(jpeg.Encode(&all, picture(width, height), nil))
	if note == nil {
		return all.String()
	}
	block := append([]byte("Exif\x00\x00"), note...)
	head := binary.BigEndian.AppendUint16([]byte("\xff\xe1"), uint16(len(block)+2))
	return all.String()[:2] + string(head) + string(block) + all.String()[2:]
}

// turned writes a note with another line before the one that says how to turn the picture.
func turned(order binary.AppendByteOrder, how uint16) []byte {
	note := []byte("MM\x00*")
	if order.AppendUint16(nil, 1)[0] == 1 {
		note = []byte("II*\x00")
	}
	note = order.AppendUint16(order.AppendUint32(note, 8), 2)
	for _, line := range [][2]uint16{{0x0100, 5}, {0x0112, how}} {
		note = order.AppendUint16(order.AppendUint16(note, line[0]), 3)
		note = order.AppendUint16(order.AppendUint32(note, 1), line[1])
		note = append(note, 0, 0)
	}
	return note
}

func webpOf(kind, block string) string {
	return "RIFF\x00\x01\x00\x00WEBP" + kind + "\x0a\x00\x00\x00" + block
}

// pngSaying is a small picture whose header claims another size.
func pngSaying(width, height uint32) string {
	content := []byte(pngOf(3, 2))
	binary.BigEndian.PutUint32(content[16:], width)
	binary.BigEndian.PutUint32(content[20:], height)
	binary.BigEndian.PutUint32(content[29:], crc32.ChecksumIEEE(content[12:29]))
	return string(content)
}

func must(err error) {
	if err != nil {
		panic(err)
	}
}

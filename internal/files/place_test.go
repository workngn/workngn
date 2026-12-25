package files_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"

	"workbench/internal/files"
)

// What a phone writes: 48° 51' 30" North, and the same as text, which other programs write.
var (
	numbers = "\x00\x00\x00\x30\x00\x00\x00\x01\x00\x00\x00\x33\x00\x00\x00\x01\x00\x00\x00\x1e\x00\x00\x00\x01"
	xmp     = `<x:xmpmeta><rdf:Description exif:GPSLatitude="48,51.5N" exif:GPSLongitude = '2,17.6E' tiff:Make="Phone" drone-dji:GpsLatitude="+48.8584"><exif:GPSAltitude>35/1</exif:GPSAltitude></rdf:Description></x:xmpmeta>`
	movie   = "\x00\x00\x00\x22\xa9xyz\x00\x12\x15\xc7+48.8584+002.2945/"
)

// placed writes a note that says how the picture is turned, who made the camera, and where it was.
func placed(how uint16) []byte {
	order := binary.BigEndian
	line := func(note []byte, tag, kind uint16, count uint32, value string) []byte {
		note = order.AppendUint32(order.AppendUint16(order.AppendUint16(note, tag), kind), count)
		return append(note, value...)
	}
	note := append([]byte("MM\x00*\x00\x00\x00\x08"), 0, 3)
	note = line(note, 0x010f, 2, 4, "Cam\x00")
	note = line(note, 0x0112, 3, 1, string([]byte{0, byte(how), 0, 0}))
	note = line(note, 0x8825, 4, 1, "\x00\x00\x00\x32") // the list of the place begins at 50
	note = append(note, 0, 0, 0, 0, 0, 2)
	note = line(note, 1, 2, 2, "N\x00\x00\x00")
	note = line(note, 2, 5, 3, "\x00\x00\x00\x50") // the numbers are at 80
	note = append(note, 0, 0, 0, 0)
	return append(note, numbers...)
}

// damaged is a photo with something wrong in its note.
func damaged(at int, value string) string {
	note := placed(6)
	copy(note[at:], value)
	return jpegOf(30, 20, note)
}

func pngChunk(kind, content string) string {
	chunk := append(binary.BigEndian.AppendUint32(nil, uint32(len(content))), kind+content...)
	return string(binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:])))
}

func webpChunk(kind, content string) string {
	return kind + string(binary.LittleEndian.AppendUint32(nil, uint32(len(content)))) + content
}

// Whoever gets a picture must not learn where it was taken. Everything else in the file stays.
func TestPicturesForgetTheirPlace(t *testing.T) {
	t.Parallel()
	s := setUp(t, 10_000_000)
	note := string(placed(6))
	photo := jpegOf(30, 20, placed(6))
	drawing := pngOf(30, 20)
	webp := webpOf("VP8X", "\x0c\x00\x00\x00\x1d\x00\x00\x13\x00\x00")
	apart := strings.Repeat("-", 64<<10)
	for name, content := range map[string]string{
		"JPEG":                    photo,
		"JPEG with another in it": photo + apart[:65_500] + photo, // across two pieces that are read
		"JPEG with text":          photo[:2] + "\xff\xe1" + string(binary.BigEndian.AppendUint16(nil, uint16(len(xmp)+31))) + "http://ns.adobe.com/xap/1.0/\x00" + xmp + photo[2:],
		"JPEG, a list too long":   damaged(8, "\xff\xff"),
		"JPEG, a place too long":  damaged(50, "\xff\xff"),
		"JPEG with a movie":       photo + movie,
		"PNG":                     drawing[:33] + pngChunk("eXIf", note) + pngChunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+xmp) + drawing[33:],
		"WebP":                    webp + webpChunk("EXIF", note) + webpChunk("XMP ", xmp),
		"GIF":                     gifOf(3, 2) + xmp,
		"AVIF":                    "\x00\x00\x00\x18ftypavif\x00\x00\x00\x00mif1avif" + apart + "\x00\x00\x00\x00" + note + apart,
		"HEIC":                    "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic" + apart + "\x00\x00\x00\x06Exif\x00\x00" + note + apart + xmp,
	} {
		file := s.upload(t, name, content)
		got := s.read(t, file.ID)
		for _, place := range []string{numbers, "48,51", "2,17", "35/1", "48.8584"} {
			if strings.Contains(got, place) {
				t.Errorf("%s: the place is still there: %q", name, place)
			}
		}
		changed := 0
		for i := range min(len(got), len(content)) {
			if got[i] != content[i] {
				changed++
			}
		}
		if len(got) != len(content) || changed > 150 {
			t.Errorf("%s: %d bytes became %d, and %d are different", name, len(content), len(got), changed)
		}
		if strings.Contains(content, "Cam\x00") && !strings.Contains(got, "Cam\x00") || strings.Count(got, `tiff:Make="Phone"`) != strings.Count(content, `tiff:Make="Phone"`) {
			t.Errorf("%s: lost more than the place", name)
		}
		if file.Type == files.Unknown && name != "HEIC" && name != "AVIF" { // these are only downloaded
			t.Errorf("%s: the page can't show it any more", name)
		}
		switch file.Type {
		case "image/jpeg":
			if file.Width != 20 || file.Height != 30 {
				t.Errorf("%s: the turn is lost: %+v", name, file)
			}
			if _, err := jpeg.Decode(strings.NewReader(got)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case "image/png":
			// Go checks the sum of every chunk, also of those that it doesn't use.
			if _, err := png.Decode(strings.NewReader(got)); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
}

// A picture without a place, a damaged one and any other file must stay as they are, to the last byte.
func TestOtherFilesStayAsTheyAre(t *testing.T) {
	t.Parallel()
	s := setUp(t, 10_000_000)
	photo := jpegOf(30, 20, placed(6))
	for name, content := range map[string]string{
		"no note":                    jpegOf(30, 20, nil),
		"a note without a place":     jpegOf(30, 20, turned(binary.LittleEndian, 6)),
		"the list is outside":        damaged(42, "\xff\xff\xff\xf0"),
		"the list is the note":       damaged(42, "\x00\x00\x00\x08"),
		"the list is something else": damaged(42, "\x00\x00\x00\x51"),
		"ends in the note":           photo[:50],
		"only a beginning":           "\xff\xd8\xff\xe1\xff\xffExif\x00\x00MM\x00*",
		"PNG that ends":              pngOf(3, 2)[:33] + pngChunk("eXIf", string(placed(6)))[:30],
		"a text about pictures":      "Exif\x00\x00" + string(placed(6)) + xmp + movie,
		"a web page":                 "<!DOCTYPE html>" + xmp,
		"a PDF":                      "%PDF-1.7" + xmp,
		"HEIC without a place": "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic\x00\x00\x00\x06Exif\x00\x00" + string(turned(binary.BigEndian, 6)) +
			"\x00\x00\x00\x00" + string(turned(binary.LittleEndian, 6)) + "\x00\x00\x00\x00MM\x00* and the picture itself",
		"a movie": "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42" + movie,
	} {
		if got := s.read(t, s.upload(t, name, content).ID); got != content {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// Nothing that arrives may stop the server, or change more than the notes of a picture.
func FuzzPlace(f *testing.F) {
	f.Add([]byte(jpegOf(30, 20, placed(6)) + xmp + movie))
	f.Add([]byte(pngOf(3, 2)[:33] + pngChunk("eXIf", string(placed(6))) + pngOf(3, 2)[33:]))
	f.Fuzz(func(t *testing.T, content []byte) {
		got := files.ForgetPlace(t, content)
		if len(got) != len(content) {
			t.Fatalf("%d bytes became %d", len(content), len(got))
		}
		if !bytes.Contains(content, []byte("GPS")) && !bytes.Contains(content, []byte("\x88\x25")) && !bytes.Contains(content, []byte("\x25\x88")) &&
			!bytes.Contains(content, []byte("\xa9xyz")) && !bytes.Equal(got, content) {
			t.Fatal("a file without a place changed")
		}
	})
}

// Someone could build a file that takes hours to look through.
func TestAFileFullOfNotesIsQuick(t *testing.T) {
	t.Parallel()
	note := "Exif\x00\x00MM\x00*\x00\x00\x00\x08\xff\xff"
	start := time.Now()
	for _, content := range []string{
		"\xff\xd8\xff" + strings.Repeat(note+strings.Repeat("\x88\x25\x00\x04\x00\x00\x00\x01\x00\x00\x00\x08", 2), files.SizeLimit/50),
		"\xff\xd8\xff" + strings.Repeat(`:GPSx=" "`, files.SizeLimit/10),
		pngOf(3, 2)[:33] + pngChunk("eXIf", string(placed(6))) + strings.Repeat(pngChunk("iTXt", ""), files.SizeLimit/13),
	} {
		files.ForgetPlace(t, []byte(content))
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
}

func TestPhotoKeepsItsTime(t *testing.T) {
	t.Parallel()
	const taken = "2025:06:12 14:35:08\x00"
	note := placed(6)
	// Replace the orientation entry with a pointer to an Exif list after the GPS values.
	copy(note[22:], "\x87\x69\x00\x04\x00\x00\x00\x01")
	binary.BigEndian.PutUint32(note[30:], uint32(len(note)))
	// One DateTimeOriginal entry, followed by the time itself.
	exif := len(note)
	note = append(note, "\x00\x01\x90\x03\x00\x02\x00\x00\x00\x14"...)
	note = binary.BigEndian.AppendUint32(note, uint32(exif+18))
	note = append(note, 0, 0, 0, 0)
	note = append(note, taken...)
	got := files.ForgetPlace(t, []byte(jpegOf(30, 20, note)))
	if bytes.Contains(got, []byte(numbers)) {
		t.Error("the photo still has its place")
	}
	if !bytes.Contains(got, note[22:34]) || !bytes.Contains(got, note[exif:]) {
		t.Error("the photo lost its time")
	}
}

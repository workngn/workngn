package files_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image/jpeg"
	"image/png"
	"regexp"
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

// A picture without a place and any other file must stay as they are, to the last byte.
func TestOtherFilesStayAsTheyAre(t *testing.T) {
	t.Parallel()
	s := setUp(t, 10_000_000)
	for name, content := range map[string]string{
		"an ordinary XMP":        pngOf(3, 2)[:33] + pngChunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00<x:xmpmeta><dc:title>GPS</dc:title></x:xmpmeta>") + pngOf(3, 2)[33:],
		"a compressed comment":   pngOf(3, 2)[:33] + pngChunk("zTXt", "Comment\x00\x00x") + pngChunk("tEXt", "Raw profile type icc\x00\nicc") + pngOf(3, 2)[33:],
		"no note":                jpegOf(30, 20, nil),
		"a note without a place": jpegOf(30, 20, turned(binary.LittleEndian, 6)),
		"only a beginning":       "\xff\xd8\xff\xe1\xff\xffExif\x00\x00MM\x00*",
		"a text about pictures":  "Exif\x00\x00" + string(placed(6)) + xmp + movie,
		"a web page":             "<!DOCTYPE html>" + xmp,
		"a PDF":                  "%PDF-1.7" + xmp,
		"HEIC without a place": "\x00\x00\x00\x18ftypheic\x00\x00\x00\x00mif1heic\x00\x00\x00\x06Exif\x00\x00" + string(turned(binary.BigEndian, 6)) +
			"\x00\x00\x00\x00" + string(turned(binary.LittleEndian, 6)) + "\x00\x00\x00\x00MM\x00* and the picture itself",
		"a movie": "\x00\x00\x00\x18ftypisom\x00\x00\x00\x00isommp42" + movie,
	} {
		if got := s.read(t, s.upload(t, name, content).ID); got != content {
			t.Errorf("%s: the file changed", name)
		}
	}
}

// jpegWithText puts XMP into a photo, as a part of its own.
func jpegWithText(name, text string) string {
	photo, text := jpegOf(30, 20, nil), name+"\x00"+text
	return photo[:2] + "\xff\xe1" + string(binary.BigEndian.AppendUint16(nil, uint16(len(text)+2))) + text + photo[2:]
}

// A note in an unusual or damaged form goes as a whole. The picture and its turn stay.
func TestNotesThatCantBeReadGo(t *testing.T) {
	t.Parallel()
	const secret = "48,51.5N"
	xmpOf := func(place string) string {
		return "<x:xmpmeta><rdf:RDF><rdf:Description xmlns:xmp='http://ns.adobe.com/xap/1.0/'>" + place + "</rdf:Description></rdf:RDF></x:xmpmeta>"
	}
	texts := map[string]string{
		"a space":       "<exif:GPSLatitude >" + secret + "</exif:GPSLatitude>",
		"an attribute":  "<exif:GPSLatitude xml:lang='en'>" + secret + "</exif:GPSLatitude>",
		"a part inside": "<exif:GPSLatitude>\n<rdf:value>" + secret + "</rdf:value></exif:GPSLatitude>",
		"a comment":     "<exif:GPSLatitude><!-- -->" + secret + "</exif:GPSLatitude>",
		"no prefix":     "<GPSLatitude>" + secret + "</GPSLatitude>",
		"small letters": "<a:b c:gpslatitude='" + secret + "'/>",
		"a > in it":     `<a:b exif:GPSLatitude=">` + secret + `"/>`,
		"own prefix":    `<a:b xmlns:GPS="x" GPS:Latitude="` + secret + `"/>`,
	}
	drawing := pngOf(30, 20)
	inPNG := func(chunk string) string { return drawing[:33] + chunk + drawing[33:] }
	contents := map[string]string{
		"PNG, compressed XMP": inPNG(pngChunk("iTXt", "XML:com.adobe.xmp\x00\x01\x00\x00\x00"+secret)),
		"PNG, raw profile":    inPNG(pngChunk("zTXt", "Raw profile type exif\x00\x00"+secret)),
		"PNG, raw text":       inPNG(pngChunk("tEXt", "Raw profile type APP1\x00"+secret)),
		"JPEG, more XMP":      jpegWithText("http://ns.adobe.com/xmp/extension/", "<exif:GPSLatitude >"+secret),
		"JPEG with a movie":   jpegOf(30, 20, nil) + "\x00\x00\x00\x20\xa9xyz\x00\x00\x00\x18data\x00\x00\x00\x01\x00\x00\x00\x00" + secret,
	}
	for name, text := range texts {
		contents["JPEG, "+name] = jpegWithText("http://ns.adobe.com/xap/1.0/", xmpOf(text))
		contents["PNG, "+name] = inPNG(pngChunk("iTXt", "XML:com.adobe.xmp\x00\x00\x00\x00\x00"+xmpOf(text)))
		contents["WebP, "+name] = webpOf("VP8X", "\x04\x00\x00\x00\x1d\x00\x00\x13\x00\x00") + webpChunk("XMP ", xmpOf(text))
	}
	for name, content := range contents {
		got := string(files.ForgetPlace(t, []byte(content)))
		if strings.Contains(got, secret) || len(got) != len(content) {
			t.Errorf("%s: the place is still there, or the length changed", name)
		}
		var err error
		if strings.HasPrefix(name, "JPEG") {
			_, err = jpeg.Decode(strings.NewReader(got))
		} else if strings.HasPrefix(name, "PNG") {
			_, err = png.Decode(strings.NewReader(got))
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}

	s := setUp(t, 10_000_000)
	for name, content := range map[string]string{
		"a list too long":       damaged(8, "\xff\xff"),
		"a place too long":      damaged(50, "\xff\xff"),
		"a place outside":       damaged(42, "\xff\xff\xff\xf0"),
		"a place at the start":  damaged(42, "\x00\x00\x00\x08"),
		"a place somewhere":     damaged(42, "\x00\x00\x00\x52"),
		"another kind of place": damaged(36, "\x00\x07"),
		"an unknown value":      damaged(66, "\x00\x63"),
	} {
		file := s.upload(t, name, content)
		got := s.read(t, file.ID)
		if strings.Contains(got, numbers) || strings.Contains(got, "Cam\x00") || len(got) != len(content) {
			t.Errorf("%s: the note is still there, or the length changed", name)
		}
		if file.Width != 20 || file.Height != 30 {
			t.Errorf("%s: the turn is lost: %+v", name, file)
		}
		if _, err := jpeg.Decode(strings.NewReader(got)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	list := string(placed(6)[:36]) + "\x00\x0d" + string(placed(6)[38:]) // the pointer has a kind of its own
	if got := files.ForgetPlace(t, []byte(jpegOf(30, 20, []byte(list)))); bytes.Contains(got, []byte(numbers)) || !bytes.Contains(got, []byte("Cam\x00")) {
		t.Error("the place is still there, or more than the place is lost")
	}
	note := string(placed(6))
	again := "\x00\x00" + webpChunk("EXIF", "Exif\x00\x00"+strings.Replace(note, "\x00\x00\x00\x50", "\x00\x00\xff\x50", 1))
	for name, content := range map[string]string{
		"WebP": webpOf("VP8X", "\x08\x00\x00\x00\x1d\x00\x00\x13\x00\x00") + again,
		"PNG":  inPNG(pngChunk("eXIf", strings.Replace(note, "\x00\x00\x00\x50", "\x00\x00\xff\x50", 1))),
		"ends": jpegOf(30, 20, placed(6))[:104],
	} {
		if got := files.ForgetPlace(t, []byte(content)); bytes.Contains(got, []byte(numbers[:8])) {
			t.Errorf("%s: the place is still there", name)
		}
	}
}

// Nothing that arrives may stop the server, or change more than the notes of a picture.
func FuzzPlace(f *testing.F) {
	notes := regexp.MustCompile(`(?i)exif|gps|XML:com|raw profile`)
	f.Add([]byte(jpegOf(30, 20, placed(6)) + xmp + movie))
	f.Add([]byte(pngOf(3, 2)[:33] + pngChunk("eXIf", string(placed(6))) + pngOf(3, 2)[33:]))
	f.Fuzz(func(t *testing.T, content []byte) {
		got := files.ForgetPlace(t, content)
		if len(got) != len(content) {
			t.Fatalf("%d bytes became %d", len(content), len(got))
		}
		if notes.Match(content) {
			return // these can go as a whole
		}
		if !bytes.Contains(content, []byte("GPS")) && !bytes.Contains(content, []byte("\x88\x25")) && !bytes.Contains(content, []byte("\x25\x88")) &&
			!bytes.Contains(content, []byte("\xa9xyz")) && !bytes.Equal(got, content) {
			t.Fatal("a file without a place changed")
		}
	})
}

// Someone could build a file that takes hours to look through. Past the limits, a picture is refused,
// because a place behind them could stay.
func TestAFileFullOfNotesIsQuick(t *testing.T) {
	t.Parallel()
	note := "Exif\x00\x00MM\x00*\x00\x00\x00\x08\xff\xff" + strings.Repeat("\x88\x25\x00\x04\x00\x00\x00\x01\x00\x00\x00\x08", 2)
	png := pngOf(3, 2)[:33] + pngChunk("eXIf", string(placed(6)))
	// 900 of them, below the limit, spread over the largest file
	spread := func(what string) string {
		return strings.Repeat(what+strings.Repeat(" ", files.SizeLimit/900-len(what)-1), 900)
	}
	start := time.Now()
	for name, one := range map[string]struct {
		content string
		refused bool
	}{
		"notes":              {"\xff\xd8\xff" + strings.Repeat(note, files.SizeLimit/50), true},
		"places as text":     {"\xff\xd8\xff" + strings.Repeat(`:GPSx=" "`, files.SizeLimit/10), true},
		"unusual places":     {gifOf(3, 2) + strings.Repeat("<GPS ", files.SizeLimit/5), true},
		"starts of XMP":      {gifOf(3, 2) + "<GPS " + strings.Repeat("<rdf:RDF", files.SizeLimit/9), true},
		"parts":              {png + strings.Repeat(pngChunk("iTXt", ""), files.SizeLimit/13), true},
		"spread notes":       {"\xff\xd8\xff" + spread(note), false},
		"spread in a JPEG":   {"\xff\xd8\xff" + spread("<GPS "), false},
		"spread in a GIF":    {gifOf(3, 2) + spread("<GPS "), false},
		"spread long notes":  {gifOf(3, 2) + spread("EXIF\xff\xff\xff\x7f"), false},
		"spread in the text": {gifOf(3, 2) + "<x:xmpmeta" + spread("<GPS ") + "</x:xmpmeta>", false},
	} {
		if _, err := files.TryForgetPlace(t, []byte(one.content)); errors.Is(err, files.ErrTooManyNotes) != one.refused || !one.refused && err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
}

// XMP can be long, and a place in it can stand far from its start and its end.
func TestALongXMPGoesAsAWhole(t *testing.T) {
	t.Parallel()
	far := strings.Repeat(" ", 5<<20)
	got := files.ForgetPlace(t, []byte(gifOf(3, 2)+"<x:xmpmeta>"+far+`<exif:GPSLatitude><b>48,51.5N</b>`+far+"</x:xmpmeta>after"))
	if bytes.Contains(got, []byte("48,51.5N")) || !bytes.HasSuffix(got, []byte("after")) {
		t.Error("the place is still there, or more than the XMP went")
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

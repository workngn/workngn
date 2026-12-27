package files

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

// The first list holds a turn and a pointer to a GPS list with one entry.
func turnNote(order binary.ByteOrder, turn uint16) []byte {
	note := make([]byte, 56)
	if order == binary.BigEndian {
		copy(note, "MM")
	} else {
		copy(note, "II")
	}
	order.PutUint16(note[2:], 42)
	order.PutUint32(note[4:], 8)
	order.PutUint16(note[8:], 2)
	order.PutUint16(note[10:], 0x112)
	order.PutUint16(note[12:], 3)
	order.PutUint32(note[14:], 1)
	order.PutUint16(note[18:], turn)
	order.PutUint16(note[22:], 0x8825)
	order.PutUint16(note[24:], 4)
	order.PutUint32(note[26:], 1)
	order.PutUint32(note[30:], 38)
	order.PutUint16(note[38:], 1)
	order.PutUint16(note[40:], 1)
	order.PutUint16(note[42:], 2)
	order.PutUint32(note[44:], 2)
	note[48] = 'N'
	return note
}

func withTurn(t *testing.T, kind string, note []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	picture := image.NewRGBA(image.Rect(0, 0, 30, 20))
	var err error
	switch kind {
	case "image/jpeg":
		err = jpeg.Encode(&b, picture, nil)
	case "image/png":
		err = png.Encode(&b, picture)
	case "image/gif":
		err = gif.Encode(&b, picture, nil)
	case "image/webp":
		// An odd-sized lossless block and its pad byte precede the note.
		data := []byte("RIFF0000WEBPVP8X\x0a\x00\x00\x00\x08\x00\x00\x00\x1d\x00\x00\x13\x00\x00VP8L\x09\x00\x00\x00\x2f\x1d\xc0\x04\x00\x88\x88\xfe\x07\x00EXIF")
		data = binary.LittleEndian.AppendUint32(data, uint32(len(note)))
		data = append(data, note...)
		if len(note)%2 != 0 {
			data = append(data, 0)
		}
		binary.LittleEndian.PutUint32(data[4:], uint32(len(data)-8))
		return data
	}
	if err != nil {
		t.Fatal(err)
	}
	var block []byte
	var at int
	switch kind {
	case "image/jpeg":
		at = 2
		block = binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(note)+8))
		block = append(block, "Exif\x00\x00"...)
		block = append(block, note...)
	case "image/png":
		at = 33 // after IHDR
		block = binary.BigEndian.AppendUint32(nil, uint32(len(note)))
		block = append(block, "eXIf"...)
		block = append(block, note...)
		block = binary.BigEndian.AppendUint32(block, crc32.ChecksumIEEE(block[4:]))
	case "image/gif":
		// GIF has no turn. A note in a comment must have no effect.
		at = b.Len() - 1
		block = append([]byte{0x21, 0xfe, byte(len(note))}, note...)
		block = append(block, 0)
	}
	return bytes.Join([][]byte{b.Bytes()[:at], block, b.Bytes()[at:]}, nil)
}

func checkTurn(t *testing.T, kind string, data []byte, w, h int) {
	t.Helper()
	width, height, err := pictureSize(kind, bytes.NewReader(data))
	if err != nil || width != w || height != h {
		t.Errorf("%s: got %dx%d, %v, want %dx%d", kind, width, height, err, w, h)
	}
}

func TestTurnedPictures(t *testing.T) {
	for _, kind := range []string{"image/jpeg", "image/png", "image/webp", "image/gif"} {
		for _, order := range []binary.ByteOrder{binary.LittleEndian, binary.BigEndian} {
			for turn := uint16(1); turn <= 8; turn++ {
				t.Run(fmt.Sprint(kind, "/", order, "/", turn), func(t *testing.T) {
					note := turnNote(order, turn)
					data := withTurn(t, kind, note)
					w, h := 30, 20
					// Chrome and Firefox don't turn a WebP. Safari alone does.
					if (kind == "image/jpeg" || kind == "image/png") && turn >= 5 {
						w, h = h, w
					}
					checkTurn(t, kind, data, w, h)
					if kind != "image/gif" {
						kept := ForgetPlace(t, data)
						if bytes.Contains(kept, note) {
							t.Fatal("place still present")
						}
						checkTurn(t, kind, kept, w, h)
					}
				})
			}
		}
	}
}

func TestBrokenTurns(t *testing.T) {
	folder, err := OpenFolder(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer folder.root.Close()
	service := New(nil, folder, 1_000_000)
	var id int
	note := turnNote(binary.LittleEndian, 6)
	many := bytes.Clone(note)
	binary.LittleEndian.PutUint32(many[14:], 0xffffffff)
	for _, kind := range []string{"image/jpeg", "image/png", "image/webp"} {
		for name, bad := range map[string][]byte{
			"empty":       nil,
			"short":       note[:19],
			"invalid":     turnNote(binary.BigEndian, 9),
			"many values": many,
			"bad offset":  []byte("II*\x00\xff\xff\xff\xff"),
		} {
			t.Run(kind+"/"+name, func(t *testing.T) {
				data := withTurn(t, kind, bad)
				checkTurn(t, kind, data, 30, 20)
				id++
				file := File{ID: fmt.Sprint(id), Size: int64(len(data))}
				if err := service.receive(&file, bytes.NewReader(data)); err != nil || file.Type != kind {
					t.Fatalf("upload: %v, type %q", err, file.Type)
				}
			})
		}
	}
}

// Chrome, Firefox and Safari still turn a picture whose note says that its list is longer than it is.
func TestAnEndlessListStillTurns(t *testing.T) {
	note := turnNote(binary.LittleEndian, 6)
	binary.LittleEndian.PutUint16(note[8:], 65535)
	for _, kind := range []string{"image/jpeg", "image/png"} {
		checkTurn(t, kind, withTurn(t, kind, note), 20, 30)
	}
}

// Count every read, even after a seek.
type countedPicture struct {
	*bytes.Reader
	read int
}

func (p *countedPicture) Read(b []byte) (int, error) {
	n, err := p.Reader.Read(b)
	p.read += n
	return n, err
}

func TestAHugeTurnedPictureIsntUnpacked(t *testing.T) {
	data := withTurn(t, "image/png", turnNote(binary.BigEndian, 6))
	binary.BigEndian.PutUint32(data[16:], 20_000)
	binary.BigEndian.PutUint32(data[20:], 10_000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29]))
	data = append(data, make([]byte, 1<<20)...)
	input := &countedPicture{Reader: bytes.NewReader(data)}
	w, h, err := pictureSize("image/png", input)
	if err != nil || w != 10_000 || h != 20_000 || input.read > 16<<10 {
		t.Errorf("got %dx%d, %v, read %d bytes", w, h, err, input.read)
	}
}

// What browsers don't follow doesn't count here either.
func TestNotesThatBrowsersIgnore(t *testing.T) {
	note := turnNote(binary.LittleEndian, 6)
	data := withTurn(t, "image/png", note)
	block := bytes.Clone(data[33 : 45+len(note)])
	after := bytes.Join([][]byte{data[:33], data[45+len(note) : len(data)-12], block, data[len(data)-12:]}, nil)
	checkTurn(t, "image/png", after, 30, 20) // behind the picture itself

	data[41+len(note)] ^= 1 // wrong checksum
	checkTurn(t, "image/png", data, 30, 20)
	binary.BigEndian.PutUint32(data[33:], 0xffffffff)
	checkTurn(t, "image/png", data, 30, 20)

	many := bytes.Join([][]byte{data[:33], bytes.Repeat(make([]byte, 12), 1<<20)}, nil)
	input := &countedPicture{Reader: bytes.NewReader(many)}
	if _, _, err := pictureSize("image/png", input); err != nil || input.read > 64<<10 {
		t.Errorf("%v, read %d bytes", err, input.read)
	}
}

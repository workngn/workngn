package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"regexp"
	"slices"
)

// This file removes the place where a picture was taken. It writes zeros or spaces over the place and
// leaves every other byte alone. So the file keeps its length, nothing in it moves, and the picture
// and its turn stay as they were. What it can't read, it doesn't change.

// The brands of HEIC and AVIF, which phones make. Movies begin in the same way, with other brands.
var phonePictures = []string{"heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1", "avif", "avis"}

// mayHavePlace says whether forgetPlace knows this kind of file. start is its beginning.
func mayHavePlace(kind string, start []byte) bool {
	switch kind {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
		return true
	}
	return len(start) >= 12 && string(start[4:8]) == "ftyp" && slices.Contains(phonePictures, string(start[8:12]))
}

const (
	pieceSize  = 64 << 10
	longestTip = 64 // bytes that must follow the start of something to see what it is

	// Real pictures stay far below these. Without them, a file could be built that takes hours.
	mostFinds = 1000
	mostLines = 500
	mostParts = 100_000
)

var (
	// A place as text: in XMP, as exif:GPSLatitude="48,51.5N" or <exif:GPSLatitude>48,51.5N<. Some drones
	// write drone-dji:GpsLatitude.
	placeAsText = regexp.MustCompile(`^:(?:GPS|Gps)[A-Za-z]+(?:\s*=\s*(?:"([^"<>]+)"|'([^'<>]+)')|>([^<>]+)<)`)
	// In the short movie that some phones keep behind a photo: +48.8584+002.2945/
	placeInMovie = regexp.MustCompile(`^[+-][0-9.]+[+-][0-9.]+[0-9.+-]*/?`)
)

// forgetPlace looks through the whole file, because a photo can hold others, such as a preview.
func forgetPlace(file *os.File) error {
	info, err := file.Stat()
	if err != nil {
		return err
	}
	p := &placed{file: file, size: info.Size()}
	phone := bytes.HasSuffix(p.read(0, 8), []byte("ftyp")) // in a HEIC or AVIF, a note can begin without a name
	for at := int64(0); at < p.size && p.err == nil; at += pieceSize {
		piece := p.read(at, pieceSize+longestTip)
		p.each(piece, "Exif\x00\x00", func(i int) {
			end := p.size
			if head := p.read(at+int64(i)-4, 4); len(head) == 4 && head[0] == 0xff && head[1] == 0xe1 { // a JPEG says how long it is
				end = min(end, at+int64(i)-2+int64(binary.BigEndian.Uint16(head[2:])))
			}
			p.note(at+int64(i)+6, end)
		})
		p.each(piece, "EXIF", func(i int) { // WebP
			if head := piece[i:]; len(head) >= 8 {
				p.note(at+int64(i)+8, at+int64(i)+8+int64(binary.LittleEndian.Uint32(head[4:])))
			}
		})
		p.each(piece, "eXIf", func(i int) { // PNG
			if head := p.read(at+int64(i)-4, 4); len(head) == 4 {
				p.note(at+int64(i)+4, at+int64(i)+4+int64(binary.BigEndian.Uint32(head)))
			}
		})
		if phone {
			for _, start := range []string{"II*\x00", "MM\x00*"} {
				p.each(piece, "\x00\x00\x00\x00"+start, func(i int) { p.note(at+int64(i)+4, p.size) })
			}
		}
		for _, start := range []string{":GPS", ":Gps"} {
			p.each(piece, start, func(i int) {
				text := p.read(at+int64(i), 1000)
				found := placeAsText.FindSubmatchIndex(text)
				for group := 2; group < len(found); group += 2 {
					if found[group] >= 0 {
						p.write(at+int64(i+found[group]), bytes.Repeat([]byte(" "), found[group+1]-found[group]))
					}
				}
			})
		}
		p.each(piece, "\xa9xyz", func(i int) {
			text := p.read(at+int64(i)+8, 100) // after its length and language
			if found := placeInMovie.Find(text); found != nil {
				p.write(at+int64(i)+8, bytes.Repeat([]byte(" "), len(found)))
			}
		})
	}
	if p.changed {
		p.sumPNG()
	}
	if p.err == nil && p.changed {
		p.err = file.Sync()
	}
	return p.err
}

// placed is a file that is searched. After an error it does nothing more.
type placed struct {
	file    *os.File
	size    int64
	changed bool
	finds   int
	err     error
}

// each calls found for every start of what in the piece. What starts in the tip belongs to the next piece.
func (p *placed) each(piece []byte, what string, found func(at int)) {
	for from := 0; ; {
		i := bytes.Index(piece[from:], []byte(what))
		if i < 0 || from+i >= pieceSize || p.finds == mostFinds {
			return
		}
		p.finds++
		found(from + i)
		from += i + 1
	}
}

// read returns fewer bytes at the end of the file, and none outside.
func (p *placed) read(at int64, length int) []byte {
	if p.err != nil || at < 0 || at >= p.size {
		return nil
	}
	into := make([]byte, min(int64(length), p.size-at))
	n, err := p.file.ReadAt(into, at)
	if err != nil && !errors.Is(err, io.EOF) {
		p.err = err
	}
	return into[:n]
}

func (p *placed) write(at int64, value []byte) {
	if p.err == nil {
		_, p.err = p.file.WriteAt(value, at)
		p.changed = true
	}
}

// note removes the place from an Exif note, which is a list of lines with 12 bytes each. One of them
// says where the list about the place begins.
func (p *placed) note(start, end int64) {
	end = min(end, p.size)
	head := p.read(start, 8)
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(head, []byte("II*\x00")) {
		order = binary.LittleEndian
	} else if !bytes.HasPrefix(head, []byte("MM\x00*")) {
		return
	}
	if len(head) < 8 {
		return
	}
	first := start + int64(order.Uint32(head[4:]))
	lines := p.list(first, end, order)
	for ; len(lines) >= 12; lines = lines[12:] {
		const placeTag, long = 0x8825, 4
		if order.Uint16(lines) == placeTag && order.Uint16(lines[2:]) == long {
			p.place(start, start+int64(order.Uint32(lines[8:])), end, order)
			return
		}
	}
}

// list returns the lines of a list, or fewer if the file ends before.
func (p *placed) list(at, end int64, order binary.ByteOrder) []byte {
	head := p.read(at, 2)
	if len(head) < 2 || at+2 >= end {
		return nil
	}
	return p.read(at+2, int(min(min(int64(order.Uint16(head)), mostLines)*12, end-at-2)))
}

// place clears the list about the place, and the values that its lines point to. A line that can't
// belong to such a list ends it, so a wrong address never clears a part of the picture.
func (p *placed) place(start, at, end int64, order binary.ByteOrder) {
	sizes := [...]int64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8} // bytes in one value of each kind
	const lastTag, longest = 0x1f, 4096
	lines := p.list(at, end, order)
	length := 0
	for ; len(lines)-length >= 12; length += 12 {
		line := lines[length:]
		kind, count := order.Uint16(line[2:]), int64(order.Uint32(line[4:]))
		if order.Uint16(line) > lastTag || kind == 0 || int(kind) >= len(sizes) {
			break
		}
		size, value := count*sizes[kind], start+int64(order.Uint32(line[8:]))
		if size > 4 && size <= longest && value >= start+8 && value+size <= end {
			p.write(value, make([]byte, size))
		}
	}
	if length > 0 {
		p.write(at, make([]byte, 2+length)) // now it's a list with no lines
	}
}

// sumPNG corrects the check sums, which a PNG has for each of its parts. Otherwise some programs refuse it.
func (p *placed) sumPNG() {
	if string(p.read(0, 8)) != "\x89PNG\r\n\x1a\n" {
		return
	}
	at := int64(8)
	for range mostParts {
		head := p.read(at, 8)
		if len(head) < 8 {
			return
		}
		length := int64(binary.BigEndian.Uint32(head))
		if kind := string(head[4:]); kind == "eXIf" || kind == "iTXt" || kind == "tEXt" {
			part := p.read(at+4, int(min(length+8, p.size))) // with its kind and its sum
			if int64(len(part)) < length+8 {
				return
			}
			p.write(at+8+length, binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(part[:length+4])))
		}
		at += length + 12
	}
}

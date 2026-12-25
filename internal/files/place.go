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
	"strings"
)

// This file removes the place where a picture was taken. It writes zeros or spaces over the place and
// leaves every other byte alone. So the file keeps its length, nothing in it moves, and the picture
// and its turn stay as they were. A note that it can't read for certain it clears as a whole, apart from
// the turn. In a HEIC or AVIF, only an index says where a note ends, so there it clears the place alone.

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

	// Real pictures stay far below these. Without them, a file could be built that keeps the server busy.
	// A picture with more finds or parts is refused, because its place could stay.
	mostFinds = 1000
	mostLines = 500
	mostParts = 100_000
)

var (
	// A place as text: in XMP, as exif:GPSLatitude="48,51.5N" or <exif:GPSLatitude>48,51.5N</. Some drones
	// write drone-dji:GpsLatitude. In any other form, the whole XMP goes.
	placeAsText = regexp.MustCompile(`^[:<](?i:gps)[\w.-]+(?:\s*=\s*(?:"([^"<]*)"|'([^'<]*)')|\s*/>|\s*>([^<]*)</)`)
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
	p.parts()
	phone := bytes.HasSuffix(p.read(0, 8), []byte("ftyp")) // in a HEIC or AVIF, a note can begin without a name
	for at := int64(0); at < p.size && p.err == nil; at += pieceSize {
		piece := p.read(at, pieceSize+longestTip)
		p.each(piece, "Exif\x00\x00", func(i int) {
			if string(p.read(at+int64(i)-8, 4)) == "EXIF" {
				return // a WebP, below
			}
			end, whole := p.size, false
			if head := p.read(at+int64(i)-4, 4); len(head) == 4 && head[0] == 0xff && head[1] == 0xe1 { // a JPEG says how long it is
				end = min(end, at+int64(i)-2+int64(binary.BigEndian.Uint16(head[2:])))
				whole = true
			}
			p.note(at+int64(i)+6, end, whole)
		})
		p.each(piece, "EXIF", func(i int) { // WebP
			if head := piece[i:]; len(head) >= 8 {
				start := at + int64(i) + 8
				end := start + int64(binary.LittleEndian.Uint32(head[4:]))
				if bytes.HasPrefix(p.read(start, 6), []byte("Exif\x00\x00")) { // some programs repeat the name
					start += 6
				}
				p.note(start, end, true)
			}
		})
		p.each(piece, "eXIf", func(i int) { // PNG
			if head := p.read(at+int64(i)-4, 4); len(head) == 4 {
				p.note(at+int64(i)+4, at+int64(i)+4+int64(binary.BigEndian.Uint32(head)), true)
			}
		})
		if phone {
			for _, start := range []string{"II*\x00", "MM\x00*"} {
				p.each(piece, "\x00\x00\x00\x00"+start, func(i int) { p.note(at+int64(i)+4, p.size, false) })
			}
		}
		for _, start := range []string{":GPS", ":Gps", ":gps", "<GPS", "<Gps", "<gps"} {
			p.each(piece, start, func(i int) { p.text(at+int64(i), start) })
		}
		p.each(piece, "\xa9xyz", func(i int) {
			start := at + int64(i) + 8 // after its length and language
			if found := placeInMovie.Find(p.read(start, 100)); found != nil {
				p.fill(start, start+int64(len(found)), ' ')
			} else if head := p.read(start-12, 4); len(head) == 4 {
				if length := int64(binary.BigEndian.Uint32(head)); length > 12 && length <= 512 {
					p.fill(start, start-12+length, ' ')
				}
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
	marks   map[string][]int64 // where the starts and ends of XMP are, once they were looked for
	err     error
}

// each calls found for every start of what in the piece. What starts in the tip belongs to the next piece.
func (p *placed) each(piece []byte, what string, found func(at int)) {
	for from := 0; ; {
		i := bytes.Index(piece[from:], []byte(what))
		if i < 0 || from+i >= pieceSize || p.err != nil {
			return
		}
		if p.finds == mostFinds {
			p.err = ErrTooManyNotes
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

// fill writes the same byte from at to end.
func (p *placed) fill(at, end int64, value byte) {
	end = min(end, p.size)
	for ; at < end && p.err == nil; at += pieceSize {
		p.write(at, bytes.Repeat([]byte{value}, int(min(pieceSize, end-at))))
	}
}

// text removes a place that is written as text. If its form isn't one of the usual ones, all of the XMP
// around it goes. Without XMP around it, it's a part of the picture that only looks like a place.
func (p *placed) text(at int64, start string) {
	text := p.read(at, 1000)
	if !bytes.HasPrefix(text, []byte(start)) {
		return // it's gone already
	}
	if found := placeAsText.FindSubmatchIndex(text); found != nil {
		for group := 2; group < len(found); group += 2 {
			if found[group] >= 0 {
				p.fill(at+int64(found[group]), at+int64(found[group+1]), ' ')
			}
		}
		return
	}
	before := p.read(max(0, at-100), int(min(100, at)))
	if tag := bytes.LastIndexAny(before, "<>"); start[0] == ':' && tag >= 0 && bytes.HasPrefix(before[tag:], []byte("</")) {
		return // the end of an element
	}
	if from, to := p.xmp(at); from < to {
		p.fill(from, to, ' ')
	}
}

// xmp says where the XMP around a place begins and ends. In a JPEG it can be split into several parts,
// with other bytes between them, so there it's only the part with the place.
func (p *placed) xmp(at int64) (from, to int64) {
	if string(p.read(0, 2)) == "\xff\xd8" {
		const name = "http://ns.adobe.com/x"
		first := max(0, at-(64<<10))
		before := p.read(first, int(at-first))
		i := bytes.LastIndex(before, []byte(name))
		for i >= 0 && (i < 4 || before[i-4] != 0xff || before[i-3] != 0xe1) { // XMP names such addresses inside too
			i = bytes.LastIndex(before[:i], []byte(name))
		}
		if i < 0 {
			return 0, 0
		}
		from = first + int64(i)
		to = from - 2 + int64(binary.BigEndian.Uint16(before[i-2:]))
		if to <= at {
			return 0, 0
		}
		return from + int64(bytes.IndexByte(append(before[i:], 0), 0)) + 1, to
	}
	if p.marks == nil {
		p.findMarks()
	}
	for _, name := range xmpNames {
		starts, ends := p.marks["<"+name], p.marks["</"+name]
		i, _ := slices.BinarySearch(starts, at)
		j, _ := slices.BinarySearch(ends, at)
		if i > 0 && j < len(ends) {
			return starts[i-1], ends[j] + int64(len("</"+name)) + 1
		}
	}
	return 0, 0
}

var xmpNames = []string{"x:xmpmeta", "rdf:RDF"}

// findMarks looks through the file once for all places. Looking around each of them would take far longer.
func (p *placed) findMarks() {
	p.marks = map[string][]int64{}
	for at := int64(0); at < p.size && p.err == nil; at += pieceSize {
		piece := p.read(at, pieceSize+longestTip)
		for _, name := range xmpNames {
			for _, mark := range []string{"<" + name, "</" + name} {
				p.each(piece, mark, func(i int) { p.marks[mark] = append(p.marks[mark], at+int64(i)) })
			}
		}
	}
}

// note removes the place from an Exif note, which is a list of lines with 12 bytes each. One of them
// says where the list about the place begins. whole says that the note really ends at end. Then all of
// it goes if it can't be read for certain.
func (p *placed) note(start, end int64, whole bool) {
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
	first := int64(order.Uint32(head[4:]))
	lines, sure := p.list(start+first, end, order)
	sure = sure && first >= 8
	var turn []byte
	places := 0
	for ; len(lines) >= 12; lines = lines[12:] {
		const turnTag, placeTag, short, long, list = 0x0112, 0x8825, 3, 4, 13
		kind := order.Uint16(lines[2:])
		switch order.Uint16(lines) {
		case turnTag:
			if kind == short && turn == nil {
				turn = bytes.Clone(lines[:12])
			}
		case placeTag:
			places++
			if places > 1 || kind != long && kind != list {
				sure = false
			} else if !p.place(start, start+int64(order.Uint32(lines[8:])), end, order) {
				sure = false
			}
		}
	}
	if sure || !whole {
		return
	}
	p.fill(start, end, 0)
	// What stays is a note with the turn or with nothing.
	empty := append(bytes.Clone(head[:4]), 0, 0, 0, 0, 0, 0)
	order.PutUint32(empty[4:], 8)
	order.PutUint16(empty[8:], uint16(len(turn)/12))
	empty = append(append(empty, turn...), 0, 0, 0, 0)
	if int64(len(empty)) <= end-start {
		p.write(start, empty)
	}
}

// list returns the lines of a list. It's not sure if some of them are missing.
func (p *placed) list(at, end int64, order binary.ByteOrder) (lines []byte, sure bool) {
	head := p.read(at, 2)
	if len(head) < 2 || at+2 > end {
		return nil, false
	}
	count := int64(order.Uint16(head))
	lines = p.read(at+2, int(min(min(count, mostLines)*12, end-at-2)))
	return lines, int64(len(lines)) == count*12
}

// place clears the list about the place, and the values that its lines point to. A line that can't
// belong to such a list ends it, so a wrong address never clears a part of the picture. It says
// whether it could read everything.
func (p *placed) place(start, at, end int64, order binary.ByteOrder) (sure bool) {
	sizes := [...]int64{0, 1, 1, 2, 4, 8, 1, 1, 2, 4, 8, 4, 8} // bytes in one value of each kind
	const lastTag, longest = 0x1f, 4096
	lines, sure := p.list(at, end, order)
	length := 0
	for ; len(lines)-length >= 12; length += 12 {
		line := lines[length:]
		kind, count := order.Uint16(line[2:]), int64(order.Uint32(line[4:]))
		if order.Uint16(line) > lastTag || kind == 0 || int(kind) >= len(sizes) {
			sure = false
			break
		}
		size, value := count*sizes[kind], start+int64(order.Uint32(line[8:]))
		if size <= 4 {
			continue // it stands in the line itself
		}
		if size <= longest && value >= start+8 && value+size <= end {
			p.write(value, make([]byte, size))
		} else {
			sure = false
		}
	}
	if length > 0 {
		p.write(at, make([]byte, 2+length)) // now it's a list with no lines
	}
	return sure
}

// parts clears the parts of a PNG that hold notes in a form that can't be searched: compressed, or as
// numbers in a text. What stays is an empty comment of the same length.
func (p *placed) parts() {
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
		if kind := string(head[4:]); kind == "zTXt" || kind == "iTXt" || kind == "tEXt" {
			name, rest, _ := bytes.Cut(p.read(at+8, int(min(length, 100))), []byte{0})
			raw, isRaw := strings.CutPrefix(strings.ToLower(string(name)), "raw profile type ")
			hidden := isRaw && slices.Contains([]string{"exif", "app1", "xmp"}, raw)
			if string(name) == "XML:com.adobe.xmp" {
				hidden = kind == "zTXt" || kind == "iTXt" && len(rest) > 0 && rest[0] != 0
			}
			if hidden {
				p.fill(at+8, at+8+length, ' ')
				p.write(at+4, []byte("tEXtComment\x00"))
			}
		}
		at += length + 12
	}
	p.err = errors.Join(p.err, ErrTooManyNotes)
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

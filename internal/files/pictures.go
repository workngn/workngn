package files

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
)

// This file finds out how large a picture is, so that the page can keep its place free. It only reads
// the headers and never unpacks a picture, because a small file can hold an enormous one.

const (
	longestSide = 30_000      // pixels
	mostPixels  = 200_000_000 // the best phones make a little less

	// Before the picture itself, a PNG has a few blocks: colors, a description, the note. Real ones stay far below.
	mostBlocks   = 1000
	longestNote  = 64 << 10
	longestExtra = 4 << 20
)

var errNoSize = errors.New("the picture has no usable size")

// pictureSize returns the size as people see it. A phone often stores a photo lying on its side, with
// a note that says how to turn it. Browsers follow that note in a JPEG and a PNG. In a WebP, only Safari does.
func pictureSize(kind string, content io.ReadSeeker) (width, height int, err error) {
	var config image.Config
	switch reader := bufio.NewReader(content); kind {
	case "image/png":
		if config, err = png.DecodeConfig(reader); err != nil {
			break
		}
		if _, err = content.Seek(0, io.SeekStart); err == nil && isTurnedPNG(bufio.NewReader(content)) {
			config.Width, config.Height = config.Height, config.Width
		}
	case "image/gif":
		config, err = gif.DecodeConfig(reader)
	case "image/webp":
		config, err = webpConfig(reader)
	case "image/jpeg":
		if config, err = jpeg.DecodeConfig(reader); err != nil {
			break
		}
		if _, err = content.Seek(0, io.SeekStart); err == nil && isTurned(bufio.NewReader(content)) {
			config.Width, config.Height = config.Height, config.Width
		}
	default:
		err = errNoSize
	}
	if err != nil {
		return 0, 0, errors.Join(errNoSize, err)
	}
	width, height = config.Width, config.Height
	if width < 1 || height < 1 || width > longestSide || height > longestSide || width*height > mostPixels {
		return 0, 0, errNoSize
	}
	return width, height, nil
}

// webpConfig reads the first block of a WebP. There are three kinds: "VP8 " for ordinary pictures,
// "VP8L" for lossless ones, and "VP8X" for pictures with extras, such as an animation.
func webpConfig(reader io.Reader) (config image.Config, err error) {
	var head [30]byte // RIFF, the length, WEBP, the kind of block, its length, and its first 10 bytes
	if _, err := io.ReadFull(reader, head[:]); err != nil {
		return config, err
	}
	block := head[20:]
	switch kind := string(head[12:16]); {
	case kind == "VP8 " && bytes.Equal(block[3:6], []byte{0x9d, 0x01, 0x2a}):
		config.Width = int(binary.LittleEndian.Uint16(block[6:]) & 0x3fff)
		config.Height = int(binary.LittleEndian.Uint16(block[8:]) & 0x3fff)
	case kind == "VP8L" && block[0] == 0x2f:
		bits := binary.LittleEndian.Uint32(block[1:])
		config.Width, config.Height = int(bits&0x3fff)+1, int(bits>>14&0x3fff)+1
	case kind == "VP8X":
		config.Width = int(block[4]) + int(block[5])<<8 + int(block[6])<<16 + 1
		config.Height = int(block[7]) + int(block[8])<<8 + int(block[9])<<16 + 1
	default:
		return config, errNoSize
	}
	return config, nil
}

// isTurned looks for the note in a JPEG that says that the picture is turned by a quarter. A note
// that can't be read counts as none, as in browsers.
func isTurned(reader *bufio.Reader) bool {
	if _, err := reader.Discard(2); err != nil { // the mark of a JPEG
		return false
	}
	for {
		var head [4]byte                                                                              // 0xff, the kind of block, and its length with these two bytes
		if _, err := io.ReadFull(reader, head[:]); err != nil || head[0] != 0xff || head[1] == 0xda { // the picture itself begins
			return false
		}
		length := int(binary.BigEndian.Uint16(head[2:])) - 2
		if length < 0 {
			return false
		}
		if head[1] != 0xe1 {
			if _, err := reader.Discard(length); err != nil {
				return false
			}
			continue
		}
		block := make([]byte, length) // at most 64 KB
		if _, err := io.ReadFull(reader, block); err != nil {
			return false
		}
		if note, ok := bytes.CutPrefix(block, []byte("Exif\x00\x00")); ok {
			return orientation(note) >= 5 // 5 to 8 are the quarter turns
		}
	}
}

// isTurnedPNG looks for the same note in a PNG. Browsers follow it only before the picture itself, and only if its
// checksum is right.
func isTurnedPNG(reader *bufio.Reader) bool {
	if _, err := reader.Discard(8); err != nil { // the mark of a PNG
		return false
	}
	for range mostBlocks {
		var head [8]byte // the length of the block, and its kind
		if _, err := io.ReadFull(reader, head[:]); err != nil {
			return false
		}
		length := int64(binary.BigEndian.Uint32(head[:]))
		switch string(head[4:]) {
		case "IDAT", "IEND":
			return false
		case "eXIf":
			if length > longestNote {
				return false
			}
			block := make([]byte, length+4) // with the checksum
			if _, err := io.ReadFull(reader, block); err != nil {
				return false
			}
			note, sum := block[:length], binary.BigEndian.Uint32(block[length:])
			return crc32.Update(crc32.ChecksumIEEE(head[4:]), crc32.IEEETable, note) == sum && orientation(note) >= 5
		}
		if length > longestExtra {
			return false
		}
		if _, err := reader.Discard(int(length) + 4); err != nil {
			return false
		}
	}
	return false
}

// orientation reads the note itself, 1 to 8, or 0 if there is none.
func orientation(note []byte) int {
	var order binary.ByteOrder = binary.BigEndian
	if bytes.HasPrefix(note, []byte("II*\x00")) {
		order = binary.LittleEndian
	} else if !bytes.HasPrefix(note, []byte("MM\x00*")) {
		return 0
	}
	if len(note) < 8 {
		return 0
	}
	start := int64(order.Uint32(note[4:]))
	if start+2 > int64(len(note)) {
		return 0
	}
	list := note[start:]
	count := int(order.Uint16(list))
	for list = list[2:]; count > 0 && len(list) >= 12; count, list = count-1, list[12:] {
		const orientationTag, short = 0x0112, 3
		if order.Uint16(list) == orientationTag && order.Uint16(list[2:]) == short && order.Uint32(list[4:]) == 1 {
			if value := int(order.Uint16(list[8:])); value <= 8 {
				return value
			}
			return 0
		}
	}
	return 0
}

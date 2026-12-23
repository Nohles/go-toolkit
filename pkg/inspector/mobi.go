package inspector

import (
	"encoding/binary"
	"fmt"
	"os"
	"strings"

	"golang.org/x/text/encoding/charmap"
)

// Both MOBI and AZW3 store the book metadata in Palm record zero. Only read
// that record and the declared cover, never the intervening book text.
func inspectMOBI(req Request, result *Result, size int64) error {
	f, err := os.Open(req.FilePath)
	if err != nil {
		return err
	}
	defer f.Close()
	var header [78]byte
	if _, err := f.ReadAt(header[:], 0); err != nil {
		return err
	}
	n := int(binary.BigEndian.Uint16(header[76:]))
	if string(header[60:68]) != "BOOKMOBI" || n < 1 {
		return ErrUnsupported
	}
	table := make([]byte, n*8)
	if _, err := f.ReadAt(table, 78); err != nil {
		return err
	}
	result.Diagnostics.InspectedBytes = int64(78 + len(table))
	offsets := make([]int64, n+1)
	offsets[n] = size
	for i := n - 1; i >= 0; i-- {
		offsets[i] = int64(binary.BigEndian.Uint32(table[i*8:]))
		if offsets[i] < int64(78+len(table)) || offsets[i] > offsets[i+1] {
			return ErrUnsupported
		}
	}
	read := func(i int, limit int64) ([]byte, error) {
		length := offsets[i+1] - offsets[i]
		if length > limit {
			return nil, ErrUnsupported
		}
		b := make([]byte, length)
		_, err := f.ReadAt(b, offsets[i])
		result.Diagnostics.InspectedBytes += length
		return b, err
	}
	record, err := read(0, maxMetadataBytes)
	if err != nil {
		return err
	}
	// The 16-byte PalmDOC header precedes MOBI. Its full-name offset
	// counts from the beginning of the record, not the MOBI signature.
	const start = 16
	if len(record) < start+116 || string(record[start:start+4]) != "MOBI" {
		return ErrUnsupported
	}
	m := record[start:]
	u32 := binary.BigEndian.Uint32
	length := u32(m[4:])
	if length < 116 || int64(length) > int64(len(m)) {
		return ErrUnsupported
	}
	text := func(b []byte) string {
		// Keep even a full list of bylines within the worker’s JSON header limit.
		if len(b) > 2048 {
			return ""
		}
		if u32(m[12:]) == 1252 {
			b, _ = charmap.Windows1252.NewDecoder().Bytes(b)
		}
		return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
	}
	out := result.Metadata
	if req.IncludeMetadata {
		out["source"] = result.Diagnostics.Format
		pos, count := uint64(u32(m[68:])), uint64(u32(m[72:]))
		if pos+count <= uint64(len(record)) {
			put(out, "title", text(record[pos:pos+count]))
		}
	}
	if u32(m[112:])&0x40 == 0 {
		return nil
	}
	exth := m[length:]
	if len(exth) < 12 || string(exth[:4]) != "EXTH" {
		return ErrUnsupported
	}
	total := u32(exth[4:])
	if total < 12 || uint64(total) > uint64(len(exth)) {
		return ErrUnsupported
	}
	fields := exth[12:total]
	var authors []string
	var cover uint64
	for remaining := u32(exth[8:]); remaining > 0; remaining-- {
		if len(fields) < 8 {
			return ErrUnsupported
		}
		tag, length := u32(fields), u32(fields[4:])
		if length < 8 || uint64(length) > uint64(len(fields)) {
			return ErrUnsupported
		}
		value := fields[8:length]
		fields = fields[length:]
		if tag == 201 && len(value) == 4 {
			// EXTH 201 is relative to the first resource record.
			cover = uint64(u32(m[92:])) + uint64(u32(value))
		}
		if !req.IncludeMetadata {
			continue
		}
		switch tag {
		case 100:
			if author := text(value); author != "" && len(authors) < 32 {
				authors = append(authors, author)
			}
		case 101:
			put(out, "publisher", text(value))
		case 104:
			put(out, "isbn", normalizedISBN(text(value)))
		case 106:
			put(out, "releaseDate", text(value))
		case 113, 504:
			// Some converters put a UUID here instead of a store ID.
			id := strings.ToUpper(text(value))
			if len(id) == 10 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") == "" {
				out["asin"] = id
			}
		case 503:
			put(out, "title", text(value))
		case 524:
			put(out, "language", text(value))
		}
	}
	if len(authors) > 0 {
		out["authors"] = authors
	}
	if req.IncludeCover && cover > 0 && cover < uint64(n) {
		data, err := read(int(cover), maxCoverBytes)
		if err != nil {
			return err
		}
		if looksLikeImage(data) {
			result.Cover = &Cover{Bytes: data, MIMEType: imageMIME("", data), Locator: fmt.Sprintf("record:%d", cover)}
		}
	}
	return nil
}

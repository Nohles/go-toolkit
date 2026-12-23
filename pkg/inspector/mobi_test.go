package inspector

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A Palm database with a metadata record, dummy text, and two image records.
func mobiFixture() []byte {
	put32 := binary.BigEndian.PutUint32
	header := make([]byte, 78+4*8+2)
	copy(header[60:], "BOOKMOBI")
	binary.BigEndian.PutUint16(header[76:], 4)
	record := make([]byte, 16+232)
	mobi := record[16:]
	copy(mobi, "MOBI")
	put32(mobi[4:], 232)
	put32(mobi[12:], 65001)
	put32(mobi[92:], 2)
	put32(mobi[112:], 0x40)
	exth := make([]byte, 12)
	copy(exth, "EXTH")
	add := func(tag uint32, value string) {
		exth = binary.BigEndian.AppendUint32(exth, tag)
		exth = binary.BigEndian.AppendUint32(exth, uint32(len(value)+8))
		exth = append(exth, value...)
	}
	add(100, "Kate, Lauren")
	add(104, "978-0-375-89719-1")
	add(113, "B005OCYQDQ")
	add(504, "ac5a2f43-d73c-4616-a3b2-746a2a4ceaad")
	add(503, "Rapture (Fallen Book 4)")
	add(201, "\x00\x00\x00\x01")
	put32(exth[4:], uint32(len(exth)))
	put32(exth[8:], 6)
	data := header
	for i, b := range [][]byte{append(record, exth...), []byte("text"), []byte("other"), tinyPNG} {
		put32(data[78+i*8:], uint32(len(data)))
		data = append(data, b...)
	}
	return data
}

func TestInspectKindle(t *testing.T) {
	for _, ext := range []string{"azw3", "mobi"} {
		file := filepath.Join(t.TempDir(), "book."+ext)
		require.NoError(t, os.WriteFile(file, mobiFixture(), 0600))
		for _, metadata := range []bool{true, false} {
			got, err := Inspect(Request{FilePath: file, MediaKind: "books", IncludeMetadata: metadata, IncludeCover: !metadata})
			require.NoError(t, err)
			if metadata {
				require.Nil(t, got.Cover)
				require.Equal(t, "Rapture (Fallen Book 4)", got.Metadata["title"])
				require.Equal(t, []string{"Kate, Lauren"}, got.Metadata["authors"])
				require.Equal(t, "9780375897191", got.Metadata["isbn"])
				require.Equal(t, "B005OCYQDQ", got.Metadata["asin"])
			} else {
				require.Empty(t, got.Metadata)
				require.NotNil(t, got.Cover)
				require.Equal(t, tinyPNG, got.Cover.Bytes)
			}
		}
	}
}

func TestInspectKindleInvalidOffsets(t *testing.T) {
	for _, offset := range []int{78, 86, 102, 112 + 16 + 4, 112 + 16 + 232 + 4, 112 + 16 + 232 + 16} {
		data := mobiFixture()
		binary.BigEndian.PutUint32(data[offset:], 0xffffffff)
		file := filepath.Join(t.TempDir(), "bad.mobi")
		require.NoError(t, os.WriteFile(file, data, 0600))
		got, err := Inspect(Request{FilePath: file, MediaKind: "books", IncludeMetadata: true, IncludeCover: true})
		require.ErrorIs(t, err, ErrUnsupported)
		require.Nil(t, got.Cover)
	}
}

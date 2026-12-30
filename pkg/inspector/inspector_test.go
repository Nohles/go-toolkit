package inspector

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

var tinyPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}

func writeZIP(t *testing.T, name string, files map[string][]byte) string {
	t.Helper()
	var entries []zipEntry
	for name, data := range files {
		entries = append(entries, zipEntry{name, data})
	}
	return writeOrderedZIP(t, name, entries...)
}

type zipEntry struct {
	name string
	data []byte
}

func writeOrderedZIP(t *testing.T, name string, entries ...zipEntry) string {
	t.Helper()
	filePath := filepath.Join(t.TempDir(), name)
	f, err := os.Create(filePath)
	require.NoError(t, err)
	w := zip.NewWriter(f)
	for _, file := range entries {
		entry, createErr := w.Create(file.name)
		require.NoError(t, createErr)
		_, writeErr := entry.Write(file.data)
		require.NoError(t, writeErr)
	}
	require.NoError(t, w.Close())
	require.NoError(t, f.Close())
	return filePath
}

func TestInspectEPUBMetadataAndDeclaredCover(t *testing.T) {
	filePath := writeZIP(t, "book.epub", map[string][]byte{
		"META-INF/container.xml": []byte(`<?xml version="1.0"?><container><rootfiles><rootfile full-path="EPUB/package.opf"/></rootfiles></container>`),
		"EPUB/package.opf":       []byte(`<?xml version="1.0"?><package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>Book Title</dc:title><dc:creator>Author</dc:creator><dc:identifier>9781234567897</dc:identifier><meta name="cover" content="cover-id"/></metadata><manifest><item id="cover-id" href="images/front.png" media-type="image/png"/></manifest></package>`),
		"EPUB/images/front.png":  tinyPNG,
	})
	result, err := Inspect(Request{FilePath: filePath, MediaKind: "books", IncludeMetadata: true, IncludeCover: true})
	require.NoError(t, err)
	require.Equal(t, "Book Title", result.Metadata["title"])
	require.Equal(t, []string{"Author"}, result.Metadata["authors"])
	require.NotNil(t, result.Cover)
	require.Equal(t, "EPUB/images/front.png", result.Cover.Locator)
	require.Equal(t, tinyPNG, result.Cover.Bytes)
}

func TestInspectComicHonorsFrontCoverAndZipDisguisedAsCBR(t *testing.T) {
	filePath := writeZIP(t, "issue.cbr", map[string][]byte{
		"ComicInfo.xml": []byte(`<ComicInfo><Title>Issue Title</Title><Series>Series</Series><Pages><Page Image="1" Type="FrontCover"/></Pages></ComicInfo>`),
		"001.png":       tinyPNG,
		"002.jpg":       {0xff, 0xd8, 0xff, 0xd9},
	})
	result, err := Inspect(Request{FilePath: filePath, MediaKind: "comics", IncludeMetadata: true, IncludeCover: true})
	require.NoError(t, err)
	require.Equal(t, "Issue Title", result.Metadata["title"])
	require.NotNil(t, result.Cover)
	require.Equal(t, "002.jpg", result.Cover.Locator)
}

func TestInspectComicReportsMangaDirectionAndFormat(t *testing.T) {
	filePath := writeZIP(t, "volume.cbz", map[string][]byte{
		"ComicInfo.xml": []byte(`<ComicInfo><Manga>YesAndRightToLeft</Manga><Format>Webtoon</Format></ComicInfo>`),
		"001.png":       tinyPNG,
	})
	result, err := Inspect(Request{FilePath: filePath, MediaKind: "comics", IncludeMetadata: true})
	require.NoError(t, err)
	require.Equal(t, true, result.Metadata["manga"])
	require.Equal(t, "rtl", result.Metadata["readingDirection"])
	require.Equal(t, "Webtoon", result.Metadata["format"])

	plain := writeZIP(t, "plain.cbz", map[string][]byte{
		"ComicInfo.xml": []byte(`<ComicInfo><Manga>Yes</Manga></ComicInfo>`),
		"001.png":       tinyPNG,
	})
	result, err = Inspect(Request{FilePath: plain, MediaKind: "comics", IncludeMetadata: true})
	require.NoError(t, err)
	require.Equal(t, true, result.Metadata["manga"])
	require.NotContains(t, result.Metadata, "readingDirection")
}

func TestInspectRealCBRIsUnsupported(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "issue.cbr")
	require.NoError(t, os.WriteFile(filePath, []byte("Rar!not-a-zip"), 0o600))
	_, err := Inspect(Request{FilePath: filePath, MediaKind: "comics", IncludeCover: true})
	require.ErrorIs(t, err, ErrUnsupported)
}

func TestInspectComicCoverOrderingAndMetadata(t *testing.T) {
	jpeg := []byte{0xff, 0xd8, 0xff, 0xd9}
	info := []byte(`<ComicInfo><Title>Last</Title><Pages><Page Image="1" Type="FrontCover"/></Pages></ComicInfo>`)
	fallback := Cover{Locator: "2.png", MIMEType: "image/png", Bytes: tinyPNG}
	for _, tc := range []struct {
		name      string
		infos     []zipEntry
		page10    []byte
		wantCover Cover
	}{
		{
			name:      "last ComicInfo wins",
			infos:     []zipEntry{{"ComicInfo.xml", []byte("<broken>")}, {"nested/COMICINFO.XML", info}},
			page10:    jpeg,
			wantCover: Cover{Locator: "10.jpg", MIMEType: "image/jpeg", Bytes: jpeg},
		},
		{name: "absent ComicInfo", page10: jpeg, wantCover: fallback},
		{
			name:      "invalid front cover",
			infos:     []zipEntry{{"ComicInfo.xml", info}},
			page10:    []byte("invalid"),
			wantCover: fallback,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entries := append(tc.infos, zipEntry{"10.jpg", tc.page10}, zipEntry{"2.png", tinyPNG})
			req := Request{FilePath: writeOrderedZIP(t, "issue.cbz", entries...), MediaKind: "comics", IncludeMetadata: true}
			plain, err := Inspect(req)
			require.NoError(t, err)
			require.Nil(t, plain.Cover)
			if tc.infos == nil {
				require.Empty(t, plain.Metadata)
				require.Zero(t, plain.Diagnostics.InspectedBytes)
			} else {
				require.Equal(t, "Last", plain.Metadata["title"])
				require.Equal(t, int64(len(info)), plain.Diagnostics.InspectedBytes)
			}
			req.IncludeCover = true
			withCover, err := Inspect(req)
			require.NoError(t, err)
			require.Equal(t, plain.Metadata, withCover.Metadata)
			require.Equal(t, &tc.wantCover, withCover.Cover)
		})
	}
}

func TestInspectComicValidatesEntireArchive(t *testing.T) {
	// Exercise openArchive's path checks even when the ZIP reader defaults to strict mode.
	t.Setenv("GODEBUG", os.Getenv("GODEBUG")+",zipinsecurepath=1")
	for _, tc := range []struct {
		entry   zipEntry
		wantErr string
	}{
		{zipEntry{"nested/ComicInfo.xml", []byte("<ComicInfo>")}, "XML syntax error"},
		{zipEntry{"../notes.txt", nil}, "unsafe archive path"},
		{zipEntry{`dir\notes.txt`, nil}, "unsafe archive path"},
		{zipEntry{"/notes.txt", nil}, "unsafe archive path"},
	} {
		t.Run(tc.entry.name, func(t *testing.T) {
			file := writeOrderedZIP(t, "issue.cbz", zipEntry{"ComicInfo.xml", []byte("<ComicInfo/>")}, zipEntry{"1.png", tinyPNG}, tc.entry)
			for _, cover := range []bool{false, true} {
				_, err := Inspect(Request{FilePath: file, MediaKind: "comics", IncludeMetadata: true, IncludeCover: cover})
				require.ErrorContains(t, err, tc.wantErr)
			}
		})
	}
}

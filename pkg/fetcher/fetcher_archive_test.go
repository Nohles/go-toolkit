package fetcher

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/nohles/go-toolkit/pkg/manifest"
	"github.com/nohles/go-toolkit/pkg/mediatype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func withArchiveFetcher(t *testing.T, callback func(a *ArchiveFetcher)) {
	a, err := NewArchiveFetcherFromPath(t.Context(), "./testdata/epub.epub")
	require.NoError(t, err)
	callback(a)
}

func TestArchiveFetcherLinks(t *testing.T) {
	makeTestLink := func(href string, typ *mediatype.MediaType, entryLength uint64, isCompressed bool) struct {
		manifest.Link
		manifest.Properties
	} {

		l := manifest.Link{
			Href:      manifest.MustNewHREFFromString(href, false),
			MediaType: typ,
		}
		p := manifest.Properties{
			"https://readium.org/webpub-manifest/properties#archive": map[string]interface{}{
				"entryLength":       entryLength,
				"isEntryCompressed": isCompressed,
			},
		}
		return struct {
			manifest.Link
			manifest.Properties
		}{l, p}
	}

	mustContain := []struct {
		manifest.Link
		manifest.Properties
	}{
		makeTestLink("mimetype", nil, 20, false),
		makeTestLink("EPUB/cover.xhtml", &mediatype.XHTML, 259, true),
		makeTestLink("EPUB/css/epub.css", &mediatype.CSS, 595, true),
		makeTestLink("EPUB/css/nav.css", &mediatype.CSS, 306, true),
		makeTestLink("EPUB/images/cover.png", &mediatype.PNG, 35809, true),
		makeTestLink("EPUB/nav.xhtml", &mediatype.XHTML, 2293, true),
		makeTestLink("EPUB/package.opf", &mediatype.OPF, 773, true),
		makeTestLink("EPUB/s04.xhtml", &mediatype.XHTML, 118269, true),
		makeTestLink("EPUB/toc.ncx", &mediatype.NCX, 1697, true),
		makeTestLink("META-INF/container.xml", &mediatype.XML, 176, true),
	}

	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		links, err := a.Links(t.Context())
		require.Nil(t, err)

		mustLinks := make([]manifest.Link, len(mustContain))
		for i, l := range mustContain {
			assert.Equal(t, l.Properties, a.Get(t.Context(), l.Link).Properties())
			mustLinks[i] = l.Link
		}
		assert.ElementsMatch(t, mustLinks, links)
	})
}

func TestArchiveFetcherLengthNotFound(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
		_, err := resource.Length(t.Context())
		assert.Equal(t, NotFound(err.Cause), err)
	})
}

func TestArchiveFetcherReadNotFound(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
		_, err := resource.Read(t.Context(), 0, 0)
		assert.Equal(t, NotFound(err.Cause), err)
		_, err = resource.Stream(t.Context(), &bytes.Buffer{}, 0, 0)
		assert.Equal(t, NotFound(err.Cause), err)
	})
}

func TestArchiveFetcherRead(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("mimetype", false)})
		bin, err := resource.Read(t.Context(), 0, 0)
		require.Nil(t, err)
		assert.Equal(t, "application/epub+zip", string(bin))
		var b bytes.Buffer
		n, err := resource.Stream(t.Context(), &b, 0, 0)
		require.Nil(t, err)
		assert.EqualValues(t, 20, n)
		assert.Equal(t, "application/epub+zip", b.String())
	})
}

func TestArchiveFetcherReadRange(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("mimetype", false)})
		bin, err := resource.Read(t.Context(), 0, 10)
		require.Nil(t, err)
		assert.Equal(t, "application", string(bin))
		var b bytes.Buffer
		n, err := resource.Stream(t.Context(), &b, 0, 10)
		require.Nil(t, err)
		assert.EqualValues(t, 11, n)
		assert.Equal(t, "application", b.String())
	})
}

func TestArchiveFetcherComputingLength(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("mimetype", false)})
		length, err := resource.Length(t.Context())
		require.Nil(t, err)
		assert.EqualValues(t, 20, length)
	})
}

func TestArchiveFetcherDirectoryLengthNotFound(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("EPUB", false)})
		_, err := resource.Length(t.Context())
		assert.Equal(t, NotFound(err.Cause), err)
	})
}

func TestArchiveFetcherFileNotFoundLength(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
		_, err := resource.Length(t.Context())
		assert.Equal(t, NotFound(err.Cause), err)
	})
}

func TestArchiveFetcherAddsProperties(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		resource := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("EPUB/css/epub.css", false)})
		assert.Equal(t, manifest.Properties{
			"https://readium.org/webpub-manifest/properties#archive": map[string]interface{}{
				"entryLength":       uint64(595),
				"isEntryCompressed": true,
			},
		}, resource.Properties())
	})
}

// entryResource advertises efficient streaming for stored entries only:
// deflated entries must keep using Read for ranged access from remote
// sources, since their ranged Stream decompresses from the entry start.
// This also pins CompressedAs(CompressionMethodStore) answering correctly.
func TestArchiveFetcherEfficientStream(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		stored := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("mimetype", false)})
		es, ok := stored.(EfficientStreamer)
		require.True(t, ok)
		assert.True(t, es.HasEfficientStream(), "stored entry should advertise efficient streaming")

		deflated := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("EPUB/cover.xhtml", false)})
		es, ok = deflated.(EfficientStreamer)
		require.True(t, ok)
		assert.False(t, es.HasEfficientStream(), "deflated entry should not advertise efficient streaming")
	})
}

func TestArchiveFetcherLiteralEntryNames(t *testing.T) {
	names := []string{"Page #1.png", "100%.png", "a%20b.png", "Why?.png", "01: Start.png"}
	filename := filepath.Join(t.TempDir(), "pages.cbz")
	file, err := os.Create(filename)
	require.NoError(t, err)
	writer := zip.NewWriter(file)
	for _, name := range names {
		entry, err := writer.Create(name)
		require.NoError(t, err)
		_, err = entry.Write([]byte(name))
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	require.NoError(t, file.Close())

	fetcher, err := NewArchiveFetcherFromPath(t.Context(), filename)
	require.NoError(t, err)
	defer fetcher.Close()
	links, err := fetcher.Links(t.Context())
	require.NoError(t, err)
	require.Len(t, links, len(names))
	for index, link := range links {
		content, rerr := fetcher.Get(t.Context(), link).Read(t.Context(), 0, 0)
		require.Nil(t, rerr, link.Href.String())
		assert.Equal(t, names[index], string(content))
	}
}

func TestArchiveFetcherStreamDeflatedRange(t *testing.T) {
	withArchiveFetcher(t, func(a *ArchiveFetcher) {
		defer a.Close()
		r := a.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("EPUB/s04.xhtml", false)})
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		var out bytes.Buffer
		n, err := r.Stream(ctx, &out, 90000, 90099)
		require.EqualValues(t, -1, n)
		require.NotNil(t, err)
		require.ErrorIs(t, err.Cause, context.Canceled)
		require.Zero(t, out.Len())

		full, err := r.Read(t.Context(), 0, 0)
		require.Nil(t, err)
		n, err = r.Stream(t.Context(), &out, 90000, 90099)
		require.Nil(t, err)
		require.EqualValues(t, 100, n)
		require.Equal(t, full[90000:90100], out.Bytes())

		_, err = r.Stream(t.Context(), io.Discard, 10, 9)
		require.NotNil(t, err)
		require.Equal(t, CodeRequestedRangeNotSatisfiable, err.Code)
		past := int64(len(full) + 1)
		_, err = r.Stream(t.Context(), io.Discard, past, past+10)
		require.NotNil(t, err)
		require.ErrorIs(t, err.Cause, io.EOF)
	})
}

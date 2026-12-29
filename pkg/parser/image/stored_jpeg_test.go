package image

import (
	"archive/zip"
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/nohles/go-toolkit/pkg/analyzer"
	"github.com/nohles/go-toolkit/pkg/archive"
	"github.com/nohles/go-toolkit/pkg/fetcher"
	"github.com/stretchr/testify/require"
)

func jpegPage(t *testing.T, segments int) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 32, 48)), nil))
	// Each APP1 segment carries 16,000 bytes before the actual frame header.
	segment := append([]byte{0xff, 0xe1, 0x3e, 0x82}, make([]byte, 16000)...)
	data := append([]byte{0xff, 0xd8}, bytes.Repeat(segment, segments)...)
	return append(data, buf.Bytes()[2:]...)
}

func TestStoredJPEGReadBudget(t *testing.T) {
	for _, segments := range []int{0, 1, 5, 66} {
		data := append(jpegPage(t, segments), make([]byte, 65536)...)
		r := bytes.NewReader(data)
		w, h, ok := probeStoredJPEG(r)
		n := len(data) - r.Len()
		if segments == 66 {
			require.False(t, ok)
			require.EqualValues(t, analyzer.DimensionProbeMaxBytes, n)
			continue
		}
		require.True(t, ok)
		require.EqualValues(t, 32, w)
		require.EqualValues(t, 48, h)
		if segments == 0 {
			require.LessOrEqual(t, n, 1024)
		} else {
			require.Less(t, n, 16004*segments+8192)
		}
	}
}

type rangedZIP struct {
	*bytes.Reader
	reads []int
}

func (r *rangedZIP) Close() error { return nil }
func (r *rangedZIP) ReadAt(p []byte, off int64) (int, error) {
	r.reads = append(r.reads, len(p))
	return r.Reader.ReadAt(p, off)
}

func TestStoredJPEGDimensionsMatchStandardProbe(t *testing.T) {
	var other bytes.Buffer
	require.NoError(t, png.Encode(&other, image.NewGray(image.Rect(0, 0, 17, 19))))
	small := jpegPage(t, 0)
	pages := [][]byte{
		small,
		jpegPage(t, 1),
		jpegPage(t, 5),  // beyond the standard 64 KiB prefix
		jpegPage(t, 66), // beyond the 1 MiB budget
		small[:50],
		{0xff, 0xd8, 0xff, 0xe1, 0x00, 0x01}, // invalid APP1 length
		other.Bytes(),                        // PNG mislabeled as JPEG
		append(small, make([]byte, 70000)...),
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, method := range []uint16{zip.Store, zip.Deflate} {
		for i, page := range pages {
			w, err := zw.CreateHeader(&zip.FileHeader{Name: fmt.Sprintf("%d-%d.jpg", method, i), Method: method})
			require.NoError(t, err)
			_, err = w.Write(page)
			require.NoError(t, err)
		}
	}
	require.NoError(t, zw.Close())
	path := filepath.Join(t.TempDir(), "pages.cbz")
	require.NoError(t, os.WriteFile(path, buf.Bytes(), 0600))
	ctx := t.Context()
	local, err := fetcher.NewArchiveFetcherFromPath(ctx, path)
	require.NoError(t, err)
	defer local.Close()
	ranged := &rangedZIP{Reader: bytes.NewReader(buf.Bytes())}
	a, err := archive.NewArchiveFactory().OpenReader(ctx, ranged, int64(buf.Len()), "", true)
	require.NoError(t, err)
	remote := fetcher.NewArchiveFetcher(a)
	defer remote.Close()
	for _, f := range []*fetcher.ArchiveFetcher{local, remote} {
		links, err := f.Links(ctx)
		require.NoError(t, err)
		require.Len(t, links, 2*len(pages))
		for i, link := range links {
			page := pages[i%len(pages)]
			resource := f.Get(ctx, link)
			_, eligible := fetcher.LocalStoredReader(resource)
			resource.Close()
			require.Equal(t, f == local && i < len(pages), eligible)
			wantW, wantH, wantErr := analyzer.ProbeImageDimensions(func(n int64) ([]byte, error) {
				return page[:min(n, int64(len(page)))], nil
			})
			ranged.reads = nil
			w, h, err := probeLinkDimensions(ctx, f, link)
			require.Equal(t, wantW, w)
			require.Equal(t, wantH, h)
			if wantErr != nil {
				require.EqualError(t, err, fmt.Sprintf("failed probing dimensions of %s: %v", link.Href.String(), wantErr))
			} else {
				require.NoError(t, err)
			}
			if f == remote && i == len(pages)-1 {
				// Local file header followed by one unchanged ranged image read.
				require.Equal(t, []int{30, int(analyzer.DimensionProbeInitialBytes)}, ranged.reads)
			}
		}
	}
}

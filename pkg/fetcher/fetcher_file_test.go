package fetcher

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nohles/go-toolkit/pkg/manifest"
	"github.com/nohles/go-toolkit/pkg/mediatype"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var testFileFetcher = &FileFetcher{
	paths: map[string]string{
		"file_href": "./testdata/text.txt",
		"dir_href":  "./testdata/directory",
	},
}

func TestFileFetcherLengthNotFound(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
	_, err := resource.Length(t.Context())
	assert.Equal(t, NotFound(err.Cause), err)
}

func TestFileFetcherReadNotFound(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
	_, err := resource.Read(t.Context(), 0, 0)
	assert.Equal(t, NotFound(err.Cause), err)
	_, err = resource.Stream(t.Context(), &bytes.Buffer{}, 0, 0)
	assert.Equal(t, NotFound(err.Cause), err)
}

func TestFileFetcherHrefInMap(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	bin, err := resource.Read(t.Context(), 0, 0)
	require.Nil(t, err)
	assert.Equal(t, "text", string(bin))
	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, 0, 0)
	require.Nil(t, err)
	assert.EqualValues(t, 4, n)
	assert.Equal(t, "text", b.String())
}

func TestFileFetcherDirectoryFile(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("dir_href/text1.txt", false)})
	bin, err := resource.Read(t.Context(), 0, 0)
	require.Nil(t, err)
	assert.Equal(t, "text1", string(bin))
	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, 0, 0)
	require.Nil(t, err)
	assert.EqualValues(t, 5, n)
	assert.Equal(t, "text1", b.String())
}

func TestFileFetcherSubdirectoryFile(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("dir_href/subdirectory/text2.txt", false)})
	bin, err := resource.Read(t.Context(), 0, 0)
	require.Nil(t, err)
	assert.Equal(t, "text2", string(bin))
	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, 0, 0)
	require.Nil(t, err)
	assert.EqualValues(t, 5, n)
	assert.Equal(t, "text2", b.String())
}

func TestFileFetcherRootMountAcceptsRelativeHref(t *testing.T) {
	f := NewFileFetcher("/", "./testdata/directory")

	resource := f.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("subdirectory/text2.txt", false)})
	bin, err := resource.Read(t.Context(), 0, 0)

	require.Nil(t, err)
	assert.Equal(t, "text2", string(bin))
}

func TestFileFetcherDirectoryNotFound(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("dir_href/subdirectory", false)})
	_, err := resource.Read(t.Context(), 0, 0)
	assert.Equal(t, NotFound(err.Cause), err)
	_, err = resource.Stream(t.Context(), &bytes.Buffer{}, 0, 0)
	assert.Equal(t, NotFound(err.Cause), err)
}

func TestFileFetcherDirectoryTraversalNotFound(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("dir_href/../text.txt", false)})
	_, err := resource.Read(t.Context(), 0, 0)
	assert.Equal(t, NotFound(err.Cause), err, "cannot traverse up a directory using '..'")
	_, err = resource.Stream(t.Context(), &bytes.Buffer{}, 0, 0)
	assert.Equal(t, NotFound(err.Cause), err, "cannot traverse up a directory using '..'")
}

func TestFileFetcherSiblingDirectoryNotFound(t *testing.T) {
	// A directory sharing a name prefix with the fetcher's root must not be reachable.
	dir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "pub"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "pub-secret"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pub", "inside.txt"), []byte("inside"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "pub-secret", "leak.txt"), []byte("leak"), 0o644))

	fetcher := NewFileFetcher("", filepath.Join(dir, "pub"))
	defer fetcher.Close()

	resource := fetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("inside.txt", false)})
	bin, err := resource.Read(t.Context(), 0, 0)
	require.Nil(t, err)
	assert.Equal(t, "inside", string(bin))

	resource = fetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("../pub-secret/leak.txt", false)})
	_, err = resource.Read(t.Context(), 0, 0)
	assert.Equal(t, NotFound(err.Cause), err, "cannot escape into a prefix-sharing sibling directory")
}

func TestFileFetcherReadRange(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	bin, err := resource.Read(t.Context(), 0, 2)
	require.Nil(t, err)
	assert.Equal(t, "tex", string(bin), "read data should be the first three bytes of the file")

	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, 0, 2)
	require.Nil(t, err)
	assert.EqualValues(t, 3, n)
	assert.Equal(t, "tex", b.String(), "read data should be the first three bytes of the file")
}

func TestFileFetcherTwoRangesSameResource(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	bin, err := resource.Read(t.Context(), 0, 1)
	require.Nil(t, err)
	assert.Equal(t, "te", string(bin))
	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, 0, 1)
	require.Nil(t, err)
	assert.EqualValues(t, 2, n)
	assert.Equal(t, "te", b.String())

	bin, err = resource.Read(t.Context(), 1, 3)
	require.Nil(t, err)
	assert.Equal(t, "ext", string(bin))
	b.Reset()
	n, err = resource.Stream(t.Context(), &b, 1, 3)
	require.Nil(t, err)
	assert.EqualValues(t, 3, n)
	assert.Equal(t, "ext", b.String())
}

func TestFileFetcherOutOfRangeClamping(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	bin, err := resource.Read(t.Context(), -5, 60)
	require.Nil(t, err)
	assert.Equal(t, "text", string(bin))
	var b bytes.Buffer
	n, err := resource.Stream(t.Context(), &b, -5, 60)
	require.Nil(t, err)
	assert.EqualValues(t, 4, n)
	assert.Equal(t, "text", b.String())
}

func TestFileFetcherDecreasingRange(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	_, err := resource.Read(t.Context(), 60, 20)
	require.Error(t, err)
	assert.Equal(t, RangeNotSatisfiable(err.Cause), err, "range isn't satisfiable")
	_, err = resource.Stream(t.Context(), &bytes.Buffer{}, 60, 20)
	require.Error(t, err)
	assert.Equal(t, RangeNotSatisfiable(err.Cause), err, "range isn't satisfiable")
}

func TestFileFetcherComputingLength(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
	length, err := resource.Length(t.Context())
	require.Nil(t, err)
	assert.EqualValues(t, 4, length)
}

func TestFileFetcherDirectoryLengthNotFound(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("dir_href/subdirectory", false)})
	_, err := resource.Length(t.Context())
	assert.Equal(t, NotFound(err.Cause), err)
}

func TestFileFetcherFileNotFoundLength(t *testing.T) {
	resource := testFileFetcher.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("unknown", false)})
	_, err := resource.Length(t.Context())
	assert.Equal(t, NotFound(err.Cause), err)
}

func TestFileFetcherLinks(t *testing.T) {
	links, err := testFileFetcher.Links(t.Context())
	require.Nil(t, err)

	mustContain := manifest.LinkList{{
		Href:      manifest.MustNewHREFFromString("dir_href/subdirectory/hello.mp3", false),
		MediaType: &mediatype.MPEGAudio,
	}, {
		Href:      manifest.MustNewHREFFromString("dir_href/subdirectory/text2.txt", false),
		MediaType: &mediatype.Text,
	}, {
		Href:      manifest.MustNewHREFFromString("dir_href/text1.txt", false),
		MediaType: &mediatype.Text,
	}, {
		Href:      manifest.MustNewHREFFromString("file_href", false),
		MediaType: &mediatype.Text,
	}}

	assert.ElementsMatch(t, mustContain, links)
}

func TestFileFetcherLinksSkipsHiddenFiles(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".DS_Store"), []byte("metadata"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "text.txt"), []byte("hello"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(dir, ".hidden"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, ".hidden", "secret.txt"), []byte("secret"), 0o644))

	links, err := NewFileFetcher("dir_href", dir).Links(t.Context())
	require.NoError(t, err)

	assert.Equal(t, manifest.LinkList{{
		Href:      manifest.MustNewHREFFromString("dir_href/text.txt", false),
		MediaType: &mediatype.Text,
	}}, links)
}

func TestFileFetcherClosedResourcesDoNotAccumulate(t *testing.T) {
	f := NewFileFetcher("file_href", "./testdata/text.txt")
	defer f.Close()
	for range 256 {
		resource := f.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
		_, err := resource.Length(t.Context())
		require.Nil(t, err)
		resource.Close()
	}
	require.LessOrEqual(t, len(f.resources), 1, "closed request resources accumulated for the publication's lifetime")
}

func TestFileFetcherConcurrentRequestLifecycle(t *testing.T) {
	f := NewFileFetcher("file_href", "./testdata/text.txt")
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 32 {
				resource := f.Get(t.Context(), manifest.Link{Href: manifest.MustNewHREFFromString("file_href", false)})
				_, err := resource.Read(t.Context(), 0, 1)
				if err != nil {
					t.Errorf("resource read: %v", err)
				}
				resource.Close()
			}
		})
	}
	wg.Wait()
	f.Close()
	require.Empty(t, f.resources)
}

func TestFileFetcherLiteralFileNames(t *testing.T) {
	directory := t.TempDir()
	names := []string{"Issue #12.txt", "100%.txt", "a%20b.txt", "It's(1).txt"}
	for _, name := range names {
		require.NoError(t, os.WriteFile(filepath.Join(directory, name), []byte(name), 0o644))
	}
	fetcher := NewFileFetcher("", directory)
	defer fetcher.Close()
	links, err := fetcher.Links(t.Context())
	require.NoError(t, err)
	found := make([]string, 0, len(links))
	for _, link := range links {
		content, rerr := fetcher.Get(t.Context(), link).Read(t.Context(), 0, 0)
		require.Nil(t, rerr, link.Href.String())
		found = append(found, string(content))
	}
	assert.ElementsMatch(t, names, found)
}

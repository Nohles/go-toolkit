package audio

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nohles/go-toolkit/pkg/fetcher"
	"github.com/nohles/go-toolkit/pkg/manifest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// countingResource records how many underlying Read calls are made, to verify
// that readCache coalesces requests.
type countingResource struct {
	fetcher.Resource
	data  []byte
	reads int
}

func (r *countingResource) Length(_ context.Context) (int64, *fetcher.ResourceError) {
	return int64(len(r.data)), nil
}

func (r *countingResource) Read(_ context.Context, start, end int64) ([]byte, *fetcher.ResourceError) {
	r.reads++
	if end >= int64(len(r.data)) {
		end = int64(len(r.data)) - 1
	}
	if start > end {
		return []byte{}, nil
	}
	return r.data[start : end+1], nil
}

func TestReadCacheCorrectnessAndCoalescing(t *testing.T) {
	data := make([]byte, 700<<10) // 700 KiB -> blocks 0,1,2 (256 KiB each)
	for i := range data {
		data[i] = byte(i)
	}
	base, _ := bytesResource(data)
	src := &countingResource{Resource: base, data: data}
	c := newReadCache(src, int64(len(data)), 0, false) // 0 -> default 256 KiB blocks
	require.EqualValues(t, defaultCacheBlockSize, c.blockSize)
	ctx := t.Context()

	read := func(start, end int64) []byte {
		b, err := c.Read(ctx, start, end)
		require.Nil(t, err)
		return b
	}

	// First read of block 0.
	assert.Equal(t, data[0:10], read(0, 9))
	assert.Equal(t, 1, src.reads)

	// Subsequent reads within block 0 hit the cache (no new request).
	assert.Equal(t, data[100:201], read(100, 200))
	assert.Equal(t, 1, src.reads)

	// A read into block 1 triggers exactly one more request.
	assert.Equal(t, data[300<<10:(300<<10)+50], read(300<<10, (300<<10)+49))
	assert.Equal(t, 2, src.reads)

	// A span across blocks 0-2: only block 2 is missing -> one more request.
	assert.Equal(t, data[0:600<<10], read(0, (600<<10)-1))
	assert.Equal(t, 3, src.reads)

	// Reading past EOF returns the clamped tail, not an error.
	got := read(int64(len(data))-5, int64(len(data))+100)
	assert.Equal(t, data[len(data)-5:], got)
}

func TestReadCacheCustomBlockSize(t *testing.T) {
	data := make([]byte, 400<<10)
	for i := range data {
		data[i] = byte(i)
	}
	base, _ := bytesResource(data)
	src := &countingResource{Resource: base, data: data}
	c := newReadCache(src, int64(len(data)), 128<<10, false) // 128 KiB blocks
	require.EqualValues(t, 128<<10, c.blockSize)
	ctx := t.Context()

	b, err := c.Read(ctx, 0, 9)
	require.Nil(t, err)
	assert.Equal(t, data[0:10], b)
	assert.Equal(t, 1, src.reads) // block 0

	// Still within block 0 (< 128 KiB): cached.
	_, err = c.Read(ctx, 100, 200)
	require.Nil(t, err)
	assert.Equal(t, 1, src.reads)

	// At 200 KiB: block 1 with 128 KiB blocks (would be block 0 at 256 KiB).
	b, err = c.Read(ctx, 200<<10, (200<<10)+9)
	require.Nil(t, err)
	assert.Equal(t, data[200<<10:(200<<10)+10], b)
	assert.Equal(t, 2, src.reads)
}

func TestProbeCacheBlockSize(t *testing.T) {
	mp3 := manifest.Link{Href: manifest.MustNewHREFFromString("track.MP3", false)}
	m4a := manifest.Link{Href: manifest.MustNewHREFFromString("track.m4a", false)}
	local := fetcher.NewFileResource(mp3, filepath.Join(t.TempDir(), "track.MP3"))
	defer local.Close()
	wrapped := &countingResource{Resource: local}
	for _, tc := range []struct {
		name   string
		res    fetcher.Resource
		link   manifest.Link
		block  int64
		retain bool
		want   int64
	}{
		{"local MP3", local, mp3, 0, false, 16 << 10},
		{"explicit 256 KiB", local, mp3, 256 << 10, false, 256 << 10},
		{"custom", local, mp3, 64 << 10, false, 64 << 10},
		{"retained", local, mp3, 0, true, 256 << 10},
		{"other format", local, m4a, 0, false, 256 << 10},
		{"indirect", wrapped, mp3, 0, false, 256 << 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newProbeCache(tc.res, tc.link, 1<<20, tc.block, tc.retain)
			assert.Equal(t, tc.want, c.blockSize)
		})
	}
}

func TestLocalMP3ProbeCacheRetryAcrossBlocks(t *testing.T) {
	link := manifest.Link{Href: manifest.MustNewHREFFromString("track.mp3", false)}
	path := filepath.Join(t.TempDir(), "track.mp3")
	res := fetcher.NewFileResource(link, path)
	defer res.Close()
	data := make([]byte, 400<<10)
	for i := range data {
		data[i] = byte(i ^ (i >> 14))
	}
	c := newProbeCache(res, link, int64(len(data)), 0, false)
	_, err := c.Read(t.Context(), 0, 9)
	require.NotNil(t, err)
	require.NoError(t, os.WriteFile(path, data, 0600))
	header, err := c.Read(t.Context(), 0, 9)
	require.Nil(t, err)
	require.Equal(t, data[:10], header)
	// A large ID3 tag spans the cached header and multiple new blocks.
	tag, err := c.Read(t.Context(), 10, 350<<10)
	require.Nil(t, err)
	require.Equal(t, data[10:(350<<10)+1], tag)
}

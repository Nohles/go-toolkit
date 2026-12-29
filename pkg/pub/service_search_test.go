package pub

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/nohles/go-toolkit/pkg/search"
	"github.com/stretchr/testify/require"
)

func newSearchFixture(t *testing.T) *CorpusSearchService {
	t.Helper()
	s := NewCorpusSearchService(nil, nil, nil, WithSearchLimits(2, 5, 0, 0))
	corpus, err := (search.Extractor{}).Build(t.Context(), []search.Resource{
		{Bytes: []byte("once twice twice " + strings.Repeat("Maria Peter ", 6))},
	})
	require.NoError(t, err)
	s.corpus = corpus
	return s
}

func TestCorpusSearchReuse(t *testing.T) {
	s := newSearchFixture(t)
	ctx := t.Context()
	run := func(q string) *sliceIterator {
		it, err := s.Search(ctx, q)
		require.NoError(t, err)
		t.Cleanup(it.Close)
		return it.(*sliceIterator)
	}
	for _, q := range []string{"missing", "once", "twice"} {
		run(q)
		require.Nil(t, s.last)
	}
	a := run(strings.Repeat(" ", 1<<20) + "Maria ")
	b := run("Maria")
	require.Same(t, &a.matches[0], &b.matches[0])
	require.Equal(t, 5, cap(b.matches))
	require.True(t, b.truncated)
	total, known := b.Total()
	require.True(t, known)
	require.Equal(t, 5, total)
	first, err := a.Next(ctx)
	require.NoError(t, err)
	first.Locators[0].Text.Highlight = "edited"
	*first.Locators[0].Locations.Progression = -1

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	for _, q := range []string{"Maria", "Peter"} {
		_, err = s.Search(canceled, q)
		require.ErrorIs(t, err, context.Canceled)
	}
	_, err = b.Next(canceled)
	require.ErrorIs(t, err, context.Canceled)
	require.Same(t, &b.matches[0], &s.last.matches[0])
	variant := run("maria")
	require.NotSame(t, &variant.matches[0], &b.matches[0])
	require.Equal(t, "Peter", run("Peter").matches[0].Highlight)
	require.NotSame(t, &run("Maria").matches[0], &b.matches[0])

	for i, n := range []int{2, 2, 1} {
		page, err := b.Next(ctx)
		require.NoError(t, err)
		require.Equal(t, i+1, page.Number)
		require.Equal(t, i < 2, page.HasNext)
		require.Len(t, page.Locators, n)
		require.Equal(t, "Maria", page.Locators[0].Text.Highlight)
		require.NotEqual(t, -1.0, *page.Locators[0].Locations.Progression)
	}
	_, err = b.Next(ctx)
	require.ErrorIs(t, err, ErrIteratorDone)
	WithSearchLimits(1, 3, 0, 0)(s)
	require.Len(t, run("Maria").matches, 3)
}

func TestCorpusSearchRetentionLimits(t *testing.T) {
	require.Nil(t, boundedSearchResult(strings.Repeat("x", 801), make([]search.Match, 2), false))
	require.Nil(t, boundedSearchResult("x", make([]search.Match, 1001), false))
	require.Nil(t, boundedSearchResult("x", []search.Match{{Before: strings.Repeat("x", 256<<10)}, {After: "y"}}, false))
}

type changingEngine struct{ calls int }

func (e *changingEngine) Find(context.Context, *search.Corpus, string) ([]search.Match, error) {
	e.calls++
	if e.calls == 2 {
		return nil, errors.New("second call")
	}
	return make([]search.Match, 3), nil
}

func TestCorpusSearchCustomEngine(t *testing.T) {
	s := newSearchFixture(t)
	_, err := s.Search(t.Context(), "Maria")
	require.NoError(t, err)
	WithSearchEngine(&changingEngine{})(s)
	_, err = s.Search(t.Context(), "Maria")
	require.NoError(t, err)
	_, err = s.Search(t.Context(), "Maria")
	require.EqualError(t, err, "second call")
	require.Nil(t, s.last)
}

func TestCorpusSearchConcurrentReaders(t *testing.T) {
	s := newSearchFixture(t)
	ctx := t.Context()
	var readers sync.WaitGroup
	for i := range 24 {
		readers.Go(func() {
			q := []string{"Maria", "Maria", "Peter"}[i%3]
			it, err := s.Search(ctx, q)
			if err != nil {
				t.Error(err)
				return
			}
			defer it.Close()
			for n := 1; n <= 3; n++ {
				page, err := it.Next(ctx)
				if err != nil || page.Number != n || len(page.Locators) == 0 || page.Locators[0].Text.Highlight != q {
					t.Errorf("%s page %d: %+v, %v", q, n, page, err)
					return
				}
				page.Locators[0].Text.Highlight = "edited"
			}
		})
	}
	readers.Wait()
}

package epub

import (
	"testing"

	"github.com/nohles/go-toolkit/pkg/manifest"
	"github.com/nohles/go-toolkit/pkg/util/url"
	"github.com/stretchr/testify/assert"
)

func TestPublicationFactorySpineMembership(t *testing.T) {
	item := func(id, href string) Item {
		return Item{ID: id, Href: url.MustURLFromString(href)}
	}
	f := PublicationFactory{PackageDocument: PackageDocument{
		Manifest: []Item{
			item("a", "old.xhtml"),
			item("extra", "first.xhtml"),
			item("b", "b.xhtml"),
			item("aside", "aside.xhtml"),
			item("a", "a.xhtml"),
			item("extra", "last.xhtml"),
		},
		Spine: Spine{itemrefs: []ItemRef{
			{idref: "b", linear: true},
			{idref: "missing", linear: true},
			{idref: "aside", linear: false},
			{idref: "a", linear: true},
			{idref: "b", linear: true},
			{idref: "b", linear: false, properties: []string{VocabularyItemref + "page-spread-left"}},
		}},
	}}

	got := f.Create()
	assert.Equal(t, 3, cap(got.ReadingOrder), "reserve links only for resolved linear occurrences")
	b := manifest.Link{
		Href:       manifest.MustNewHREFFromString("b.xhtml", false),
		Properties: manifest.Properties{"page": "left"},
	}
	assert.Equal(t, manifest.LinkList{
		b,
		{Href: manifest.MustNewHREFFromString("a.xhtml", false)},
		b,
	}, got.ReadingOrder)
	assert.Equal(t, manifest.LinkList{
		{Href: manifest.MustNewHREFFromString("first.xhtml", false)},
		{Href: manifest.MustNewHREFFromString("aside.xhtml", false)},
		{Href: manifest.MustNewHREFFromString("last.xhtml", false)},
	}, got.Resources)
}

func TestPublicationFactoryEmptySpine(t *testing.T) {
	got := PublicationFactory{}.Create()
	assert.Equal(t, manifest.LinkList{}, got.ReadingOrder)
	assert.Equal(t, manifest.LinkList{}, got.Resources)
}

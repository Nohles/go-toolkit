package audio

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/nohles/go-toolkit/pkg/fetcher"
	"github.com/nohles/go-toolkit/pkg/manifest"
)

// InspectFileDuration reads only the ranges required to determine a local
// audio file's duration. It never enumerates or extracts embedded chapters.
func InspectFileDuration(filePath string) float64 {
	// PathEscape leaves colons intact. In the first segment of a relative
	// URL they must be escaped to keep the basename from becoming a scheme.
	basename := strings.ReplaceAll(url.PathEscape(filepath.Base(filePath)), ":", "%3A")
	link := manifest.Link{
		Href: manifest.MustNewHREFFromString(basename, false),
	}
	resource := fetcher.NewFileResource(link, filePath)
	defer resource.Close()
	return probeAudioFile(
		context.Background(),
		resource,
		link,
		nil,
		false,
		1,
	).Duration
}

package compliance

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Relocate rewrites the relative file of each result, which scanners give
// relative to dir, to be relative to root instead. Helm scanners prefix a
// chart's files with the chart's name rather than its directory, so when a
// file isn't in dir but is once its first segment is dropped, that segment
// is dropped.
func (p *Predicate) Relocate(dir, root string) error {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return err
	}
	prefix := escapePath(filepath.ToSlash(rel))
	for i := range p.Results.Runs {
		for j := range p.Results.Runs[i].Results {
			for k := range p.Results.Runs[i].Results[j].Locations {
				loc := p.Results.Runs[i].Results[j].Locations[k].PhysicalLocation
				if loc != nil {
					loc.ArtifactLocation.URI = relocateURI(loc.ArtifactLocation.URI, dir, prefix)
				}
			}
		}
	}
	return nil
}

func relocateURI(uri, dir, prefix string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "" || u.Host != "" || uri == "" || strings.HasPrefix(uri, "/") {
		return uri
	}
	file := path.Clean(u.Path)
	if !exists(dir, file) {
		if _, rest, ok := strings.Cut(file, "/"); ok && exists(dir, rest) {
			file = rest
		}
	}
	return path.Join(prefix, escapePath(file))
}

func exists(dir, file string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file)))
	return err == nil
}

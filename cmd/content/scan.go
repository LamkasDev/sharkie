package content

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LamkasDev/sharkie-pkg/cmd/pkg"
)

// maxScanDepth bounds how deep Scan looks into folders that are not content
// themselves (e.g. <library>/<game name>/DLC Songs/*.pkg).
const maxScanDepth = 3

// Library is the content found in a set of directories.
type Library struct {
	Sources []*Source
	// Errors lists unreadable candidates (path: error), for logging.
	Errors []string
}

// Scan finds content in dirs: .pkg files and extracted folders, looking into
// plain folders up to maxScanDepth levels deep.
func Scan(dirs ...string) *Library {
	library := &Library{}
	for _, dir := range dirs {
		library.scanDir(dir, 0)
	}

	return library
}

// scanDir adds the content in dir, descending into folders that are not content.
func (library *Library) scanDir(dir string, depth int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".partial") {
			continue
		}
		entryPath := filepath.Join(dir, name)
		if !entry.IsDir() {
			if pkg.IsPkgPath(name) {
				library.add(entryPath)
			}
			continue
		}
		if isContentDir(entryPath) {
			library.add(entryPath)
		} else if depth+1 < maxScanDepth {
			library.scanDir(entryPath, depth+1)
		}
	}
}

// isContentDir reports whether dir holds a param.sfo in either folder layout.
func isContentDir(dir string) bool {
	for _, sfoDir := range []string{"Sc0", "sce_sys"} {
		if _, err := os.Stat(filepath.Join(dir, sfoDir, "param.sfo")); err == nil {
			return true
		}
	}

	return false
}

// add reads one candidate, recording it as an error if unreadable.
func (library *Library) add(path string) {
	source, err := Read(path)
	if err != nil {
		library.Errors = append(library.Errors, path+": "+err.Error())
		return
	}
	library.Sources = append(library.Sources, source)
}

// Games returns the games, one per title ID, preferring a folder over a package.
func (library *Library) Games() []*Source {
	return dedupe(library.filter(KindGame, ""), func(s *Source) string { return s.TitleId })
}

// Patch returns the newest update for a title, or nil.
func (library *Library) Patch(titleId string) *Source {
	patches := library.filter(KindPatch, titleId)
	if len(patches) == 0 {
		return nil
	}

	return slices.MaxFunc(patches, func(a, b *Source) int {
		if c := compareVersions(a.Version, b.Version); c != 0 {
			return c
		}

		return comparePreferFolder(a, b)
	})
}

// Addcont returns a title's DLC, one per content ID, preferring folders.
func (library *Library) Addcont(titleId string) []*Source {
	return dedupe(library.filter(KindAddcont, titleId), func(s *Source) string { return s.ContentId })
}

// filter returns sources of a kind, for one title ID unless it is empty.
func (library *Library) filter(kind Kind, titleId string) []*Source {
	var sources []*Source
	for _, source := range library.Sources {
		if source.Kind == kind && (titleId == "" || source.TitleId == titleId) {
			sources = append(sources, source)
		}
	}

	return sources
}

// dedupe keeps one source per key, preferring folders, in first-seen order.
func dedupe(sources []*Source, key func(*Source) string) []*Source {
	var result []*Source
	index := map[string]int{}
	for _, source := range sources {
		i, seen := index[key(source)]
		if !seen {
			index[key(source)] = len(result)
			result = append(result, source)
		} else if comparePreferFolder(source, result[i]) > 0 {
			result[i] = source
		}
	}

	return result
}

// comparePreferFolder orders a folder above a package.
func comparePreferFolder(a, b *Source) int {
	switch {
	case a.IsPackage == b.IsPackage:
		return 0
	case !a.IsPackage:
		return 1
	}

	return -1
}

// compareVersions compares dotted versions such as 01.05 numerically.
func compareVersions(a, b string) int {
	aParts, bParts := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < max(len(aParts), len(bParts)); i++ {
		var aPart, bPart string
		if i < len(aParts) {
			aPart = strings.TrimLeft(aParts[i], "0")
		}
		if i < len(bParts) {
			bPart = strings.TrimLeft(bParts[i], "0")
		}
		if c := len(aPart) - len(bPart); c != 0 {
			return c
		}
		if c := strings.Compare(aPart, bPart); c != 0 {
			return c
		}
	}

	return 0
}

// Package content finds PS4 games, updates and additional content (DLC) in
// library directories, as packages or extracted folders, and opens their files.
package content

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/LamkasDev/sharkie-pkg/cmd/pkg"
)

// Kind tells what a piece of content is (from its param.sfo CATEGORY).
type Kind int

const (
	KindUnknown Kind = iota
	KindGame         // KindGame is an application (category gd).
	KindPatch        // KindPatch is an update for an application (category gp).
	KindAddcont      // KindAddcont is additional content (category ac).
)

// entitlementLabelOffset is where the entitlement label starts in a content ID (UP0000-CUSA00000_00-LABEL...).
const entitlementLabelOffset = 20

// Source is one game, update or DLC on disk; a .pkg file or an extracted folder.
type Source struct {
	Path      string
	IsPackage bool
	Kind      Kind
	TitleId   string
	ContentId string
	Title     string
	Version   string // Version is APP_VER (or VERSION when it is missing).

	// ImageDir and SfoDir locate the Image0 files and the param.sfo/icon
	// directory inside the source's file system.
	ImageDir string
	SfoDir   string
}

// EntitlementLabel returns the DLC's entitlement label, taken from its content ID.
func (s *Source) EntitlementLabel() string {
	if len(s.ContentId) <= entitlementLabelOffset {
		return ""
	}

	return s.ContentId[entitlementLabelOffset:]
}

// Read describes the content at path; a .pkg file or a folder laid out as
// Image0/ + Sc0/ (extracted packages) or with sce_sys/ at its root.
func Read(path string) (*Source, error) {
	if pkg.IsPkgPath(path) {
		return readPackage(path)
	}
	for _, layout := range []struct{ image, sfo string }{{"Image0", "Sc0"}, {".", "sce_sys"}} {
		data, err := os.ReadFile(filepath.Join(path, layout.sfo, "param.sfo"))
		if err != nil {
			continue
		}
		source, err := newSource(path, false, data)
		if err != nil {
			return nil, err
		}
		source.ImageDir, source.SfoDir = layout.image, layout.sfo

		return source, nil
	}

	return nil, fs.ErrNotExist
}

// readPackage describes a .pkg file from its param.sfo.
func readPackage(path string) (*Source, error) {
	p, err := pkg.Open(path)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	data, err := p.ReadParamSfo()
	if err != nil {
		return nil, err
	}
	source, err := newSource(path, true, data)
	if err != nil {
		return nil, err
	}
	source.ImageDir, source.SfoDir = "Image0", "Sc0"

	return source, nil
}

// newSource fills a Source from param.sfo data.
func newSource(path string, isPackage bool, sfoData []byte) (*Source, error) {
	sfo, err := pkg.ParseParamSfo(sfoData)
	if err != nil {
		return nil, err
	}
	source := &Source{
		Path:      path,
		IsPackage: isPackage,
		TitleId:   sfo.Strings["TITLE_ID"],
		ContentId: sfo.Strings["CONTENT_ID"],
		Title:     sfo.Strings["TITLE"],
		Version:   sfo.Strings["APP_VER"],
	}
	if source.Version == "" {
		source.Version = sfo.Strings["VERSION"]
	}
	category := sfo.Strings["CATEGORY"]
	switch {
	case strings.HasPrefix(category, "gd"):
		source.Kind = KindGame
	case strings.HasPrefix(category, "gp"):
		source.Kind = KindPatch
	case strings.HasPrefix(category, "ac"):
		source.Kind = KindAddcont
	}

	return source, nil
}

// Open returns the source's file system; the package view or the folder.
// The closer releases a package and is a no-op for folders.
func (s *Source) Open() (fs.FS, func() error, error) {
	if !s.IsPackage {
		return os.DirFS(s.Path), func() error { return nil }, nil
	}
	p, err := pkg.Open(s.Path)
	if err != nil {
		return nil, nil, err
	}
	fsys, err := p.FS()
	if err != nil {
		p.Close()
		return nil, nil, err
	}

	return fsys, p.Close, nil
}

// HasImageData reports whether the source has files beyond its sce_sys
// metadata; DLC without any is a license only.
func (s *Source) HasImageData(fsys fs.FS) bool {
	entries, err := fs.ReadDir(fsys, s.ImageDir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		name := path.Join(s.ImageDir, entry.Name())
		if name != path.Join(s.ImageDir, "sce_sys") && name != s.SfoDir && entry.Name() != pkg.InstallMarker {
			return true
		}
	}

	return false
}

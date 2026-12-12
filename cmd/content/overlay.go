package content

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"
)

// Layer is one source's files as seen by a GameFS.
type Layer struct {
	FS       fs.FS
	ImageDir string
	SfoDir   string
}

// LayerOf returns the layer for a source opened as fsys.
func LayerOf(source *Source, fsys fs.FS) Layer {
	return Layer{FS: fsys, ImageDir: source.ImageDir, SfoDir: source.SfoDir}
}

// GameFS presents layers as one Image0/ + Sc0/ tree, the way a console
// overlays an update on its game; earlier layers win, directories merge.
type GameFS struct {
	layers []Layer
}

// NewGameFS stacks layers, highest priority first.
func NewGameFS(layers ...Layer) *GameFS {
	return &GameFS{layers: layers}
}

// translate maps a GameFS path to a path inside one layer.
func (layer Layer) translate(name string) (string, bool) {
	top, rest, _ := strings.Cut(name, "/")
	var dir string
	switch top {
	case "Image0":
		dir = layer.ImageDir
	case "Sc0":
		dir = layer.SfoDir
	default:
		return "", false
	}

	return path.Join(dir, rest), true
}

// Stat returns the info of the first layer that has name.
func (g *GameFS) Stat(name string) (fs.FileInfo, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return rootInfo{}, nil
	}
	for _, layer := range g.layers {
		layerName, ok := layer.translate(name)
		if !ok {
			continue
		}
		info, err := fs.Stat(layer.FS, layerName)
		if err != nil {
			continue
		}
		// Image0 and Sc0 stand for differently named layer directories.
		if name == "Image0" || name == "Sc0" {
			return rootInfo{name: name}, nil
		}

		return info, nil
	}

	return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrNotExist}
}

// ReadDir merges a directory across layers, earlier layers winning per name.
func (g *GameFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrInvalid}
	}
	if name == "." {
		return []fs.DirEntry{rootEntry("Image0"), rootEntry("Sc0")}, nil
	}

	found := false
	merged := map[string]fs.DirEntry{}
	for _, layer := range g.layers {
		layerName, ok := layer.translate(name)
		if !ok {
			continue
		}
		entries, err := fs.ReadDir(layer.FS, layerName)
		if err != nil {
			continue
		}
		found = true
		for _, entry := range entries {
			if _, seen := merged[entry.Name()]; !seen {
				merged[entry.Name()] = entry
			}
		}
	}
	if !found {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}
	entries := make([]fs.DirEntry, 0, len(merged))
	for _, entry := range merged {
		entries = append(entries, entry)
	}
	slices.SortFunc(entries, func(a, b fs.DirEntry) int { return strings.Compare(a.Name(), b.Name()) })

	return entries, nil
}

// Open opens a file from the first layer that has it or a merged directory.
func (g *GameFS) Open(name string) (fs.File, error) {
	info, err := g.Stat(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: errors.Unwrap(err)}
	}
	if info.IsDir() {
		entries, err := g.ReadDir(name)
		if err != nil {
			return nil, err
		}

		return &mergedDir{info: info, entries: entries}, nil
	}
	for _, layer := range g.layers {
		if layerName, ok := layer.translate(name); ok {
			if file, err := layer.FS.Open(layerName); err == nil {
				return file, nil
			}
		}
	}

	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// mergedDir is an open GameFS directory.
type mergedDir struct {
	info    fs.FileInfo
	entries []fs.DirEntry
	offset  int
}

func (d *mergedDir) Stat() (fs.FileInfo, error) { return d.info, nil }

func (d *mergedDir) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: d.info.Name(), Err: errors.New("is a directory")}
}

func (d *mergedDir) Close() error { return nil }

// ReadDir pages through the merged entries like os.File.ReadDir.
func (d *mergedDir) ReadDir(count int) ([]fs.DirEntry, error) {
	remaining := d.entries[d.offset:]
	if count <= 0 {
		d.offset = len(d.entries)
		return remaining, nil
	}
	if len(remaining) == 0 {
		return nil, io.EOF
	}
	n := min(count, len(remaining))
	d.offset += n

	return remaining[:n], nil
}

// rootInfo describes the synthetic GameFS root and its two directories.
type rootInfo struct{ name string }

func (i rootInfo) Name() string {
	if i.name == "" {
		return "."
	}

	return i.name
}

func (rootInfo) Size() int64        { return 0 }
func (rootInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o755 }
func (rootInfo) ModTime() time.Time { return time.Time{} }
func (rootInfo) IsDir() bool        { return true }
func (rootInfo) Sys() any           { return nil }

// rootEntry is a directory entry of the GameFS root.
func rootEntry(name string) fs.DirEntry {
	return fs.FileInfoToDirEntry(rootInfo{name: name})
}

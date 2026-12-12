package fs

import (
	"bytes"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"
)

// imageBacking ties a node to a file or directory inside a read-only image
// (such as a streamed .pkg), the way hostPath ties one to the host.
type imageBacking struct {
	fsys fs.FS
	// name is the slash-separated path inside fsys.
	name string
	// hostPath is a host-style alias of name (GameDirectory/...), which the
	// module loader resolves back into the image.
	hostPath string
}

// child returns the backing of an entry inside this directory.
func (image *imageBacking) child(name string) *imageBacking {
	child := &imageBacking{fsys: image.fsys, name: path.Join(image.name, name)}
	if image.hostPath != "" {
		child.hostPath = filepath.Join(image.hostPath, name)
	}

	return child
}

// MountImage maps the directory root of a read-only fs.FS into the virtual
// filesystem; hostPath is the host-style path that stands for that directory
// or empty when it has none.
func (fsys *FS) MountImage(path string, image fs.FS, root string, hostPath string) error {
	if err := fsys.MkdirAll(path, 0777); err != nil {
		return err
	}
	node, err := fsys.resolveDir(path)
	if err != nil {
		return err
	}
	node.mu.Lock()
	defer node.mu.Unlock()

	node.hostPath = ""
	node.image = &imageBacking{fsys: image, name: root, hostPath: hostPath}
	node.ReadOnly = true
	node.children = make(map[string]*Node)

	return nil
}

// resolveImagePath finds name inside an image directory, falling back to a
// case-insensitive match like resolveHostPath.
func resolveImagePath(dir *imageBacking, name string) (*imageBacking, fs.FileInfo, error) {
	exact := dir.child(name)
	info, err := fs.Stat(exact.fsys, exact.name)
	if err == nil {
		return exact, info, nil
	}
	entries, readErr := fs.ReadDir(dir.fsys, dir.name)
	if readErr != nil {
		return nil, nil, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			info, err = entry.Info()
			if err != nil {
				return nil, nil, err
			}

			return dir.child(entry.Name()), info, nil
		}
	}

	return nil, nil, fs.ErrNotExist
}

// readImageDir lists an image directory for Node.ReadDir.
func readImageDir(image *imageBacking, entriesMap map[string]fs.FileInfo) {
	entries, err := fs.ReadDir(image.fsys, image.name)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil {
			entriesMap[entry.Name()] = info
		}
	}
}

// imageReaderAt returns a reader for the node's image file, opening it once;
// files without ReadAt are read into memory.
func (node *Node) imageReaderAt() (io.ReaderAt, error) {
	node.imageMu.Lock()
	defer node.imageMu.Unlock()
	if node.imageReader != nil {
		return node.imageReader, nil
	}
	file, err := node.image.fsys.Open(node.image.name)
	if err != nil {
		return nil, err
	}
	if readerAt, ok := file.(io.ReaderAt); ok {
		node.imageReader = readerAt
		return readerAt, nil
	}

	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, err
	}
	node.imageReader = bytes.NewReader(data)

	return node.imageReader, nil
}

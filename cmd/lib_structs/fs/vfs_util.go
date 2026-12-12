package fs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// resolveHostPath performs a case-insensitive search on the physical host OS.
func resolveHostPath(parentPath, name string) (string, os.FileInfo, error) {
	exactPath := filepath.Join(parentPath, name)
	info, err := os.Stat(exactPath)
	if err == nil {
		return exactPath, info, nil
	}
	if !os.IsNotExist(err) {
		return "", nil, err
	}

	// Read directory and do a case-insensitive search.
	entries, err := os.ReadDir(parentPath)
	if err != nil {
		return "", nil, err
	}
	for _, entry := range entries {
		if strings.EqualFold(entry.Name(), name) {
			actualPath := filepath.Join(parentPath, entry.Name())
			info, err = os.Stat(actualPath)
			if err != nil {
				return "", nil, err
			}
			return actualPath, info, nil
		}
	}

	return "", nil, fs.ErrNotExist
}

// lookupChildLocked finds a child of dir, caching a node for a host or image
// entry not seen yet. The caller holds dir.mu for writing.
func lookupChildLocked(dir *Node, name string) (*Node, string) {
	if child, actualName := findVirtualChild(dir, name); child != nil {
		return child, actualName
	}
	child, err := newBackedChild(dir, name)
	if err != nil {
		return nil, ""
	}
	dir.children[child.name] = child

	return child, child.name
}

// newBackedChild builds, without caching, a node for an entry of dir's host
// directory or image. The caller holds dir.mu.
func newBackedChild(dir *Node, name string) (*Node, error) {
	var info fs.FileInfo
	child := &Node{ReadOnly: dir.ReadOnly, children: make(map[string]*Node)}
	switch {
	case dir.image != nil:
		image, imageInfo, err := resolveImagePath(dir.image, name)
		if err != nil {
			return nil, err
		}
		child.image, info = image, imageInfo
	case dir.hostPath != "":
		hostPath, hostInfo, err := resolveHostPath(dir.hostPath, name)
		if err != nil {
			return nil, err
		}
		child.hostPath, info = hostPath, hostInfo
	default:
		return nil, fs.ErrNotExist
	}
	child.name = info.Name()
	child.isDir = info.IsDir()
	child.mode = info.Mode()
	child.modTime = info.ModTime()
	child.size = info.Size()

	return child, nil
}

// backingHostPath returns the host path behind a node, or the host-style alias of its image entry.
func (node *Node) backingHostPath() (string, error) {
	switch {
	case node.hostPath != "":
		return node.hostPath, nil
	case node.image != nil && node.image.hostPath != "":
		return node.image.hostPath, nil
	}

	return "", errors.New("node has no host path")
}

// findVirtualChild performs a case-insensitive search in a virtual Node's children map.
func findVirtualChild(dir *Node, name string) (*Node, string) {
	if child, ok := dir.children[name]; ok {
		return child, name
	}
	for k, v := range dir.children {
		if strings.EqualFold(k, name) {
			return v, k
		}
	}

	return nil, ""
}

package fs

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// FS represents a POSIX-style in-memory file system tree.
type FS struct {
	mu   sync.RWMutex
	root *Node
}

// Node represents a file or directory in memory.
type Node struct {
	name     string
	isDir    bool
	mode     fs.FileMode
	modTime  time.Time
	data     []byte
	hostPath string
	ReadOnly bool
	size     int64
	children map[string]*Node
	mu       sync.RWMutex
}

// NewFS creates a new in-memory file system tree.
func NewFS() *FS {
	return &FS{
		root: &Node{
			name:     "/",
			isDir:    true,
			mode:     fs.ModeDir | 0777,
			modTime:  time.Now(),
			children: make(map[string]*Node),
		},
	}
}

// resolveDir traverses the path to find the target directory node.
func (fsys *FS) resolveDir(path string) (*Node, error) {
	path = strings.TrimLeft(path, "/")
	if path == "" || path == "." {
		return fsys.root, nil
	}

	parts := strings.Split(path, "/")
	curr := fsys.root
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		curr.mu.Lock()
		child, actualPart := findVirtualChild(curr, part)
		ok := child != nil
		if !ok && curr.hostPath != "" {
			if targetHostPath, info, err := resolveHostPath(curr.hostPath, part); err == nil {
				actualPart = info.Name()
				child = &Node{
					name:     actualPart,
					isDir:    info.IsDir(),
					mode:     info.Mode(),
					modTime:  info.ModTime(),
					hostPath: targetHostPath,
					ReadOnly: curr.ReadOnly,
					size:     info.Size(),
					children: make(map[string]*Node),
				}
				curr.children[actualPart] = child
				ok = true
			}
		}
		curr.mu.Unlock()
		if !ok {
			return nil, fs.ErrNotExist
		}
		if !child.isDir {
			return nil, errors.New("not a directory")
		}
		curr = child
	}

	return curr, nil
}

// splitPath cleans a virtual path and splits it into parent directory, base name,
// and a boolean indicating whether the original path requested directory semantics via a trailing slash.
func splitPath(rawPath string) (dirPath string, baseName string, hadTrailingSlash bool) {
	if rawPath == "" {
		return ".", "", false
	}
	trimmedRight := strings.TrimRight(rawPath, "/")
	if trimmedRight == "" {
		// Root directory.
		return "", "", true
	}
	hadTrailingSlash = len(rawPath) > len(trimmedRight)
	cleanPath := path.Clean(rawPath)
	p := strings.TrimLeft(cleanPath, "/")
	if p == "" || p == "." {
		return "", "", true
	}
	if idx := strings.LastIndex(p, "/"); idx >= 0 {
		return p[:idx], p[idx+1:], hadTrailingSlash
	}

	return ".", p, hadTrailingSlash
}

// GetHostPath returns the underlying host path for a given virtual path, if it exists.
func (fsys *FS) GetHostPath(path string) (string, error) {
	fsys.mu.RLock()
	defer fsys.mu.RUnlock()

	dirPath, baseName, _ := splitPath(path)
	dir, err := fsys.resolveDir(dirPath)
	if err != nil {
		return "", err
	}
	if baseName == "" {
		if dir.hostPath == "" {
			return "", errors.New("node has no host path")
		}
		return dir.hostPath, nil
	}

	dir.mu.RLock()
	defer dir.mu.RUnlock()
	node, _ := findVirtualChild(dir, baseName)
	if node != nil {
		if node.hostPath == "" {
			return "", errors.New("node has no host path")
		}
		return node.hostPath, nil
	}
	if dir.hostPath != "" {
		if targetHostPath, _, err := resolveHostPath(dir.hostPath, baseName); err == nil {
			return targetHostPath, nil
		}
	}

	return "", fs.ErrNotExist
}

// MkdirAll creates a directory and all its parents.
func (fsys *FS) MkdirAll(path string, perm os.FileMode) error {
	path = strings.TrimLeft(path, "/")
	if path == "" || path == "." {
		return nil
	}

	parts := strings.Split(path, "/")
	var currentPath string
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if currentPath == "" {
			currentPath = part
		} else {
			currentPath = currentPath + "/" + part
		}

		err := fsys.Mkdir(currentPath, perm)
		if err == nil {
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			return err
		}
		if _, resolveErr := fsys.resolveDir(currentPath); resolveErr != nil {
			if errors.Is(resolveErr, fs.ErrInvalid) || resolveErr.Error() == "not a directory" {
				return fs.ErrExist
			}
			return resolveErr
		}
	}

	return nil
}

// Mkdir creates a single directory. It fails if the directory already exists or the parent doesn't exist.
func (fsys *FS) Mkdir(path string, perm os.FileMode) error {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()

	dirPath, baseName, _ := splitPath(path)
	if baseName == "" {
		if path == "" {
			return fs.ErrNotExist
		}
		return fs.ErrExist
	}

	dir, err := fsys.resolveDir(dirPath)
	if err != nil {
		return err // parent doesn't exist or is not a directory.
	}
	if dir.ReadOnly {
		return fs.ErrPermission
	}
	dir.mu.Lock()
	defer dir.mu.Unlock()

	child, actualName := findVirtualChild(dir, baseName)
	if child != nil {
		return fs.ErrExist
	}
	if dir.hostPath != "" {
		if _, _, err := resolveHostPath(dir.hostPath, baseName); err == nil {
			return fs.ErrExist
		}
		targetHostPath := filepath.Join(dir.hostPath, baseName)
		errMk := os.Mkdir(targetHostPath, perm)
		if errMk != nil {
			if os.IsExist(errMk) {
				return fs.ErrExist
			}
			return errMk
		}
		actualName = baseName
		child = &Node{
			name:     actualName,
			isDir:    true,
			mode:     fs.ModeDir | perm,
			modTime:  time.Now(),
			hostPath: targetHostPath,
			ReadOnly: dir.ReadOnly,
			children: make(map[string]*Node),
		}
	} else {
		if actualName == "" {
			actualName = baseName
		}
		child = &Node{
			name:     actualName,
			isDir:    true,
			mode:     fs.ModeDir | perm,
			modTime:  time.Now(),
			children: make(map[string]*Node),
		}
	}
	dir.children[actualName] = child
	dir.modTime = time.Now()

	return nil
}

// GetOrCreateNode retrieves a node or creates it if it doesn't exist and create is true.
func (fsys *FS) GetOrCreateNode(name string, create bool, excl bool, perm os.FileMode) (*Node, error) {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()

	dirPath, baseName, hadTrailingSlash := splitPath(name)
	if baseName == "" {
		// Target is the root directory.
		if create {
			if excl {
				return nil, fs.ErrExist
			}
			return nil, errors.New("is a directory")
		}
		return fsys.root, nil
	}

	// Find the parent directory.
	dir, err := fsys.resolveDir(dirPath)
	if err != nil {
		return nil, err
	}
	dir.mu.Lock()
	defer dir.mu.Unlock()

	node, actualName := findVirtualChild(dir, baseName)
	exists := node != nil
	var targetHostPath string
	if !exists && dir.hostPath != "" {
		if foundHostPath, info, err := resolveHostPath(dir.hostPath, baseName); err == nil {
			actualName = info.Name()
			targetHostPath = foundHostPath
			node = &Node{
				name:     actualName,
				isDir:    info.IsDir(),
				mode:     info.Mode(),
				modTime:  info.ModTime(),
				hostPath: targetHostPath,
				ReadOnly: dir.ReadOnly,
				size:     info.Size(),
				children: make(map[string]*Node),
			}
			dir.children[actualName] = node
			exists = true
		} else {
			targetHostPath = filepath.Join(dir.hostPath, baseName)
			actualName = baseName
		}
	}
	if !exists {
		if !create {
			return nil, fs.ErrNotExist
		}
		// In POSIX, open with O_CREAT on a pathname ending in '/' must fail with EISDIR.
		if hadTrailingSlash {
			return nil, errors.New("is a directory")
		}
		if dir.ReadOnly {
			return nil, fs.ErrPermission
		}
		if actualName == "" {
			actualName = baseName
		}
		if dir.hostPath != "" {
			f, err := os.OpenFile(targetHostPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
			if err != nil {
				return nil, err
			}
			f.Close()
			node = &Node{
				name:     actualName,
				isDir:    false,
				mode:     perm,
				modTime:  time.Now(),
				hostPath: targetHostPath,
				ReadOnly: false,
				size:     0,
				children: make(map[string]*Node),
			}
		} else {
			node = &Node{
				name:    actualName,
				isDir:   false,
				mode:    perm,
				modTime: time.Now(),
				data:    make([]byte, 0),
			}
		}
		dir.children[actualName] = node
	} else {
		if create && excl {
			return nil, fs.ErrExist
		}
		// If a path has a trailing slash, POSIX requires that the resolved target is a directory.
		if hadTrailingSlash && !node.isDir {
			return nil, errors.New("not a directory")
		}
	}

	return node, nil
}

// Remove deletes the named file or (empty) directory from the virtual filesystem.
func (fsys *FS) Remove(name string) error {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()

	dirPath, baseName, _ := splitPath(name)
	if baseName == "" {
		return errors.New("cannot remove root directory")
	}

	// Find the parent directory.
	dir, err := fsys.resolveDir(dirPath)
	if err != nil {
		return err
	}
	if dir.ReadOnly {
		return fs.ErrPermission
	}
	dir.mu.Lock()
	defer dir.mu.Unlock()

	node, actualName := lookupChildLocked(dir, baseName)
	if node == nil {
		return fs.ErrNotExist
	}

	// Optional POSIX check: if it's a directory, ensure it's empty before removal.
	if node.isDir && len(node.children) > 0 {
		return errors.New("directory not empty")
	}
	// TODO: remove if mounted.

	// Delete the host entry too, or the next lookup would find it again.
	if node.hostPath != "" {
		if err := os.Remove(node.hostPath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}

	// Remove from the parent's map.
	delete(dir.children, actualName)
	dir.modTime = time.Now()

	return nil
}

// ReadDir reads the contents of the directory, merging virtual nodes and mapped host files.
func (node *Node) ReadDir() ([]fs.FileInfo, error) {
	node.mu.RLock()
	defer node.mu.RUnlock()
	if !node.isDir {
		return nil, errors.New("is not a directory")
	}
	entriesMap := make(map[string]fs.FileInfo)

	// Fetch from host filesystem if mounted.
	if node.hostPath != "" {
		entries, err := os.ReadDir(node.hostPath)
		if err == nil {
			for _, e := range entries {
				if info, err := e.Info(); err == nil {
					entriesMap[e.Name()] = info
				}
			}
		}
	}

	// Fetch virtual children.
	for name, child := range node.children {
		if info, err := child.Stat(); err == nil {
			entriesMap[name] = info
		}
	}

	// Convert map to a slice.
	var result []fs.FileInfo
	for _, info := range entriesMap {
		result = append(result, info)
	}

	return result, nil
}

// Mount maps a host OS folder into the virtual filesystem.
func (fsys *FS) Mount(path string, hostPath string, readOnly bool) error {
	if err := fsys.MkdirAll(path, 0777); err != nil {
		return err
	}

	// Find the parent directory.
	node, err := fsys.resolveDir(path)
	if err != nil {
		return err
	}
	node.mu.Lock()
	defer node.mu.Unlock()

	node.hostPath = hostPath
	node.ReadOnly = readOnly
	node.children = make(map[string]*Node)

	return nil
}

// Unmount unmaps a host OS folder from the virtual filesystem.
func (fsys *FS) Unmount(path string) error {
	// Find the parent directory.
	node, err := fsys.resolveDir(path)
	if err != nil {
		return err
	}
	node.mu.Lock()
	defer node.mu.Unlock()

	node.hostPath = ""
	node.ReadOnly = false
	node.children = make(map[string]*Node)

	return nil
}

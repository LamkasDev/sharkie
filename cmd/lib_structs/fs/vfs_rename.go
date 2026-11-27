package fs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Rename moves a file or directory to a new path, replacing an existing file
// there, and renames the backing host entry when it has one.
func (fsys *FS) Rename(oldName, newName string) error {
	fsys.mu.Lock()
	defer fsys.mu.Unlock()

	oldDirPath, oldBase, _ := splitPath(oldName)
	newDirPath, newBase, _ := splitPath(newName)
	if oldBase == "" || newBase == "" {
		return errors.New("is a directory")
	}
	oldDir, err := fsys.resolveDir(oldDirPath)
	if err != nil {
		return err
	}
	newDir, err := fsys.resolveDir(newDirPath)
	if err != nil {
		return err
	}
	if oldDir.ReadOnly || newDir.ReadOnly {
		return fs.ErrPermission
	}

	// Lock each parent once; both may be the same directory.
	oldDir.mu.Lock()
	defer oldDir.mu.Unlock()
	if newDir != oldDir {
		newDir.mu.Lock()
		defer newDir.mu.Unlock()
	}

	node, oldActual := lookupChildLocked(oldDir, oldBase)
	if node == nil {
		return fs.ErrNotExist
	}
	target, targetActual := lookupChildLocked(newDir, newBase)
	if target == node {
		return nil
	}
	if err := checkRenameTarget(node, target); err != nil {
		return err
	}
	if err := renameHostEntry(node, newDir, newBase); err != nil {
		return err
	}

	// Move the node in the tree, dropping whatever it replaced.
	if target != nil {
		delete(newDir.children, targetActual)
	}
	delete(oldDir.children, oldActual)
	node.name = newBase
	newDir.children[newBase] = node
	oldDir.modTime, newDir.modTime = time.Now(), time.Now()

	return nil
}

// checkRenameTarget applies POSIX rules for replacing an existing entry.
func checkRenameTarget(node, target *Node) error {
	switch {
	case target == nil:
		return nil
	case target.isDir && !node.isDir:
		return errors.New("is a directory")
	case !target.isDir && node.isDir:
		return errors.New("not a directory")
	case target.isDir && len(target.children) > 0:
		return errors.New("directory not empty")
	}

	return nil
}

// renameHostEntry renames node's host file into newDir. A renamed directory
// drops its cached children, since their host paths changed with it.
func renameHostEntry(node, newDir *Node, newBase string) error {
	if node.hostPath == "" {
		return nil
	}
	if newDir.hostPath == "" {
		return errors.New("cross-device link")
	}

	newHostPath := filepath.Join(newDir.hostPath, newBase)
	if err := os.Rename(node.hostPath, newHostPath); err != nil {
		return err
	}
	node.hostPath = newHostPath
	if node.isDir {
		node.children = make(map[string]*Node)
	}

	return nil
}

package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/LamkasDev/sharkie-pkg/cmd/pkg"
)

var (
	// GamePackage is the package a streamed game runs from, nil for a game directory.
	GamePackage *pkg.Pkg
	// GameFS serves a streamed game's files (Image0/..., Sc0/...), nil for a game directory.
	GameFS fs.FS
)

// OpenGamePackage opens a .pkg to run in place; GameDirectory becomes the
// package path, under which game file paths resolve into the package.
func OpenGamePackage(pkgPath string) error {
	pkgPath, err := filepath.Abs(pkgPath)
	if err != nil {
		return err
	}
	p, err := pkg.Open(pkgPath)
	if err != nil {
		return err
	}
	titleId, err := p.TitleId()
	if err != nil {
		p.Close()
		return err
	}
	if !filepath.IsLocal(titleId) || strings.ContainsAny(titleId, `/\`) {
		p.Close()
		return errors.New("unsafe title ID " + titleId)
	}
	fsys, err := p.FS()
	if err != nil {
		p.Close()
		return err
	}

	// Name the game by title ID, like an extraction, so both share saves and caches.
	GamePackage, GameFS = p, fsys
	GameDirectory, GameName = pkgPath, titleId

	return nil
}

// GamePackagePath returns the slash-separated path inside the game package
// for a host-style path under GameDirectory, when the game is streamed.
func GamePackagePath(path string) (string, bool) {
	if GameFS == nil {
		return "", false
	}
	rel, err := filepath.Rel(GameDirectory, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// StatGameFile stats a host path, looking inside the game package for paths under a streamed game.
func StatGameFile(path string) (fs.FileInfo, error) {
	if rel, ok := GamePackagePath(path); ok {
		return fs.Stat(GameFS, rel)
	}

	return os.Stat(path)
}

// ReadGameFile reads a host path, looking inside the game package for paths under a streamed game.
func ReadGameFile(path string) ([]byte, error) {
	if rel, ok := GamePackagePath(path); ok {
		return fs.ReadFile(GameFS, rel)
	}

	return os.ReadFile(path)
}

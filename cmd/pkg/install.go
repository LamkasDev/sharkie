package pkg

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/psf"
)

// installMarker records which package a directory was extracted from, so a
// finished extraction can be reused and a stale one replaced.
const installMarker = ".sharkie-pkg"

// IsPkgPath reports whether path names a .pkg file.
func IsPkgPath(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".pkg")
}

// TitleId returns the package's TITLE_ID (e.g. CUSA00265).
func (p *Pkg) TitleId() (string, error) {
	data, err := p.ReadParamSfo()
	if err == nil {
		if sfo, err := psf.NewPsfFromData(data); err == nil {
			if id := sfo.MapStrings["TITLE_ID"]; id != "" {
				return id, nil
			}
		}
	}

	// Content IDs look like UP4433-CUSA00265_00-MINECRAFTPS40001.
	if cid := p.Header.ContentId; len(cid) >= 16 && cid[6] == '-' {
		return cid[7:16], nil
	}

	return "", fmt.Errorf("could not determine title ID")
}

// Install extracts pkgPath into <libraryDir>/<TITLE_ID> unless an up-to-date
// extraction already exists there, and returns the game directory.
func Install(pkgPath string, libraryDir string, progress Progress) (string, error) {
	pkgPath, err := filepath.Abs(pkgPath)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(pkgPath)
	if err != nil {
		return "", err
	}
	p, err := Open(pkgPath)
	if err != nil {
		return "", err
	}
	defer p.Close()
	titleId, err := p.TitleId()
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(titleId) || strings.ContainsAny(titleId, `/\`) {
		return "", fmt.Errorf("unsafe title ID %q", titleId)
	}

	gameDir := filepath.Join(libraryDir, titleId)
	marker := fmt.Sprintf("%s\n%d\n%d\n", pkgPath, info.Size(), info.ModTime().Unix())
	if existing, err := os.ReadFile(filepath.Join(gameDir, installMarker)); err == nil {
		if string(existing) == marker {
			return gameDir, nil
		}
		// Extracted from a different/changed package; replace it.
		if err = os.RemoveAll(gameDir); err != nil {
			return "", fmt.Errorf("remove stale extraction: %w", err)
		}
	} else if _, err := os.Stat(gameDir); err == nil {
		// A game directory we did not create (e.g. a manual dump); leave it alone.
		return "", fmt.Errorf("%s already exists and was not extracted from a package; remove it or launch it directly", gameDir)
	}

	partial := gameDir + ".partial"
	if err = os.RemoveAll(partial); err != nil {
		return "", err
	}
	if err = p.Extract(partial, progress); err != nil {
		os.RemoveAll(partial)
		return "", fmt.Errorf("extract %s: %w", filepath.Base(pkgPath), err)
	}
	if err = os.WriteFile(filepath.Join(partial, installMarker), []byte(marker), 0644); err != nil {
		return "", err
	}
	if err = os.Rename(partial, gameDir); err != nil {
		return "", err
	}

	return gameDir, nil
}

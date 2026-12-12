package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/LamkasDev/sharkie-pkg/cmd/pkg"
	"github.com/LamkasDev/sharkie/cmd/content"
)

// GameAddon is a DLC available to the running game.
type GameAddon struct {
	Source  *content.Source
	FS      fs.FS
	HasData bool // HasData is false for license-only DLC, which has nothing to mount.
}

var (
	// GameFS serves the game's files (Image0/..., Sc0/...) when they do not
	// come straight from GameDirectory (a streamed package or an update overlay).
	GameFS fs.FS

	// GamePatch is the update applied to the game, if any.
	GamePatch *content.Source

	// GameAddons lists the game's DLC.
	GameAddons []GameAddon
)

// openGamePackage opens a .pkg to run in place; GameDirectory becomes the
// package path, under which game file paths resolve into the package.
func openGamePackage(pkgPath string) error {
	pkgPath, err := filepath.Abs(pkgPath)
	if err != nil {
		return err
	}
	source, err := content.Read(pkgPath)
	if err != nil {
		return err
	}
	if !filepath.IsLocal(source.TitleId) || strings.ContainsAny(source.TitleId, `/\`) {
		return errors.New("unsafe title ID " + source.TitleId)
	}
	fsys, _, err := source.Open()
	if err != nil {
		return err
	}

	// Name the game by title ID (like an extraction), so both share saves and caches.
	GameFS = fsys
	GameDirectory, GameName = pkgPath, source.TitleId

	return nil
}

// attachGameContent finds the game's newest update and its DLC in the
// library (the add-ons folder and next to the game) and opens them.
func attachGameContent(gamePath string) error {
	sfoData, err := ReadGameFile(filepath.Join(GameDirectory, "Sc0", "param.sfo"))
	if err != nil {
		return nil // Dumps without Sc0 have no title ID to match content by.
	}
	sfo, err := pkg.ParseParamSfo(sfoData)
	if err != nil {
		return err
	}

	titleId := sfo.Strings["TITLE_ID"]
	library := content.Scan(contentDirs(gamePath)...)
	if patch := library.Patch(titleId); patch != nil {
		if err = applyPatch(patch); err != nil {
			return fmt.Errorf("apply update %s: %w", filepath.Base(patch.Path), err)
		}
	}
	for _, source := range library.Addcont(titleId) {
		addon, err := openAddon(source)
		if err != nil {
			fmt.Printf("Skipping DLC %s: %v\n", filepath.Base(source.Path), err)
			continue
		}
		GameAddons = append(GameAddons, addon)
	}
	fmt.Printf("Found %d DLC for %s.\n", len(GameAddons), titleId)

	return nil
}

// contentDirs lists where updates and DLC are looked for.
func contentDirs(gamePath string) []string {
	var dirs []string
	if GlobalConfig != nil {
		dirs = append(dirs, GlobalConfig.LibraryDirectories...)
	}
	dirs = append(dirs, GetAddonsDir(), filepath.Dir(gamePath))
	for i, dir := range dirs {
		if abs, err := filepath.Abs(dir); err == nil {
			dirs[i] = abs
		}
	}
	slices.Sort(dirs)

	return slices.Compact(dirs)
}

// applyPatch layers an update over the game's files.
func applyPatch(patch *content.Source) error {
	patch, err := extractIfWanted(patch, patch.TitleId+"-UPDATE")
	if err != nil {
		return err
	}
	patchFS, _, err := patch.Open()
	if err != nil {
		return err
	}
	base := content.Layer{FS: GameFS, ImageDir: "Image0", SfoDir: "Sc0"}
	if GameFS == nil {
		base.FS = os.DirFS(GameDirectory)
	}
	GameFS = content.NewGameFS(content.LayerOf(patch, patchFS), base)
	GamePatch = patch
	fmt.Printf("Applied update %s (version %s).\n", filepath.Base(patch.Path), patch.Version)

	return nil
}

// openAddon opens one DLC, extracting its package first in extract mode.
func openAddon(source *content.Source) (GameAddon, error) {
	label := source.EntitlementLabel()
	if label == "" || !filepath.IsLocal(label) || strings.ContainsAny(label, `/\`) {
		return GameAddon{}, errors.New("malformed content ID " + source.ContentId)
	}
	source, err := extractIfWanted(source, source.TitleId+"-"+label)
	if err != nil {
		return GameAddon{}, err
	}
	fsys, _, err := source.Open()
	if err != nil {
		return GameAddon{}, err
	}

	return GameAddon{Source: source, FS: fsys, HasData: source.HasImageData(fsys)}, nil
}

// extractIfWanted extracts a package next to itself as dirName in extract
// mode and returns the extracted folder; other sources are returned as is.
func extractIfWanted(source *content.Source, dirName string) (*content.Source, error) {
	if !source.IsPackage || GlobalConfig.GetPackageMode() != PackageModeExtract {
		return source, nil
	}
	dir := filepath.Join(filepath.Dir(source.Path), dirName)
	if err := pkg.InstallTo(source.Path, dir, extractProgress(source.Path)); err != nil {
		return nil, err
	}

	return content.Read(dir)
}

// gameFSPath returns the slash-separated GameFS path for a host-style path
// under GameDirectory, when the game's files come from GameFS.
func gameFSPath(path string) (string, bool) {
	if GameFS == nil {
		return "", false
	}
	rel, err := filepath.Rel(GameDirectory, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}

	return filepath.ToSlash(rel), true
}

// StatGameFile stats a host path, looking in GameFS for paths under GameDirectory.
func StatGameFile(path string) (fs.FileInfo, error) {
	if rel, ok := gameFSPath(path); ok {
		return fs.Stat(GameFS, rel)
	}

	return os.Stat(path)
}

// ReadGameFile reads a host path, looking in GameFS for paths under GameDirectory.
func ReadGameFile(path string) ([]byte, error) {
	if rel, ok := gameFSPath(path); ok {
		return fs.ReadFile(GameFS, rel)
	}

	return os.ReadFile(path)
}

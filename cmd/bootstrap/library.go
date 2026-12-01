package bootstrap

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/LamkasDev/sharkie/cmd/lib_structs/psf"
	"github.com/LamkasDev/sharkie/cmd/pkg"
)

type GameInfo struct {
	Path     string
	Title    string
	TitleId  string
	IconPath *string
}

// GetLibraryGames scans a list of directories and returns a list of games.
// Packages (.pkg) are listed until they are extracted on first launch.
func GetLibraryGames(libraryDirs []string) ([]GameInfo, error) {
	var games []GameInfo
	for _, libraryDir := range libraryDirs {
		entries, err := os.ReadDir(libraryDir)
		if err != nil {
			continue
		}
		var pkgPaths []string
		for _, entry := range entries {
			entryPath := filepath.Join(libraryDir, entry.Name())
			if !entry.IsDir() {
				if pkg.IsPkgPath(entry.Name()) {
					pkgPaths = append(pkgPaths, entryPath)
				}
				continue
			}
			paramSfoPath := filepath.Join(entryPath, "Sc0", "param.sfo")
			if _, err = os.Stat(paramSfoPath); err != nil {
				continue
			}
			psfData, err := psf.NewPsfFromPath(paramSfoPath)
			if err != nil {
				fmt.Printf("failed to read %s: %v\n", paramSfoPath, err)
				continue
			}
			gameInfo := GameInfo{
				Path: entryPath,
			}
			gameInfo.Title, _ = psfData.MapStrings["TITLE"]
			gameInfo.TitleId, _ = psfData.MapStrings["TITLE_ID"]
			iconPath := filepath.Join(entryPath, "Sc0", "icon0.png")
			if _, err := os.Stat(iconPath); err == nil {
				gameInfo.IconPath = &iconPath
			}
			games = append(games, gameInfo)
		}
		for _, pkgPath := range pkgPaths {
			gameInfo, err := getPkgGameInfo(pkgPath)
			if err != nil {
				fmt.Printf("failed to read %s: %v\n", pkgPath, err)
				continue
			}
			if slices.ContainsFunc(games, func(g GameInfo) bool { return g.TitleId == gameInfo.TitleId }) {
				continue // Already extracted.
			}
			games = append(games, gameInfo)
		}
	}

	return games, nil
}

func getPkgGameInfo(pkgPath string) (GameInfo, error) {
	p, err := pkg.Open(pkgPath)
	if err != nil {
		return GameInfo{}, err
	}
	defer p.Close()
	data, err := p.ReadParamSfo()
	if err != nil {
		return GameInfo{}, err
	}
	psfData, err := psf.NewPsfFromData(data)
	if err != nil {
		return GameInfo{}, err
	}
	gameInfo := GameInfo{Path: pkgPath}
	gameInfo.Title, _ = psfData.MapStrings["TITLE"]
	gameInfo.TitleId, _ = psfData.MapStrings["TITLE_ID"]

	return gameInfo, nil
}

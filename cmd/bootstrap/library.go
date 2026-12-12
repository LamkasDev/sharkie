package bootstrap

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"

	"github.com/LamkasDev/sharkie/cmd/config"
	"github.com/LamkasDev/sharkie/cmd/content"
)

type GameInfo struct {
	Path     string
	Title    string
	TitleId  string
	IconPath *string
	IconData []byte

	Version       string
	UpdateVersion string
	AddonCount    int
}

// GetLibraryGames scans a list of directories and returns a list of games
// with the updates and DLC found for each. Packages (.pkg) are listed unless
// a folder with the same title ID is.
func GetLibraryGames(libraryDirs []string) ([]GameInfo, error) {
	library := content.Scan(slices.Concat(libraryDirs, []string{config.GetAddonsDir()})...)
	for _, scanError := range library.Errors {
		fmt.Printf("failed to read %s\n", scanError)
	}

	var games []GameInfo
	for _, game := range library.Games() {
		gameInfo := GameInfo{
			Path:       game.Path,
			Title:      game.Title,
			TitleId:    game.TitleId,
			Version:    game.Version,
			AddonCount: len(library.Addcont(game.TitleId)),
		}
		if patch := library.Patch(game.TitleId); patch != nil {
			gameInfo.UpdateVersion = patch.Version
		}
		loadGameIcon(game, &gameInfo)
		games = append(games, gameInfo)
	}

	return games, nil
}

// loadGameIcon points a folder game at its icon file or reads a package's icon.
func loadGameIcon(game *content.Source, gameInfo *GameInfo) {
	if !game.IsPackage {
		iconPath := filepath.Join(game.Path, game.SfoDir, "icon0.png")
		gameInfo.IconPath = &iconPath
		return
	}
	fsys, closePackage, err := game.Open()
	if err != nil {
		return
	}
	defer closePackage()
	gameInfo.IconData, _ = fs.ReadFile(fsys, game.SfoDir+"/icon0.png")
}

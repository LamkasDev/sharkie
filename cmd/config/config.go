package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/LamkasDev/sharkie-pkg/cmd/pkg"
	gap "github.com/muesli/go-app-paths"
)

type Config struct {
	LibraryDirectories []string       `json:"library_directories"`
	SyncGuestFlips     bool           `json:"sync_guest_flips"`
	NetworkEnabled     bool           `json:"network_enabled"`
	PackageMode        string         `json:"package_mode"` // PackageModeStream or PackageModeExtract
	Players            []PlayerConfig `json:"players"`

	// InputMode is the old single-player input setting, read only to migrate it into Players.
	InputMode string `json:"input_mode,omitempty"`
}

const (
	// PackageModeStream runs a .pkg in place, decrypting files as the game reads them.
	PackageModeStream = "stream"
	// PackageModeExtract extracts a .pkg into the library on first launch.
	PackageModeExtract = "extract"
)

// GetPackageMode returns how .pkg files are launched, defaulting to streaming.
func (c *Config) GetPackageMode() string {
	if c != nil && c.PackageMode == PackageModeExtract {
		return PackageModeExtract
	}

	return PackageModeStream
}

func NewDefaultConfig() (*Config, error) {
	dataDir, err := AppScope.DataPath("library")
	if err != nil {
		return nil, err
	}

	return &Config{
		LibraryDirectories: []string{dataDir},
		NetworkEnabled:     true,
		PackageMode:        PackageModeStream,
		Players:            NewDefaultPlayers(),
	}, nil
}

var (
	AppScope      *gap.Scope
	GlobalConfig  *Config
	GameName      string
	GameDirectory string
)

func init() {
	AppScope = gap.NewScope(gap.User, "sharkie")
	err := os.MkdirAll(GetLibDir(), 0755)
	if err != nil {
		panic(err)
	}
	err = os.MkdirAll(GetSavesDir(), 0755)
	if err != nil {
		panic(err)
	}
	err = os.MkdirAll(GetAddonsDir(), 0755)
	if err != nil {
		panic(err)
	}
	err = os.MkdirAll(GetDownloadDir(), 0755)
	if err != nil {
		panic(err)
	}
}

func LoadConfig() error {
	configPath, err := AppScope.ConfigPath("config.json")
	if err != nil {
		return err
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		GlobalConfig, err = NewDefaultConfig()
		if err != nil {
			return err
		}
		if err = SaveConfig(); err != nil {
			return err
		}
		return nil
	}

	GlobalConfig = &Config{}
	if err = json.Unmarshal(data, GlobalConfig); err != nil {
		return err
	}
	GlobalConfig.normalizePlayers()

	return nil
}

func SaveConfig() error {
	configPath, err := AppScope.ConfigPath("config.json")
	if err != nil {
		return err
	}

	data, err := json.MarshalIndent(GlobalConfig, "", "  ")
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(configPath), 0755); err != nil {
		return err
	}

	return os.WriteFile(configPath, data, 0644)
}

func GetGameCacheDir() string {
	cachePath, _ := AppScope.CacheDir()
	return filepath.Join(cachePath, GameName)
}

func GetGameSavesDir() string {
	return filepath.Join(GetSavesDir(), GameName)
}

func GetGameSaveDir(dirName string) string {
	return filepath.Join(GetGameSavesDir(), dirName)
}

func GetGameAddonsDir() string {
	return filepath.Join(GetAddonsDir(), GameName)
}

func GetGameDownloadDir() string {
	return filepath.Join(GetDownloadDir(), GameName)
}

func GetLibDir() string {
	libPath, _ := AppScope.DataPath("lib")
	return libPath
}

func GetSavesDir() string {
	savesPath, _ := AppScope.DataPath("saves")
	return savesPath
}

func GetAddonsDir() string {
	addonsPath, _ := AppScope.DataPath("addons")
	return addonsPath
}

func GetDownloadDir() string {
	downloadPath, _ := AppScope.DataPath("download")
	return downloadPath
}

// ResolveGame resolves a game directory, a .pkg file (streamed, or extracted
// next to it on first launch, per PackageMode) or either of those by name
// inside a library directory, then attaches its update and DLC.
func ResolveGame(arg string) error {
	candidates := []string{arg}
	if GlobalConfig != nil {
		for _, libDir := range GlobalConfig.LibraryDirectories {
			candidates = append(candidates, filepath.Join(libDir, arg))
		}
	}
	for _, candidate := range candidates {
		found, err := resolveBaseGame(candidate)
		if err != nil {
			return err
		}
		if found {
			return attachGameContent(candidate)
		}
	}

	return fmt.Errorf("could not resolve game: %s (checked direct path and library directories)", arg)
}

// resolveBaseGame sets up the game at path if it is a game directory or package.
func resolveBaseGame(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, nil
	}
	switch {
	case info.IsDir():
		if !isGameDirectory(path) {
			return false, nil
		}
		GameDirectory = path
		GameName = filepath.Base(path)
	case !pkg.IsPkgPath(path):
		return false, nil
	case GlobalConfig.GetPackageMode() == PackageModeStream:
		return true, openGamePackage(path)
	default:
		gameDir, err := InstallPkg(path)
		if err != nil {
			return false, err
		}
		GameDirectory = gameDir
		GameName = filepath.Base(gameDir)
	}

	return true, nil
}

func isGameDirectory(dir string) bool {
	for _, eboot := range []string{"eboot.bin", "eboot.elf"} {
		if _, err := os.Stat(filepath.Join(dir, "Image0", eboot)); err == nil {
			return true
		}
	}

	return false
}

// InstallPkg extracts a .pkg next to itself (once), printing progress and returns the game directory.
func InstallPkg(pkgPath string) (string, error) {
	gameDir, err := pkg.Install(pkgPath, filepath.Dir(pkgPath), extractProgress(pkgPath))
	if err != nil {
		return "", fmt.Errorf("install %s: %w", filepath.Base(pkgPath), err)
	}

	return gameDir, nil
}

// extractProgress prints a package's extraction progress in 10% steps.
func extractProgress(pkgPath string) pkg.Progress {
	lastPercent := int64(-1)

	return func(done, total int64, _ string) {
		if total <= 0 {
			return
		}
		if percent := done * 100 / total; percent/10 != lastPercent/10 {
			lastPercent = percent
			fmt.Printf("Extracting %s... %d%%\n", filepath.Base(pkgPath), percent)
		}
	}
}

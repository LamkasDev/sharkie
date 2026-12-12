package content

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

// TestGameFS checks an update layered over a game in both folder layouts.
func TestGameFS(t *testing.T) {
	base := fstest.MapFS{
		"Image0/eboot.bin":        {Data: []byte("base eboot")},
		"Image0/Media/level0":     {Data: []byte("level")},
		"Image0/sce_sys/keystone": {Data: []byte("key")},
		"Sc0/param.sfo":           {Data: []byte("base sfo")},
		"Sc0/icon0.png":           {Data: []byte("icon")},
	}
	patch := fstest.MapFS{
		"eboot.bin":         {Data: []byte("patched eboot")},
		"Media/level1":      {Data: []byte("new level")},
		"sce_sys/param.sfo": {Data: []byte("patch sfo")},
	}
	game := NewGameFS(Layer{FS: patch, ImageDir: ".", SfoDir: "sce_sys"}, Layer{FS: base, ImageDir: "Image0", SfoDir: "Sc0"})

	for name, want := range map[string]string{
		"Image0/eboot.bin":    "patched eboot",
		"Image0/Media/level0": "level",
		"Image0/Media/level1": "new level",
		"Sc0/param.sfo":       "patch sfo",
		"Sc0/icon0.png":       "icon",
	} {
		if data, err := fs.ReadFile(game, name); err != nil || string(data) != want {
			t.Errorf("%s = %q, %v; want %q", name, data, err, want)
		}
	}
	if err := fstest.TestFS(game, "Image0/eboot.bin", "Image0/Media/level0", "Image0/Media/level1", "Sc0/param.sfo", "Sc0/icon0.png"); err != nil {
		t.Fatal(err)
	}
}

// TestCompareVersions checks numeric ordering of APP_VER strings.
func TestCompareVersions(t *testing.T) {
	if compareVersions("01.10", "01.09") <= 0 || compareVersions("1.0", "01.00") != 0 || compareVersions("02.00", "10.00") >= 0 {
		t.Fatal("bad version ordering")
	}
}

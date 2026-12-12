package fs

import (
	"io"
	"testing"
	"testing/fstest"
)

// TestMountImage checks lookups, reads, listings and write refusal on an image mount.
func TestMountImage(t *testing.T) {
	image := fstest.MapFS{
		"Image0/eboot.bin":               {Data: []byte("eboot")},
		"Image0/Media/sharedassets0.res": {Data: []byte("0123456789")},
	}
	fsys := NewFS()
	if err := fsys.MountImage("app0", image, "Image0", "/games/x.pkg/Image0"); err != nil {
		t.Fatal(err)
	}

	// Case-insensitive lookup and an offset read through the cached reader.
	node, err := fsys.GetOrCreateNode("app0/media/SharedAssets0.res", false, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 4)
	if n, err := node.ReadAt(buf, 6); n != 4 || string(buf) != "6789" {
		t.Fatalf("ReadAt = %d %q %v", n, buf[:n], err)
	}
	if n, err := node.ReadAt(buf, 8); n != 2 || err != io.EOF {
		t.Fatalf("short ReadAt = %d %v", n, err)
	}
	if node.GetSize() != 10 {
		t.Fatalf("size = %d", node.GetSize())
	}

	// Listing, host alias and read-only behaviour.
	root, err := fsys.resolveDir("app0")
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := root.ReadDir(); err != nil || len(entries) != 2 {
		t.Fatalf("ReadDir = %d entries, %v", len(entries), err)
	}
	if hostPath, err := fsys.GetHostPath("app0/eboot.bin"); err != nil || hostPath != "/games/x.pkg/Image0/eboot.bin" {
		t.Fatalf("GetHostPath = %q %v", hostPath, err)
	}
	if _, err := node.WriteAt([]byte("x"), 0); err == nil {
		t.Fatal("write to image succeeded")
	}
	if _, err := fsys.GetOrCreateNode("app0/new.txt", true, false, 0o644); err == nil {
		t.Fatal("create in image succeeded")
	}
	if _, err := fsys.GetOrCreateNode("app0/missing", false, false, 0); err == nil {
		t.Fatal("missing file found")
	}
}

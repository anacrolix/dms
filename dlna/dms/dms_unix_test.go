//go:build linux || darwin
// +build linux darwin

package dms

import (
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIsHiddenPath(t *testing.T) {
	data := map[string]bool{
		"some/path":         false,
		"some/foo.bar":      false,
		"some/path/.hidden": true,
		"some/.hidden/path": true,
		".hidden/path":      true,
	}
	for path, expected := range data {
		if actual, err := isHiddenPath(nil, path); err != nil {
			t.Errorf("isHiddenPath(nil, %v) returned unexpected error: %s", path, err)
		} else if expected != actual {
			t.Errorf("isHiddenPath(nil, %v), expected %v, got %v", path, expected, actual)
		}
	}
}

func TestReadDirFollowsSymlinkToRegularFile(t *testing.T) {
	dir := t.TempDir()
	targetPath := filepath.Join(dir, "target.mp3")
	if err := os.WriteFile(targetPath, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(dir, "link.mp3")
	if err := os.Symlink(targetPath, linkPath); err != nil {
		t.Fatal(err)
	}

	files, err := (&object{Path: "."}).readDir(os.DirFS(dir))
	if err != nil {
		t.Fatal(err)
	}
	var linkInfo fs.FileInfo
	for _, fi := range files {
		if fi.Name() == "link.mp3" {
			linkInfo = fi
			break
		}
	}
	if linkInfo == nil {
		t.Fatal("missing symlink entry")
	}
	if !linkInfo.Mode().IsRegular() {
		t.Fatalf("expected symlink to resolve as regular file, mode=%v", linkInfo.Mode())
	}
}

func newSymlinkTestCDS(root string) *contentDirectoryService {
	return &contentDirectoryService{Server: &Server{
		FS:             os.DirFS(root),
		RootObjectPath: "./",
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}
}

// A symlinked directory in the root, as in the FAQ's "serve multiple
// directories" setup, is browsable (#191).
func TestSymlinkedDirectoryIsListed(t *testing.T) {
	media := t.TempDir()
	if err := os.WriteFile(filepath.Join(media, "song.ogg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := os.Symlink(media, filepath.Join(root, "music")); err != nil {
		t.Fatal(err)
	}
	cds := newSymlinkTestCDS(root)
	if got := cds.objectChildCount(object{Path: ".", RootObjectPath: "./"}); got != 1 {
		t.Fatalf("root child count = %d, want 1", got)
	}
	if got := cds.objectChildCount(object{Path: "music", RootObjectPath: "./"}); got != 1 {
		t.Fatalf("music child count = %d, want 1", got)
	}
}

// Symlinks back to an ancestor directory don't make the search for playable
// items loop. With two such links and no media the search was exponential.
func TestSymlinkLoopsTerminate(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a")
	if err := os.Mkdir(a, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"x", "y", "z"} {
		if err := os.Symlink(a, filepath.Join(a, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(root, filepath.Join(a, "up")); err != nil {
		t.Fatal(err)
	}
	cds := newSymlinkTestCDS(root)
	done := make(chan int, 1)
	go func() {
		done <- cds.objectChildCount(object{Path: ".", RootObjectPath: "./"})
	}()
	select {
	case got := <-done:
		if got != 0 {
			t.Fatalf("root child count = %d, want 0", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("search for playable items didn't terminate")
	}
	// Media found through a loop is still found.
	if err := os.WriteFile(filepath.Join(a, "song.ogg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := cds.objectChildCount(object{Path: "a/x", RootObjectPath: "./"}); got != 5 {
		t.Fatalf("a/x child count = %d, want 5", got)
	}
}

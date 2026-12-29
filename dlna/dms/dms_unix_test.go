//go:build linux || darwin
// +build linux darwin

package dms

import (
	"fmt"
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

// openCountingFS counts the calls that reach the file system (fs.Stat and
// fs.ReadDir fall back to Open).
type openCountingFS struct {
	fs.FS
	opens *int
}

func (c openCountingFS) Open(name string) (fs.File, error) {
	*c.opens++
	return c.FS.Open(name)
}

// The search for a playable item doesn't stat each regular file in a folder: the
// listing has its type. A broken symlink is skipped.
func TestSearchForPlayableItemsSkipsStats(t *testing.T) {
	root := t.TempDir()
	album := filepath.Join(root, "album")
	if err := os.Mkdir(album, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if err := os.WriteFile(filepath.Join(album, fmt.Sprintf("notes%02d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "nowhere"), filepath.Join(album, "broken.flac")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(album, "song.flac"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	opens := 0
	cds := newSymlinkTestCDS(root)
	cds.FS = openCountingFS{cds.FS, &opens}
	fi, err := fs.Stat(cds.FS, "album")
	if err != nil {
		t.Fatal(err)
	}
	opens = 0
	found, err := cds.objectHasChildren(object{Path: "album", RootObjectPath: "./"}, fi)
	if err != nil || !found {
		t.Fatalf("found %v, err %v; want a playable item", found, err)
	}
	// The listing, and a stat of the broken symlink.
	if opens > 2 {
		t.Errorf("%d file system calls for a folder of 22 entries, want at most 2", opens)
	}
}

package dms

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestFoldersFS(t *testing.T) {
	dir := t.TempDir()
	music := filepath.Join(dir, "music")
	videos := filepath.Join(dir, "a", "videos")
	for _, p := range []string{filepath.Join(music, "song.ogg"), filepath.Join(videos, "b", "clip.mp4")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r, err := newFoldersFS([]string{music, videos})
	if err != nil {
		t.Fatal(err)
	}
	if err := fstest.TestFS(r, "music/song.ogg", "videos/b/clip.mp4"); err != nil {
		t.Fatal(err)
	}
	p, err := r.realPath("videos/b/clip.mp4")
	if err != nil || p != filepath.Join(videos, "b", "clip.mp4") {
		t.Errorf("expected the file in %q but got %q, %v", videos, p, err)
	}
	if _, err := newFoldersFS([]string{music, filepath.Join(dir, "b", "music")}); err == nil {
		t.Error("expected an error for two folders named music")
	}
}

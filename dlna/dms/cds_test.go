package dms

import (
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anacrolix/dms/upnpav"
	"github.com/anacrolix/ffprobe"
)

func TestEscapeObjectID(t *testing.T) {
	o := object{
		Path: "/some/file",
	}
	id := o.ID()
	if strings.ContainsAny(id, "/") {
		t.Skip("may not work with some players: object IDs contain '/'")
	}
}

func TestRootObjectID(t *testing.T) {
	if (object{Path: "/"}).ID() != "0" {
		t.FailNow()
	}
}

func TestRootParentObjectID(t *testing.T) {
	if (object{Path: "./"}).ParentID() != "-1" {
		t.FailNow()
	}
}

type mapCache map[interface{}]interface{}

func (c mapCache) Set(key, value interface{}) { c[key] = value }

func (c mapCache) Get(key interface{}) (interface{}, bool) {
	value, ok := c[key]
	return value, ok
}

// The probed resolution reaches the item's resource (it was lost to a shadowed
// variable).
func TestVideoItemHasProbedResolution(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "clip.mp4"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cds := &contentDirectoryService{Server: &Server{
		FS:             os.DirFS(dir),
		RootObjectPath: ".",
		NoTranscode:    true,
		FFProbeCache:   mapCache{},
		Logger:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}}
	fi, err := fs.Stat(cds.FS, "clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	cds.FFProbeCache.Set(ffmpegInfoCacheKey{"clip.mp4", fi.ModTime().UnixNano()}, &ffprobe.Info{
		Format: map[string]interface{}{},
		Streams: []map[string]interface{}{
			{"codec_type": "audio"},
			{"codec_type": "video", "width": 1920.0, "height": 1080.0},
		},
	})
	obj, err := cds.cdsObjectToUpnpavObject(object{"clip.mp4", "."}, fi, "dms.test", "")
	if err != nil {
		t.Fatal(err)
	}
	item, ok := obj.(upnpav.Item)
	if !ok {
		t.Fatalf("expected an item, got %T", obj)
	}
	if got := item.Res[0].Resolution; got != "1920x1080" {
		t.Errorf("resolution %q, want 1920x1080", got)
	}
}

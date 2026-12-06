package dms

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// foldersFS serves several folders side by side. It maps their names to
// their parents.
type foldersFS map[string]string

func newFoldersFS(paths []string) (foldersFS, error) {
	r := make(foldersFS)
	for _, p := range paths {
		p = filepath.Clean(p)
		name := filepath.Base(p)
		if !fs.ValidPath(name) || name == "." || strings.ContainsRune(name, filepath.Separator) {
			return nil, fmt.Errorf("no name for %q", p)
		}
		if other, ok := r[name]; ok {
			return nil, fmt.Errorf("%q and %q have the same name", filepath.Join(other, name), p)
		}
		r[name] = filepath.Dir(p)
	}
	return r, nil
}

func (r foldersFS) parent(name string) (string, error) {
	if !fs.ValidPath(name) {
		return "", fs.ErrInvalid
	}
	parent, ok := r[strings.SplitN(name, "/", 2)[0]]
	if !ok {
		return "", fs.ErrNotExist
	}
	return parent, nil
}

func (r foldersFS) realPath(name string) (string, error) {
	parent, err := r.parent(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.FromSlash(name)), nil
}

func (r foldersFS) Open(name string) (fs.File, error) {
	if name == "." {
		d := &virtualRoot{}
		for name := range r {
			if fi, err := fs.Stat(r, name); err == nil {
				d.entries = append(d.entries, fs.FileInfoToDirEntry(fi))
			}
		}
		return d, nil
	}
	parent, err := r.parent(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	return os.DirFS(parent).Open(name)
}

// virtualRoot is the top level, which isn't a folder on the disk.
type virtualRoot struct {
	entries []fs.DirEntry
}

func (d *virtualRoot) ReadDir(n int) ([]fs.DirEntry, error) {
	if n <= 0 {
		ret := d.entries
		d.entries = nil
		return ret, nil
	}
	if len(d.entries) == 0 {
		return nil, io.EOF
	}
	n = min(n, len(d.entries))
	ret := d.entries[:n]
	d.entries = d.entries[n:]
	return ret, nil
}

func (d *virtualRoot) Stat() (fs.FileInfo, error) {
	return virtualRootInfo{}, nil
}

func (d *virtualRoot) Close() error {
	return nil
}

func (d *virtualRoot) Read([]byte) (int, error) {
	return 0, &fs.PathError{Op: "read", Path: ".", Err: errors.New("is a directory")}
}

type virtualRootInfo struct{}

func (virtualRootInfo) Name() string {
	return "."
}

func (virtualRootInfo) Size() int64 {
	return 0
}

func (virtualRootInfo) Mode() fs.FileMode {
	return fs.ModeDir | 0o555
}

func (virtualRootInfo) ModTime() time.Time {
	return time.Time{}
}

func (virtualRootInfo) IsDir() bool {
	return true
}

func (virtualRootInfo) Sys() any {
	return nil
}

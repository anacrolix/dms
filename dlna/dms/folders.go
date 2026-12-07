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
// them.
type foldersFS map[string]string

func newFoldersFS(folders map[string]string) (foldersFS, error) {
	r := make(foldersFS)
	for dir, name := range folders {
		dir = filepath.Clean(dir)
		if name == "" {
			name = filepath.Base(dir)
		}
		if !fs.ValidPath(name) || name == "." || strings.Contains(name, "/") || strings.ContainsRune(name, filepath.Separator) {
			return nil, fmt.Errorf("no name for %q", dir)
		}
		if other, ok := r[name]; ok {
			return nil, fmt.Errorf("%q and %q have the same name", other, dir)
		}
		r[name] = dir
	}
	return r, nil
}

func (r foldersFS) split(name string) (dir, rest string, err error) {
	if !fs.ValidPath(name) {
		return "", "", fs.ErrInvalid
	}
	top, rest, _ := strings.Cut(name, "/")
	dir, ok := r[top]
	if !ok {
		return "", "", fs.ErrNotExist
	}
	if rest == "" {
		rest = "."
	}
	return dir, rest, nil
}

func (r foldersFS) realPath(name string) (string, error) {
	dir, rest, err := r.split(name)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.FromSlash(rest)), nil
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
	dir, rest, err := r.split(name)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: err}
	}
	f, err := os.DirFS(dir).Open(rest)
	if err != nil {
		// The error names the path in r, not in the folder.
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			pathErr.Path = name
		}
		return nil, err
	}
	if rest != "." {
		return f, nil
	}
	return namedDir{f.(fs.ReadDirFile), name}, nil
}

// namedDir gives a top level folder its name in r.
type namedDir struct {
	fs.ReadDirFile
	name string
}

func (d namedDir) Stat() (fs.FileInfo, error) {
	fi, err := d.ReadDirFile.Stat()
	if err != nil {
		return nil, err
	}
	return namedInfo{fi, d.name}, nil
}

type namedInfo struct {
	fs.FileInfo
	name string
}

func (i namedInfo) Name() string {
	return i.name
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

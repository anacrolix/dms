package dms

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/anacrolix/ffprobe"
)

func TestSafeFilePath(t *testing.T) {
	cases := []struct{ given, expected string }{
		{"", "."},
		{"/", "."},
		{"..", "."},
		{"..//", "."},
		{"./", "."},
		{"/precious", "precious"},
		{"///precious", "precious"},
		{"../etc/passwd", "etc/passwd"},
		{"../../../../etc/passwd", "etc/passwd"},
		{"/../etc/passwd", "etc/passwd"},
		{"a/../../b", "b"},
		{"./world", "world"},
		{"a/b/../c.mp4", "a/c.mp4"},
	}
	if runtime.GOOS == "windows" {
		cases = append(cases, []struct{ given, expected string }{
			{`..\windows`, "windows"},
			{`\..\..\windows\win.ini`, "windows/win.ini"},
		}...)
	}
	for _, c := range cases {
		a := safeFilePath(c.given)
		if a != c.expected {
			t.Errorf("expected %q from %q but got %q", c.expected, c.given, a)
		}
		if !fs.ValidPath(a) {
			t.Errorf("safeFilePath(%q) = %q is not a valid fs.FS path", c.given, a)
		}
	}
}

// Transcode requests must not reach files outside the media root, since the
// transcoder reads the real filesystem rather than Server.FS.
func TestTranscodePathTraversal(t *testing.T) {
	// The same file name exists inside and outside the media root, so a request
	// that escapes would find something to transcode.
	dir := t.TempDir()
	root := filepath.Join(dir, "media")
	for _, p := range []string{filepath.Join(dir, "secret.mp4"), filepath.Join(root, "secret.mp4")} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var gotPath string
	transcodes["test-capture"] = transcodeSpec{
		mimeType: "video/mpeg",
		Transcode: func(path string, start, length time.Duration, stderr io.Writer) (io.ReadCloser, error) {
			gotPath = path
			return io.NopCloser(strings.NewReader("")), nil
		},
	}
	defer delete(transcodes, "test-capture")
	srv := &Server{
		FS:           os.DirFS(root),
		rootPath:     root,
		FFProbeCache: probedFFProbeCache{},
	}
	mux := http.NewServeMux()
	srv.initMux(mux)
	inRoot := filepath.Join(root, "secret.mp4")
	for _, c := range []struct {
		given    string
		expected string // "" means the transcoder must not run
	}{
		{"secret.mp4", inRoot},
		{"../secret.mp4", inRoot},
		{"/../secret.mp4", inRoot},
		{"a/../../secret.mp4", inRoot},
		{"../../../../etc/passwd", ""},
		{"/../../etc/passwd", ""},
		{"missing.mp4", ""},
		{".", ""},
	} {
		gotPath = ""
		req := httptest.NewRequest("GET", resPath+"?transcode=test-capture&path="+url.QueryEscape(c.given), nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if gotPath != c.expected {
			t.Errorf("path %q: transcoder got %q, expected %q", c.given, gotPath, c.expected)
		}
		if c.expected == "" && rec.Code != http.StatusNotFound {
			t.Errorf("path %q: status %d, expected %d", c.given, rec.Code, http.StatusNotFound)
		}
	}
}

// probedFFProbeCache reports every file as already probed, so tests don't run
// ffprobe.
type probedFFProbeCache struct{}

func (probedFFProbeCache) Set(interface{}, interface{}) {}

func (probedFFProbeCache) Get(interface{}) (interface{}, bool) {
	return (*ffprobe.Info)(nil), true
}

func TestRequest(t *testing.T) {
	resp, err := http.NewRequest("NOTIFY", "/", nil)
	if err != nil {
		t.Fatal(err)
	}
	buf := bytes.NewBuffer(nil)
	resp.Write(buf)
	t.Logf("%q", buf.String())
}

func TestResponse(t *testing.T) {
	var resp http.Response
	resp.StatusCode = http.StatusOK
	resp.Header = make(http.Header)
	resp.Header["SID"] = []string{"uuid:1337"}
	var buf bytes.Buffer
	resp.Write(&buf)
	t.Logf("%q", buf.String())
}

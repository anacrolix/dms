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
	root := t.TempDir()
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
		FFProbeCache: dummyFFProbeCache{},
	}
	mux := http.NewServeMux()
	srv.initMux(mux)
	for _, given := range []string{
		"../secret.mp4",
		"../../../../etc/passwd",
		"/../../etc/passwd",
		"a/../../../etc/passwd",
	} {
		gotPath = ""
		req := httptest.NewRequest("GET", resPath+"?transcode=test-capture&path="+url.QueryEscape(given), nil)
		mux.ServeHTTP(httptest.NewRecorder(), req)
		if gotPath == "" {
			continue
		}
		rel, err := filepath.Rel(root, gotPath)
		if err != nil || !filepath.IsLocal(rel) {
			t.Errorf("path %q transcoded %q, outside root %q", given, gotPath, root)
		}
	}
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

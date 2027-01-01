package dms

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeRepresentation answers with its name and the chosen type, or as configured.
type fakeRepresentation struct {
	name   string
	types  []string
	notOk  bool
	err    error
	offers []fakeOffer
}

type fakeOffer struct {
	method, mimeType string
	item             RepresentationItem
}

func (f *fakeRepresentation) MimeTypes() []string { return f.types }

func (f *fakeRepresentation) Offer(r *http.Request, item RepresentationItem, mimeType string) ([]byte, bool, error) {
	f.offers = append(f.offers, fakeOffer{r.Method, mimeType, item})
	if f.err != nil || f.notOk {
		return nil, false, f.err
	}
	if r.Method == http.MethodHead {
		return nil, true, nil
	}
	return []byte(f.name + " " + mimeType + "\n"), true, nil
}

// representationServer serves a media root with song.mp3 and a directory.
func representationServer(t *testing.T, reps ...Representation) (*http.ServeMux, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "song.mp3"), []byte("media"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "album"), 0o755); err != nil {
		t.Fatal(err)
	}
	srv := &Server{
		FS:              os.DirFS(root),
		rootPath:        root,
		FFProbeCache:    probedFFProbeCache{},
		Representations: reps,
	}
	mux := http.NewServeMux()
	srv.initMux(mux)
	return mux, root
}

func requestRes(mux *http.ServeMux, method, path, accept string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, resPath+"?path="+path, nil)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestRepresentationOnlyWhenAskedFor(t *testing.T) {
	rep := &fakeRepresentation{name: "a", types: []string{"application/x-a"}}
	mux, _ := representationServer(t, rep)
	for _, accept := range []string{
		"",
		"*/*",
		"application/*",
		"audio/mpeg",
		"application/x-a;q=0",
		"application/x-ab",
	} {
		rec := requestRes(mux, "GET", "song.mp3", accept)
		if rec.Body.String() != "media" {
			t.Errorf("Accept %q: body %q, expected the media", accept, rec.Body.String())
		}
		if got := rec.Header().Get("Vary"); got != "Accept" {
			t.Errorf("Accept %q: Vary %q, expected Accept", accept, got)
		}
	}
	if len(rep.offers) != 0 {
		t.Errorf("Offer called %d times, expected never", len(rep.offers))
	}
}

func TestRepresentationServed(t *testing.T) {
	rep := &fakeRepresentation{name: "a", types: []string{"application/x-a"}}
	mux, root := representationServer(t, rep)
	rec := requestRes(mux, "GET", "../song.mp3", "application/x-a, audio/mpeg;q=0.5")
	if rec.Code != http.StatusOK || rec.Body.String() != "a application/x-a\n" {
		t.Fatalf("status %d, body %q", rec.Code, rec.Body.String())
	}
	for header, expected := range map[string]string{
		"Content-Type":   "application/x-a",
		"Content-Length": "18",
		"Cache-Control":  "no-store",
		"Vary":           "Accept",
	} {
		if got := rec.Header().Get(header); got != expected {
			t.Errorf("%s %q, expected %q", header, got, expected)
		}
	}
	if len(rep.offers) != 1 {
		t.Fatalf("Offer called %d times, expected once", len(rep.offers))
	}
	item := rep.offers[0].item
	if item.Path != "song.mp3" || item.RealPath != filepath.Join(root, "song.mp3") || !strings.HasPrefix(item.MimeType, "audio/") {
		t.Errorf("item %+v", item)
	}
}

func TestRepresentationHead(t *testing.T) {
	rep := &fakeRepresentation{name: "a", types: []string{"application/x-a"}}
	mux, _ := representationServer(t, rep)
	rec := requestRes(mux, "HEAD", "song.mp3", "application/x-a")
	if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "application/x-a" {
		t.Errorf("body %q, Content-Type %q", rec.Body.String(), rec.Header().Get("Content-Type"))
	}
	if len(rep.offers) != 1 || rep.offers[0].method != "HEAD" {
		t.Errorf("offers %+v, expected one HEAD", rep.offers)
	}
}

func TestRepresentationChoice(t *testing.T) {
	a := &fakeRepresentation{name: "a", types: []string{"application/x-a1", "application/x-a2"}}
	b := &fakeRepresentation{name: "b", types: []string{"application/x-b"}}
	mux, _ := representationServer(t, a, b)
	for _, c := range []struct{ accept, expected string }{
		// The highest quality wins.
		{"application/x-a1;q=0.5, application/x-b", "b application/x-b"},
		{"application/x-b;q=0.2, application/x-a2;q=0.3", "a application/x-a2"},
		// On a tie, the order of the representations and of their types.
		{"application/x-b, application/x-a2, application/x-a1", "a application/x-a1"},
		{"application/x-b, application/x-a2", "a application/x-a2"},
		// Accept can come in several header fields.
		{"application/x-a1;q=0.1\napplication/x-b;q=0.9", "b application/x-b"},
	} {
		req := httptest.NewRequest("GET", resPath+"?path=song.mp3", nil)
		for _, field := range strings.Split(c.accept, "\n") {
			req.Header.Add("Accept", field)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if got := strings.TrimSpace(rec.Body.String()); got != c.expected {
			t.Errorf("Accept %q: got %q, expected %q", c.accept, got, c.expected)
		}
	}
}

func TestRepresentationFallsBack(t *testing.T) {
	failing := &fakeRepresentation{name: "f", types: []string{"application/x-f"}, err: errors.New("broken")}
	notOk := &fakeRepresentation{name: "n", types: []string{"application/x-n"}, notOk: true}
	b := &fakeRepresentation{name: "b", types: []string{"application/x-b"}}
	mux, _ := representationServer(t, failing, notOk, b)
	// The best ones don't answer, so the next one does.
	rec := requestRes(mux, "GET", "song.mp3", "application/x-f, application/x-n, application/x-b;q=0.1")
	if got := rec.Body.String(); got != "b application/x-b\n" {
		t.Errorf("body %q, expected b's", got)
	}
	// None answers: the media.
	rec = requestRes(mux, "GET", "song.mp3", "application/x-f, application/x-n")
	if got := rec.Body.String(); got != "media" {
		t.Errorf("body %q, expected the media", got)
	}
}

func TestRepresentationOnlyForFilesInTheRoot(t *testing.T) {
	rep := &fakeRepresentation{name: "a", types: []string{"application/x-a"}}
	mux, _ := representationServer(t, rep)
	for _, path := range []string{"album", ".", "missing.mp3", "../../etc/passwd"} {
		rec := requestRes(mux, "GET", path, "application/x-a")
		if rec.Header().Get("Content-Type") == "application/x-a" {
			t.Errorf("path %q got the representation", path)
		}
	}
	if len(rep.offers) != 0 {
		t.Errorf("Offer called for %+v", rep.offers)
	}
}

func TestNoRepresentationsNoVary(t *testing.T) {
	mux, _ := representationServer(t)
	rec := requestRes(mux, "GET", "song.mp3", "application/x-a")
	if rec.Body.String() != "media" || rec.Header().Get("Vary") != "" {
		t.Errorf("body %q, Vary %q", rec.Body.String(), rec.Header().Get("Vary"))
	}
}

package dms

// Representations: an item offered in another form than its media file, chosen by
// content negotiation on the item's ordinary resource URL (/res). Control points
// pass on only the resources of an item whose MIME types they know, so a
// representation gets no resource of its own in the listing. Instead, a renderer
// that knows a representation names its MIME type in the Accept header of its
// request for the item, e.g.
//
//	Accept: application/x-example, audio/flac;q=0.5
//
// and gets the representation (Content-Type: application/x-example) instead of the
// media. Every other request gets the media as before.

import (
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

// A Representation offers items in another form than their media files, to
// renderers that ask for one of its MIME types. Examples: a stream URL that an
// external tool opens for the item, or a playlist.
type Representation interface {
	// MimeTypes lists the types the representation answers with, most preferred
	// first.
	MimeTypes() []string
	// Offer answers the request r for item as mimeType, one of MimeTypes, which
	// r's Accept header names explicitly. It returns the response body. With
	// ok false, the representation doesn't apply to the item (e.g. only to audio),
	// and dms tries the next one; if none answers, it serves the media. An error
	// is logged and treated the same way. For a HEAD request, Offer should only
	// decide, not start work; a body it returns gives the Content-Length.
	Offer(r *http.Request, item RepresentationItem, mimeType string) (body []byte, ok bool, err error)
}

// RepresentationItem is the item a renderer asks a Representation for.
type RepresentationItem struct {
	// Path is relative to the media root and slash-separated, as in Server.FS.
	Path string
	// RealPath is the item's path on the local filesystem, for external tools
	// that don't read through Server.FS.
	RealPath string
	// MimeType is the type of the item's media.
	MimeType string
}

// representationChoice is a Representation and one of its MIME types, with the
// quality the request's Accept header gives that type.
type representationChoice struct {
	rep      Representation
	mimeType string
	q        float64
}

// chooseRepresentations lists the choices the request accepts, best first: by
// quality, then in the order of reps and of their MimeTypes.
func chooseRepresentations(r *http.Request, reps []Representation) (ret []representationChoice) {
	for _, rep := range reps {
		for _, mt := range rep.MimeTypes() {
			if q := acceptQuality(r, mt); q > 0 {
				ret = append(ret, representationChoice{rep, mt, q})
			}
		}
	}
	sort.SliceStable(ret, func(i, j int) bool { return ret[i].q > ret[j].q })
	return
}

// acceptQuality is the q value the request's Accept header gives mimeType: 0 if
// the header doesn't name it explicitly. Wildcards don't count, so a renderer that
// accepts anything still gets the media.
func acceptQuality(r *http.Request, mimeType string) float64 {
	best := 0.0
	for _, field := range r.Header.Values("Accept") {
		for _, part := range strings.Split(field, ",") {
			mt, params, err := mime.ParseMediaType(strings.TrimSpace(part))
			if err != nil || !strings.EqualFold(mt, mimeType) {
				continue
			}
			q := 1.0
			if v, ok := params["q"]; ok {
				if q, err = strconv.ParseFloat(v, 64); err != nil {
					continue
				}
			}
			best = max(best, q)
		}
	}
	return best
}

// serveRepresentation answers the request for the media file at filePath with a
// representation, if the request asks for one and one applies, and reports
// whether it did.
func (server *Server) serveRepresentation(w http.ResponseWriter, r *http.Request, filePath string) bool {
	if len(server.Representations) == 0 {
		return false
	}
	// The response depends on Accept, whichever is served.
	w.Header().Add("Vary", "Accept")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	choices := chooseRepresentations(r, server.Representations)
	if len(choices) == 0 {
		return false
	}
	// Representations may run external tools on the real filesystem, so only
	// regular files under the media root qualify (as for transcodes).
	if fi, err := fs.Stat(server.FS, filePath); err != nil || !fi.Mode().IsRegular() {
		return false
	}
	mimeType, err := MimeTypeByPath(server.FS, filePath)
	if err != nil {
		return false
	}
	item := RepresentationItem{
		Path:     filePath,
		RealPath: server.realFilePath(filePath),
		MimeType: string(mimeType),
	}
	for _, c := range choices {
		body, ok, err := c.rep.Offer(r, item, c.mimeType)
		if err != nil {
			slog.Error("representation failed", "path", filePath, "type", c.mimeType, "err", err)
			continue
		}
		if !ok {
			continue
		}
		slog.Info("serving representation", "path", filePath, "type", c.mimeType, "method", r.Method, "remote", r.RemoteAddr)
		w.Header().Set("Content-Type", c.mimeType)
		// Representations are made per request; don't let caches answer the next.
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodGet || body != nil {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		}
		if r.Method == http.MethodGet {
			if _, err := w.Write(body); err != nil {
				slog.Info("error writing response", "error", err)
			}
		}
		return true
	}
	return false
}

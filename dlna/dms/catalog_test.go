package dms

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"log/slog"
)

func TestCatalogSubscription(t *testing.T) {
	srv := &Server{eventingLogger: slog.Default()}
	cds := contentDirectoryService{Server: srv}
	type event struct{ seq, sid, body string }
	events := make(chan event, 4)
	client := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil || r.Method != "NOTIFY" {
			t.Errorf("unexpected notification %s: %v", r.Method, err)
		}
		events <- event{r.Header.Get("SEQ"), r.Header.Get("SID"), string(data)}
	}))
	defer client.Close()
	request := func(method, sid, callback string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/evt/ContentDirectory", nil)
		r.RemoteAddr = "127.0.0.1:1234"
		if sid != "" {
			r.Header.Set("SID", sid)
		}
		if callback != "" {
			r.Header.Set("CALLBACK", "<"+callback+">")
			r.Header.Set("NT", "upnp:event")
		}
		w := httptest.NewRecorder()
		srv.contentDirectoryEventSubHandler(w, r)
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", method, w.Code, want)
		}
		if h := w.Header()["SID"]; len(h) > 0 {
			return h[0]
		}
		return ""
	}
	request("SUBSCRIBE", "", "http://192.0.2.1:9999", 412)
	sid := request("SUBSCRIBE", "", client.URL, 200)
	if sid == "" {
		t.Fatal("missing SID")
	}
	expect := func(seq int) {
		t.Helper()
		select {
		case e := <-events:
			if e.sid != sid || e.seq != fmt.Sprint(seq) || !strings.Contains(e.body, "<SystemUpdateID>"+cds.updateIDString()+"</SystemUpdateID>") {
				t.Fatalf("unexpected event: %+v", e)
			}
		case <-time.After(4 * time.Second):
			t.Fatal("missing event")
		}
	}
	expect(0)
	if request("SUBSCRIBE", sid, "", 200) != sid {
		t.Fatal("renewal changed SID")
	}
	before := cds.updateIDString()
	srv.CatalogChanged()
	srv.CatalogChanged()
	if cds.updateIDString() == before {
		t.Fatal("catalog ID unchanged")
	}
	expect(1)
	request("UNSUBSCRIBE", sid, "", 200)
	request("SUBSCRIBE", sid, "", 412)
}

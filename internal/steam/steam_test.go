package steam

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResolveBestArtworkURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && r.URL.Path == "/steam/apps/100/library_600x900.jpg" {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	gotBox := resolveBestArtworkURLWithBase(srv.URL, 100, srv.Client())
	if !strings.HasSuffix(gotBox, "/steam/apps/100/library_600x900.jpg") {
		t.Fatalf("expected library_600x900.jpg when available, got %q", gotBox)
	}

	gotHeader := resolveBestArtworkURLWithBase(srv.URL, 200, srv.Client())
	if !strings.HasSuffix(gotHeader, "/steam/apps/200/header.jpg") {
		t.Fatalf("expected header.jpg fallback on 404, got %q", gotHeader)
	}
}

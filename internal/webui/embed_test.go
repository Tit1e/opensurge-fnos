package webui

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlatformTitle(t *testing.T) {
	for _, nas := range []bool{true, false} {
		product := "OpenSurge for Mac"
		if nas {
			product = "OpenSurge for fnOS"
		}
		h := Handler(nas)
		for _, path := range []string{"/", "/index.html", "/network", "/checkup"} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
			if w.Code != 200 || !strings.Contains(w.Body.String(), "<title>"+product+"</title>") {
				t.Fatalf("wrong title for %s at %s", product, path)
			}
		}
	}
}

package app

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestWorkbenchServesNextSegments(t *testing.T) {
	assets := fstest.MapFS{
		"radar/__next.!group/radar/__PAGE__.txt": {Data: []byte("nested")},
		"assets/__next.!group.assets.txt":        {Data: []byte("flat")},
	}
	handler := workbenchHandler(assets, false)
	for url, want := range map[string]string{
		"/radar/__next.!group.radar.__PAGE__.txt?_rsc=1": "nested",
		"/assets/__next.!group.assets.txt":               "flat",
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, url, nil))
		if recorder.Code != http.StatusOK || recorder.Body.String() != want {
			t.Errorf("%s returned %d %q", url, recorder.Code, recorder.Body.String())
		}
	}
}

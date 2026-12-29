package service

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// A server that stops sending mid-file but keeps the connection open must not hang the update.
func TestUpdateGeofileGivesUpOnStalledDownload(t *testing.T) {
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/a/releases/latest/download/geoip.dat", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/a/releases/download/v1/geoip.dat", http.StatusFound)
	})
	mux.HandleFunc("/a/releases/download/v1/geoip.dat", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		<-release
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	geofileTestEnv(t, map[string]geofileEntry{
		"geoip.dat": {srv.URL + "/a", "geoip.dat", "geoip.dat"},
	})

	original := geofileRequestTimeout
	geofileRequestTimeout = 200 * time.Millisecond
	t.Cleanup(func() { geofileRequestTimeout = original })

	done := make(chan error, 1)
	go func() { done <- (&ServerService{}).UpdateGeofile("") }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a truncated download was reported as success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UpdateGeofile is still waiting on the stalled download")
	}
}

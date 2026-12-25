package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Regresión GGA: robotsAllows de WebIndex leía el cuerpo vacío de un 5xx/429
// como allow-all y una fuente se descargaba igualmente. Debe fallar cerrado
// (RFC 9309 §2.3.1), como el crawler.
func TestWebIndexRobotsFailureFailsClosed(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var hits atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/robots.txt" {
					w.WriteHeader(status)
					return
				}
				hits.Add(1)
				w.Header().Set("Content-Type", "audio/x-mpegurl")
				_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,Canal\nhttp://127.0.0.1:9/a.ts\n"))
			}))
			defer srv.Close()

			w := NewWebIndex(WebIndexOptions{
				ID: "webindex", Indexes: []string{srv.URL + "/index.m3u"},
				UserAgent: "iptvscan-test", MaxBytes: 1 << 20,
				Fetcher: loopbackFetcher(2*time.Second, 2, nil),
			})
			_, err := w.Search(context.Background(), Query{Text: "iptv", ID: "q1:web", MaxResults: 10}, Page{Number: 1})
			if err == nil || !strings.Contains(err.Error(), "robots") {
				t.Fatalf("status %d: error = %v, quiero rechazo por robots", status, err)
			}
			if hits.Load() != 0 {
				t.Fatalf("status %d: se descargó el índice pese a robots fallido", status)
			}
		})
	}
}

func TestWebIndexRobotsNetworkErrorFailsClosed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close()

	w := NewWebIndex(WebIndexOptions{
		ID: "webindex", Indexes: []string{url + "/index.m3u"},
		UserAgent: "iptvscan-test", MaxBytes: 1 << 20,
		Settings: ProviderSettings{RetryMaxAttempts: 1},
		Fetcher:  loopbackFetcher(2*time.Second, 2, nil),
	})
	_, err := w.Search(context.Background(), Query{Text: "iptv", ID: "q1:web", MaxResults: 10}, Page{Number: 1})
	if err == nil || !strings.Contains(err.Error(), "robots") {
		t.Fatalf("error = %v, quiero rechazo por robots tras fallo de red", err)
	}
}

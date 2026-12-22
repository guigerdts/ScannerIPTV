package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func newHeartbeatServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/robots.txt", func(w http.ResponseWriter, _ *http.Request) { http.NotFound(w, nil) })
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(80 * time.Millisecond) // operación legítima larga
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1,A\nhttp://127.0.0.1:1/a.ts\n"))
	})
	return httptest.NewServer(mux)
}

// Defecto A: el crawler emite latidos durante robots, reintentos, backoff y
// lectura, y detiene el goroutine de latidos antes de retornar.
func TestCrawlerEmitsHeartbeatDuringLongFetch(t *testing.T) {
	srv := newHeartbeatServer(t)
	defer srv.Close()
	c := testCrawler(loopbackFetcher(500*time.Millisecond, 1, nil), CrawlerOptions{
		UserAgent: UserAgent("test"), Heartbeat: 10 * time.Millisecond,
	})
	beats := 0
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/list.m3u"}, func() { beats++ })
	if res.State != CrawlFetched {
		t.Fatalf("fetch=%#v", res)
	}
	if beats < 3 {
		t.Fatalf("latidos=%d, quiero >=3 durante una operación larga", beats)
	}
}

// El goroutine de latidos termina antes de retornar Fetch: ningún latido
// posterior puede interferir con el watchdog ni fugarse.
func TestCrawlerHeartbeatStopsOnReturn(t *testing.T) {
	srv := newHeartbeatServer(t)
	defer srv.Close()
	c := testCrawler(loopbackFetcher(500*time.Millisecond, 1, nil), CrawlerOptions{
		UserAgent: UserAgent("test"), Heartbeat: 5 * time.Millisecond,
	})
	beats := 0
	res := c.Fetch(context.Background(), Candidate{URL: srv.URL + "/list.m3u"}, func() { beats++ })
	if res.State != CrawlFetched {
		t.Fatalf("fetch=%#v", res)
	}
	after := beats
	time.Sleep(40 * time.Millisecond)
	if beats != after {
		t.Fatalf("latidos posteriores al retorno: %d -> %d", after, beats)
	}
}

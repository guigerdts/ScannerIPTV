package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// Regresión: el cuerpo debe consumirse dentro del intento. Si se leyera después de
// retry.Do, el contexto ya cancelado haría fallar la lectura (bug detectado en la
// prueba de extremo a extremo con HLS).
func TestGetReadsSlowBodyAfterRetryReturns(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		fl, _ := w.(http.Flusher)
		for i := 0; i < 4; i++ {
			fmt.Fprintf(w, "bloque-%d\n", i)
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(40 * time.Millisecond)
		}
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	f := transport.New(transport.Settings{
		AllowLoopback: true,
		DNS:           cfg.Transport.DNSTimeout.Std(),
		Connect:       cfg.Transport.ConnectTimeout.Std(),
		TLS:           cfg.Transport.TLSTimeout.Std(),
		Read:          cfg.Transport.ReadTimeout.Std(),
		MaxRedirects:  cfg.Transport.MaxRedirects,
		KeepAlive:     true,
	})
	v := newValidator(cfg, routerFetcher{remote: f})
	data, _, _, _, cerr := v.get(context.Background(), srv.URL+"/seg", &contract.Channel{URL: srv.URL + "/seg"}, 1<<20)
	if cerr != nil {
		t.Fatalf("lectura falló: %v", cerr)
	}
	if got := string(data); got != "bloque-0\nbloque-1\nbloque-2\nbloque-3\n" {
		t.Fatalf("cuerpo incompleto: %q", got)
	}
}

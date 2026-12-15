package transport

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// TestGetDetailedPreservesStatusAndHeaders fija la ampliación aditiva: una respuesta
// no-2xx se entrega con status y cabeceras, sin cuerpo útil, para que un proveedor
// respete X-RateLimit sin reinterpretar errores del transporte.
func TestGetDetailedPreservesStatusAndHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte("rate limited"))
	}))
	defer srv.Close()

	f := New(Settings{AllowLoopback: true, DNS: time.Second, Connect: time.Second, TLS: time.Second, Read: time.Second, MaxRedirects: 0})
	resp, err := f.GetDetailed(context.Background(), contract.FetchRequest{URL: srv.URL})
	if err != nil {
		t.Fatalf("GetDetailed devolvió error: %v", err)
	}
	if resp == nil || resp.Status != http.StatusForbidden {
		t.Fatalf("respuesta = %+v", resp)
	}
	if resp.Header.Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("cabeceras perdidas: %v", resp.Header)
	}
	if resp.Body == nil {
		t.Fatal("Body nil: el llamador no puede cerrarlo")
	}
	_ = resp.Body.Close()

	// Get conserva su comportamiento: un 403 sigue siendo auth.
	if _, err := f.Get(context.Background(), contract.FetchRequest{URL: srv.URL}); err == nil {
		t.Fatal("Get aceptó un 403")
	} else {
		var ce *contract.Error
		if !errors.As(err, &ce) || ce.Class != contract.ClassAuth {
			t.Fatalf("Get cambió su clasificación: %v", err)
		}
	}
}

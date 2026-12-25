package transport

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

func assertLimitError(t *testing.T, err error, max int64) {
	t.Helper()
	if err == nil {
		t.Fatal("se esperaba error de límite, llegó nil")
	}
	ce := apperr.AsError(err)
	if ce == nil {
		t.Fatalf("error sin tipar: %v", err)
	}
	if ce.Class != contract.ClassLimit || ce.Code != "limit.bytes" {
		t.Fatalf("error = %#v, quiero limit.bytes/limit", ce)
	}
	if ce.Retryable {
		t.Fatalf("limit.bytes no debe ser reintentable: %#v", ce)
	}
	if !strings.Contains(ce.Detail, "bytes") {
		t.Fatalf("detalle sin límite: %q", ce.Detail)
	}
	_ = max
}

// F-06: Get aplica MaxBytes al cuerpo real (1 KiB con tope de 16) y devuelve el
// error tipado limit.bytes en lugar de entregar el cuerpo completo sin marca.
func TestGetEnforcesMaxBytes(t *testing.T) {
	payload := bytes.Repeat([]byte("x"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	resp, err := testFetcher(true).Get(context.Background(),
		contract.FetchRequest{URL: srv.URL, MaxBytes: 16})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(resp.Body)
	assertLimitError(t, rerr, 16)
	if len(body) > 16 {
		t.Fatalf("se entregaron %d bytes pese al límite de 16", len(body))
	}
}

func TestGetMaxBytesBoundary(t *testing.T) {
	cases := []struct {
		name    string
		size    int
		max     int64
		wantErr bool
	}{
		{"empty", 0, 16, false},
		{"shorter", 8, 16, false},
		{"exact", 16, 16, false},
		{"one_over", 17, 16, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			payload := bytes.Repeat([]byte("a"), tc.size)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write(payload)
			}))
			defer srv.Close()
			resp, err := testFetcher(true).Get(context.Background(),
				contract.FetchRequest{URL: srv.URL, MaxBytes: tc.max})
			if err != nil {
				t.Fatalf("Get: %v", err)
			}
			defer resp.Body.Close()
			body, rerr := io.ReadAll(resp.Body)
			if tc.wantErr {
				assertLimitError(t, rerr, tc.max)
				return
			}
			if rerr != nil {
				t.Fatalf("lectura dentro del límite: %v", rerr)
			}
			if !bytes.Equal(body, payload) {
				t.Fatalf("cuerpo de %d bytes, quiero %d", len(body), len(payload))
			}
		})
	}
}

// Leer exactamente el límite y detenerse no debe fallar; el error solo aparece al
// intentar cruzar el tope.
func TestGetMaxBytesReadUpToLimitThenStop(t *testing.T) {
	payload := bytes.Repeat([]byte("b"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	resp, err := testFetcher(true).Get(context.Background(),
		contract.FetchRequest{URL: srv.URL, MaxBytes: 16})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	head := make([]byte, 16)
	if _, err := io.ReadFull(resp.Body, head); err != nil {
		t.Fatalf("leer los primeros 16 bytes: %v", err)
	}
	if !bytes.Equal(head, payload[:16]) {
		t.Fatalf("primeros bytes alterados: %q", head)
	}
	if _, err := resp.Body.Read(make([]byte, 1)); err == nil {
		t.Fatal("cruzar el límite debía fallar")
	} else {
		assertLimitError(t, err, 16)
	}
}

func TestGetDetailedEnforcesMaxBytes(t *testing.T) {
	payload := bytes.Repeat([]byte("z"), 1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()
	resp, err := testFetcher(true).GetDetailed(context.Background(),
		contract.FetchRequest{URL: srv.URL, MaxBytes: 16})
	if err != nil {
		t.Fatalf("GetDetailed: %v", err)
	}
	defer resp.Body.Close()
	_, rerr := io.ReadAll(resp.Body)
	assertLimitError(t, rerr, 16)
}

// El límite se mide sobre los bytes descomprimidos que el cliente realmente lee.
func TestGetMaxBytesAppliesAfterDecompression(t *testing.T) {
	plain := bytes.Repeat([]byte("c"), 1024)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(gz.Bytes())
	}))
	defer srv.Close()
	resp, err := testFetcher(true).Get(context.Background(),
		contract.FetchRequest{URL: srv.URL, MaxBytes: 64})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(resp.Body)
	assertLimitError(t, rerr, 64)
	if len(body) > 64 {
		t.Fatalf("se entregaron %d bytes descomprimidos pese al límite de 64", len(body))
	}
}

// Cancelar el contexto durante la lectura del cuerpo conserva el error de
// cancelación y no se disfraza como límite de bytes.
func TestGetMaxBytesPreservesCancellation(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("12345678"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	f := testFetcher(true)
	f.settings.Read = 5 * time.Second
	resp, err := f.Get(ctx, contract.FetchRequest{URL: srv.URL, MaxBytes: 1024})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	head := make([]byte, 8)
	if _, err := io.ReadFull(resp.Body, head); err != nil {
		t.Fatalf("leer cabecera: %v", err)
	}
	cancel()
	_, rerr := resp.Body.Read(make([]byte, 1))
	if rerr == nil {
		t.Fatal("lectura tras cancelar debía fallar")
	}
	if errors.Is(rerr, context.Canceled) {
		return
	}
	if ce := apperr.AsError(rerr); ce != nil && ce.Class == contract.ClassLimit {
		t.Fatalf("cancelación confundida con límite: %#v", ce)
	}
}

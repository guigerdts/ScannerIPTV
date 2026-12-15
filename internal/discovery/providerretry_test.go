package discovery

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// fastRetrySettings acota el reintento para que la prueba no espere el backoff real.
func fastRetrySettings(attempts int) ProviderSettings {
	return ProviderSettings{
		RequestTimeout:   2 * time.Second,
		MaxRedirects:     2,
		RetryMaxAttempts: attempts,
		RetryBase:        time.Millisecond,
		RetryCap:         5 * time.Millisecond,
		RetrySeed:        7,
	}
}

// T-PRV-20: un 5xx se reintenta con backoff en la capa que hizo la solicitud
// (02 §4.1) y el éxito posterior se entrega sin error.
func TestGitHubRetriesTransient5xx(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":0,"incomplete_results":false,"items":[]}`))
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, Fetcher: testFetcher(), Settings: fastRetrySettings(3)})
	q := Query{Text: "iptv", MaxResults: 1, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	if _, err := g.SearchRepositories(context.Background(), q, Page{}); err != nil {
		t.Fatalf("SearchRepositories: %v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 3 {
		t.Fatalf("solicitudes = %d, se esperaban 3", got)
	}
}

// T-PRV-21: auth no se reintenta; un 401 hace exactamente una solicitud.
func TestGitHubDoesNotRetryAuth(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, Fetcher: testFetcher(), Settings: fastRetrySettings(3)})
	q := Query{Text: "iptv", MaxResults: 1, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	_, err := g.SearchRepositories(context.Background(), q, Page{})
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassAuth {
		t.Fatalf("clase = %v (err=%v)", ce, err)
	}
	if ce.Retryable {
		t.Fatal("auth no es reintentable")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("solicitudes = %d, se esperaba 1", got)
	}
}

// T-PRV-22: cuota agotada no reintenta y marca el proveedor como agotado.
func TestGitHubDoesNotRetryRateLimit(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, Fetcher: testFetcher(), Settings: fastRetrySettings(3)})
	q := Query{Text: "iptv", MaxResults: 1, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	_, err := g.SearchRepositories(context.Background(), q, Page{})
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassLimit {
		t.Fatalf("clase = %v (err=%v)", ce, err)
	}
	if !g.quota.Exhausted {
		t.Fatal("la cuota debe quedar agotada")
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("solicitudes = %d, se esperaba 1", got)
	}
}

// T-PRV-23: en GitLab un 403 sin cuota agotada es autorización, no límite; no
// agota el proveedor ni se reintenta.
func TestGitLabForbiddenWithoutQuotaIsAuth(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	g := NewGitLab(GitLabOptions{BaseURL: srv.URL, Fetcher: testFetcher(), Settings: fastRetrySettings(3)})
	q := Query{Text: "iptv", MaxResults: 1, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	_, err := g.SearchRepositories(context.Background(), q, Page{})
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassAuth {
		t.Fatalf("clase = %v (err=%v)", ce, err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("solicitudes = %d, se esperaba 1", got)
	}
}

// T-PRV-24: un 403 con cuota agotada declarada sí es límite.
func TestGitLabForbiddenWithQuotaIsLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("RateLimit-Remaining", "0")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	g := NewGitLab(GitLabOptions{BaseURL: srv.URL, Fetcher: testFetcher(), Settings: fastRetrySettings(1)})
	q := Query{Text: "iptv", MaxResults: 1, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	_, err := g.SearchRepositories(context.Background(), q, Page{})
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassLimit {
		t.Fatalf("clase = %v (err=%v)", ce, err)
	}
	if !g.quota.Exhausted {
		t.Fatal("la cuota debe quedar agotada")
	}
}

// T-TREE-20: las páginas del árbol se derivan del tope de archivos; no hay un tope
// fijo escondido en la ruta de producción.
func TestNormalizeTreeLimitsDerivesPages(t *testing.T) {
	cases := []struct {
		in        TreeLimits
		wantPages int
	}{
		{TreeLimits{MaxFiles: 150}, 2},
		{TreeLimits{MaxFiles: 10}, 1},
		{TreeLimits{MaxFiles: 100}, 1},
		{TreeLimits{MaxFiles: 350, MaxPages: 9}, 9},
		{TreeLimits{}, 2},
	}
	for _, c := range cases {
		got := normalizeTreeLimits(c.in)
		if got.MaxPages != c.wantPages {
			t.Errorf("%+v: MaxPages = %d, se esperaba %d", c.in, got.MaxPages, c.wantPages)
		}
	}
}

// T-PRV-25: la clase de un corte de cuerpo conserva timeout y cancelación; solo un
// fallo no tipado se informa como connect reintentable.
func TestBodyReadErrorPreservesClass(t *testing.T) {
	timeout := apperr.New(contract.ClassTimeout, "provider", "read.timeout", true, "timeout")
	if got := bodyReadError(timeout); got != timeout {
		t.Fatalf("timeout no se conservó: %#v", got)
	}
	cancelled := apperr.New(contract.ClassCancelled, "provider", "ctx.cancelled", false, "cancelado")
	if got := bodyReadError(cancelled); got != cancelled {
		t.Fatalf("cancelación no se conservó: %#v", got)
	}
	got := bodyReadError(errors.New("corte"))
	if got.Class != contract.ClassConnect || !got.Retryable {
		t.Fatalf("clase = %v retryable=%v", got.Class, got.Retryable)
	}
}

// T-PRV-26: el backoff aplica base, factor y cap configurados; sin jitter es
// determinista. Es la política de `discovery.retry_backoff`, no una constante.
func TestRetryStateBackoffUsesConfiguredPolicy(t *testing.T) {
	r := newRetryState(ProviderSettings{
		RetryMaxAttempts: 4,
		RetryBase:        10 * time.Millisecond,
		RetryFactor:      2,
		RetryJitter:      0,
		RetryCap:         30 * time.Millisecond,
	})
	want := []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 30 * time.Millisecond, 30 * time.Millisecond}
	for i, w := range want {
		if got := r.backoff(i + 1); got != w {
			t.Fatalf("intento %d: backoff = %v, se esperaba %v", i+1, got, w)
		}
	}
	// Con jitter la espera cae en [d−jitter·d, d+jitter·d] (02 §4.1: `±Jitter`).
	j := newRetryState(ProviderSettings{RetryBase: 100 * time.Millisecond, RetryFactor: 2, RetryJitter: 0.5, RetryCap: time.Second, RetrySeed: 3})
	for attempt := 1; attempt <= 3; attempt++ {
		base := time.Duration(float64(100*time.Millisecond) * math.Pow(2, float64(attempt-1)))
		got := j.backoff(attempt)
		if got < base-base/2 || got > base+base/2 {
			t.Fatalf("intento %d con jitter: %v fuera de [%v,%v]", attempt, got, base-base/2, base+base/2)
		}
	}
}

package discovery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"scanneriptv/internal/contract"
)

// newGitLabFor construye el proveedor contra un servidor local de pruebas.
func newGitLabFor(t *testing.T, h http.HandlerFunc) (*GitLab, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	g := NewGitLab(GitLabOptions{BaseURL: srv.URL, Fetcher: testFetcher()})
	return g, srv
}

// T-PRV-01b: identidad, capacidades y estado del proveedor GitLab.
func TestGitLabContract(t *testing.T) {
	g := NewGitLab(GitLabOptions{})
	if g.ID() != "gitlab" {
		t.Fatalf("ID = %q", g.ID())
	}
	if !g.Capabilities().Has(CapRepository) || g.Capabilities().Has(CapSearch) {
		t.Fatalf("capacidades = %s", g.Capabilities())
	}
	if g.Status() != StatusEnabled {
		t.Fatalf("status = %q", g.Status())
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	var _ RepositorySearcher = g
	var _ Provider = g
}

// T-PRV-02b: candidatos con URL byte a byte y orden estable.
func TestGitLabSearchRepositories(t *testing.T) {
	g, _ := newGitLabFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v4/projects" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("search") != "iptv playlist" {
			t.Errorf("search = %q", r.URL.Query().Get("search"))
		}
		if r.URL.Query().Get("per_page") != "2" {
			t.Errorf("per_page = %q", r.URL.Query().Get("per_page"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("RateLimit-Limit", "10")
		w.Header().Set("RateLimit-Remaining", "9")
		_, _ = w.Write([]byte(`[
			{"web_url":"https://gitlab.com/a/b?x=1#y","path_with_namespace":"a/b","description":"lista"},
			{"web_url":"https://gitlab.com/c/d","path_with_namespace":"c/d","description":""}]`))
	})
	q := Query{Text: "iptv playlist", MaxResults: 2, Budget: QueryBudget{MaxPages: 2, MaxBytes: 1 << 20}}
	page, err := g.SearchRepositories(context.Background(), q, Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Candidates) != 2 {
		t.Fatalf("candidatos = %d", len(page.Candidates))
	}
	if page.Candidates[0].URL != "https://gitlab.com/a/b?x=1#y" {
		t.Fatalf("URL no se conservó byte a byte: %q", page.Candidates[0].URL)
	}
	if page.Candidates[0].Provider != "gitlab" || page.Candidates[0].QueryID == "" {
		t.Fatalf("identidad del candidato: %#v", page.Candidates[0])
	}
	if page.Next == nil || page.Next.Number != 2 {
		t.Fatalf("página siguiente: %#v", page.Next)
	}
	if page.Quota.Remaining != 9 {
		t.Fatalf("cuota: %#v", page.Quota)
	}
}

// T-PRV-05b: cuota agotada no emite una segunda solicitud en el run.
func TestGitLabQuotaExhausted(t *testing.T) {
	var calls atomic.Int64
	g, _ := newGitLabFor(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("RateLimit-Limit", "1")
		w.Header().Set("RateLimit-Remaining", "0")
		_, _ = w.Write([]byte(`[]`))
	})
	ctx := context.Background()
	q := Query{Text: "iptv", MaxResults: 1}
	if _, err := g.SearchRepositories(ctx, q, Page{}); err != nil {
		t.Fatal(err)
	}
	_, err := g.SearchRepositories(ctx, q, Page{})
	if err == nil {
		t.Fatal("se esperaba error de cuota")
	}
	ce, ok := err.(*contract.Error)
	if !ok || ce.Class != contract.ClassLimit {
		t.Fatalf("error = %#v", err)
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("solicitudes = %d, se esperaba 1", n)
	}
	if g.Status() != StatusDegraded {
		t.Fatalf("status = %q", g.Status())
	}
}

// T-PRV-06b: un status no reintentable degrada y devuelve clase HTTP.
func TestGitLabStatusError(t *testing.T) {
	g, _ := newGitLabFor(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	_, err := g.SearchRepositories(context.Background(), Query{Text: "x"}, Page{})
	if err == nil {
		t.Fatal("se esperaba error")
	}
	ce, ok := err.(*contract.Error)
	if !ok || ce.Class != contract.ClassHTTPStatus || ce.Code != "http.404" {
		t.Fatalf("error = %#v", err)
	}
}

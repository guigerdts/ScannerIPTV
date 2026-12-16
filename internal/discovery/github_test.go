package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

func testFetcher() *transport.Fetcher {
	return transport.New(transport.Settings{
		AllowLoopback: true,
		DNS:           2 * time.Second,
		Connect:       2 * time.Second,
		TLS:           2 * time.Second,
		Read:          2 * time.Second,
		MaxRedirects:  2,
	})
}

func newGitHubFor(t *testing.T, h http.HandlerFunc) (*GitHub, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	g := NewGitHub(GitHubOptions{
		BaseURL: srv.URL,
		Fetcher: testFetcher(),
	})
	return g, srv
}

// T-PRV-01: identidad, capacidades y estado del proveedor.
func TestGitHubContract(t *testing.T) {
	g := NewGitHub(GitHubOptions{})
	if g.ID() != "github" {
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

// T-PRV-02: candidatos con URL byte a byte, identidad y rank.
func TestGitHubSearchRepositories(t *testing.T) {
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search/repositories" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if r.URL.Query().Get("q") != "iptv playlist" {
			t.Errorf("q = %q", r.URL.Query().Get("q"))
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-RateLimit-Limit", "10")
		w.Header().Set("X-RateLimit-Remaining", "9")
		_, _ = w.Write([]byte(`{"total_count":2,"incomplete_results":false,"items":[
			{"html_url":"https://github.com/a/b?tab=readme#x","full_name":"a/b","description":"lista"},
			{"html_url":"https://github.com/c/d","full_name":"c/d","description":""}]}`))
	})
	q := Query{Text: "iptv playlist", MaxResults: 2, Budget: QueryBudget{MaxPages: 2, MaxBytes: 1 << 20}}
	page, err := g.SearchRepositories(context.Background(), q, Page{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Candidates) != 2 {
		t.Fatalf("candidatos = %d", len(page.Candidates))
	}
	if page.Candidates[0].URL != "https://github.com/a/b?tab=readme#x" {
		t.Fatalf("URL alterada: %q", page.Candidates[0].URL)
	}
	if page.Candidates[0].Provider != "github" || page.Candidates[0].QueryID == "" {
		t.Fatalf("identidad incompleta: %+v", page.Candidates[0])
	}
	if page.Candidates[0].Rank != 0 || page.Candidates[1].Rank != 1 {
		t.Fatalf("rank no determinista: %+v", page.Candidates)
	}
	if page.Next == nil || page.Next.Number != 2 {
		t.Fatalf("Next = %+v", page.Next)
	}
	if page.Quota.Limit != 10 || page.Quota.Remaining != 9 {
		t.Fatalf("quota = %+v", page.Quota)
	}
	if page.Partial {
		t.Fatal("página completa marcada parcial")
	}
}

// T-PRV-03: paginación y fin de resultados.
func TestGitHubPagination(t *testing.T) {
	var pages []string
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		pages = append(pages, r.URL.Query().Get("page"))
		body := `{"items":[{"html_url":"https://github.com/x/y"}]}`
		if r.URL.Query().Get("page") == "2" {
			body = `{"items":[]}`
		}
		_, _ = w.Write([]byte(body))
	})
	q := Query{Text: "q", MaxResults: 1}
	p1, err := g.SearchRepositories(context.Background(), q, Page{})
	if err != nil || p1.Next == nil {
		t.Fatalf("página 1: %+v %v", p1, err)
	}
	p2, err := g.SearchRepositories(context.Background(), q, *p1.Next)
	if err != nil {
		t.Fatal(err)
	}
	if p2.Next != nil {
		t.Fatalf("fin de paginación devolvió Next: %+v", p2.Next)
	}
	if len(p2.Candidates) != 0 {
		t.Fatalf("página vacía con candidatos: %+v", p2.Candidates)
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("pages = %v", pages)
	}
}

// T-PRV-04: cuota agotada no emite consultas nuevas.
func TestGitHubQuotaExhausted(t *testing.T) {
	// El handler corre en otra goroutine: cualquier lectura desde el test necesita
	// sincronización (el detector de carreras de CI la exige).
	var requests atomic.Int64
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("X-RateLimit-Limit", "10")
		w.Header().Set("X-RateLimit-Remaining", "0")
		w.Header().Set("X-RateLimit-Reset", "9999999999")
		_, _ = w.Write([]byte(`{"items":[]}`))
	})
	q := Query{Text: "q"}
	if _, err := g.SearchRepositories(context.Background(), q, Page{}); err != nil {
		t.Fatal(err)
	}
	if !g.QuotaExhausted() {
		t.Fatal("cuota 0 no marcó agotamiento")
	}
	_, err := g.SearchRepositories(context.Background(), q, Page{Number: 2})
	if apperrClass(err) != contract.ClassLimit {
		t.Fatalf("clase tras cuota = %v", apperrClass(err))
	}
	if n := requests.Load(); n != 1 {
		t.Fatalf("se emitieron %d solicitudes con cuota agotada", n)
	}
	if g.Status() != StatusDegraded {
		t.Fatalf("status = %q", g.Status())
	}
}

// T-PRV-05: mapeo de errores HTTP y de red.
func TestGitHubErrorMapping(t *testing.T) {
	cases := []struct {
		name   string
		status int
		header map[string]string
		want   contract.ErrorClass
		retry  bool
	}{
		{"401", 401, nil, contract.ClassAuth, false},
		{"403 auth", 403, nil, contract.ClassAuth, false},
		{"403 rate", 403, map[string]string{"X-RateLimit-Remaining": "0"}, contract.ClassLimit, false},
		{"429", 429, nil, contract.ClassLimit, false},
		{"500", 500, nil, contract.ClassHTTPStatus, true},
		{"503", 503, nil, contract.ClassHTTPStatus, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
				for k, v := range tc.header {
					w.Header().Set(k, v)
				}
				w.WriteHeader(tc.status)
			})
			_, err := g.SearchRepositories(context.Background(), Query{Text: "q"}, Page{})
			if apperrClass(err) != tc.want {
				t.Fatalf("clase = %v, quiero %v (%v)", apperrClass(err), tc.want, err)
			}
			ce := apperrAs(err)
			if ce == nil || ce.Retryable != tc.retry {
				t.Fatalf("retryable = %+v", ce)
			}
		})
	}
}

// T-PRV-06: respuesta no interpretable → format, no reintentable.
func TestGitHubInvalidJSON(t *testing.T) {
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>no json</html>`))
	})
	_, err := g.SearchRepositories(context.Background(), Query{Text: "q"}, Page{})
	if apperrClass(err) != contract.ClassFormat {
		t.Fatalf("clase = %v", apperrClass(err))
	}
	if ce := apperrAs(err); ce == nil || ce.Retryable {
		t.Fatalf("format no debe ser reintentable: %+v", ce)
	}
}

// T-PRV-07: partial se conserva y se marca.
func TestGitHubPartial(t *testing.T) {
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"incomplete_results":true,"items":[{"html_url":"https://github.com/a/b"}]}`))
	})
	page, err := g.SearchRepositories(context.Background(), Query{Text: "q"}, Page{})
	if err != nil {
		t.Fatal(err)
	}
	if !page.Partial || len(page.Candidates) != 1 {
		t.Fatalf("partial = %v, candidatos = %d", page.Partial, len(page.Candidates))
	}
}

// T-PRV-08: aislamiento entre proveedores.
func TestSearchAllIsolation(t *testing.T) {
	bad, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	})
	bad.id = "bad"
	good, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"items":[{"html_url":"https://github.com/a/b"}]}`))
	})
	good.id = "good"
	out := SearchAll(context.Background(), []Provider{good, bad}, Query{Text: "q"})
	if len(out) != 2 {
		t.Fatalf("outcomes = %d", len(out))
	}
	if out[0].Provider != "bad" || out[1].Provider != "good" {
		t.Fatalf("orden no determinista: %+v", out)
	}
	if out[0].Err == nil || out[0].Status == StatusEnabled {
		t.Fatalf("proveedor malo no degradado: %+v", out[0])
	}
	if out[1].Err != nil || len(out[1].Candidates) != 1 {
		t.Fatalf("proveedor bueno afectado: %+v", out[1])
	}
}

// T-PRV-09: determinismo de query_id para la misma consulta efectiva.
func TestQueryIDDeterministic(t *testing.T) {
	q := Query{Text: "a b", Params: map[string]string{"lang": "go", "sort": "stars"}, MaxResults: 5,
		Budget: QueryBudget{MaxPages: 2, MaxBytes: 1024}}
	id1 := QueryIDFor("github", q)
	id2 := QueryIDFor("github", q)
	if id1 != id2 || !strings.HasPrefix(string(id1), "q1:") {
		t.Fatalf("query_id = %q / %q", id1, id2)
	}
	q2 := q
	q2.Text = "a  b"
	if QueryIDFor("github", q2) == id1 {
		t.Fatal("texto distinto colisionó")
	}
	q3 := q
	q3.Params = map[string]string{"lang": "go", "sort": "forks"}
	if QueryIDFor("github", q3) == id1 {
		t.Fatal("params distintos colisionaron")
	}
	canon := string(CanonicalQueryJSON("github", q))
	if !strings.Contains(canon, `"provider_id":"github"`) || !strings.Contains(canon, `"max_results":5`) {
		t.Fatalf("JSON canónico = %s", canon)
	}
}

// T-PRV-10: ningún error expone credenciales ni URL completas de búsqueda.
func TestGitHubNoSecretLeak(t *testing.T) {
	g, _ := newGitHubFor(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
	})
	_, err := g.SearchRepositories(context.Background(), Query{Text: "token=ghp_secreto123"}, Page{})
	msg := err.Error()
	if strings.Contains(msg, "ghp_secreto123") {
		t.Fatalf("error filtra la consulta: %s", msg)
	}
	if ce := apperrAs(err); ce == nil || ce.Detail == "" {
		t.Fatalf("detalle vacío no redactado: %+v", ce)
	}
}

func apperrClass(err error) contract.ErrorClass {
	if ce := apperrAs(err); ce != nil {
		return ce.Class
	}
	return ""
}

func apperrAs(err error) *contract.Error {
	var ce *contract.Error
	if err == nil {
		return nil
	}
	if asErr(err, &ce) {
		return ce
	}
	return nil
}

func asErr(err error, target **contract.Error) bool {
	for err != nil {
		if ce, ok := err.(*contract.Error); ok {
			*target = ce
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

var _ = json.Marshal

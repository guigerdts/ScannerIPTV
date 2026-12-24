package discovery

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// requireRealNetwork salta la prueba salvo que el operador la habilite de forma
// explícita. Una prueba que consulta proveedores públicos nunca debe correr por
// defecto: depende de Internet, de la cuota del proveedor y de su disponibilidad.
func requireRealNetwork(t *testing.T) {
	t.Helper()
	if os.Getenv("IPTVSCAN_REAL_NETWORK") != "1" {
		t.Skip("prueba de red real deshabilitada (definir IPTVSCAN_REAL_NETWORK=1)")
	}
}

// T-REAL-01: el proveedor GitHub responde contra su API pública real, sin
// credenciales, y devuelve candidatos con URL https byte a byte. No se afirma que
// esos candidatos sean fuentes IPTV utilizables: se afirma que el proveedor habla el
// protocolo real y entrega resultados interpretables.
func TestRealNetworkGitHubProvider(t *testing.T) {
	requireRealNetwork(t)
	g := NewGitHub(GitHubOptions{UserAgent: "iptvscan-test/0.0.0"})
	defer g.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q := Query{Text: "iptv m3u", MaxResults: 5, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	page, err := g.SearchRepositories(ctx, q, Page{})
	if err != nil {
		t.Fatalf("GitHub real: %v", err)
	}
	t.Logf("GitHub: %d candidatos, cuota limit=%d remaining=%d", len(page.Candidates), page.Quota.Limit, page.Quota.Remaining)
	if len(page.Candidates) == 0 {
		t.Fatalf("GitHub no devolvió candidatos para una consulta genérica")
	}
	first := page.Candidates[0]
	if !strings.HasPrefix(first.URL, "https://") {
		t.Fatalf("candidato sin URL https: %q", first.URL)
	}
	if first.Provider != "github" || first.QueryID == "" {
		t.Fatalf("identidad del candidato: %#v", first)
	}
	t.Logf("GitHub primer candidato: %s (%s)", contract.Redact(first.URL), first.Title)
}

// T-REAL-03: el proveedor Hacker News responde contra la API pública real de
// Algolia sin credenciales y devuelve referencias https interpretables.
func TestRealNetworkHackerNewsProvider(t *testing.T) {
	requireRealNetwork(t)
	h := NewHackerNews(HackerNewsOptions{UserAgent: "iptvscan-test/0.0.0"})
	defer h.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q := Query{Text: "iptv", MaxResults: 5, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	page, err := h.Search(ctx, q, Page{})
	if err != nil {
		t.Fatalf("Hacker News real: %v", err)
	}
	t.Logf("Hacker News: %d candidatos, downloads=%d docs=%d", len(page.Candidates), h.Downloads(), h.DocsParsed())
	if len(page.Candidates) == 0 {
		t.Fatalf("Hacker News no devolvió candidatos para una consulta genérica")
	}
	first := page.Candidates[0]
	if !strings.HasPrefix(first.URL, "https://") && !strings.HasPrefix(first.URL, "http://") {
		t.Fatalf("candidato sin URL http(s): %q", first.URL)
	}
	if first.Provider != "hn" || first.QueryID == "" {
		t.Fatalf("identidad del candidato: %#v", first)
	}
	if h.Downloads() < 1 || h.DocsParsed() < 1 {
		t.Fatalf("métricas físicas no contabilizadas: downloads=%d docs=%d", h.Downloads(), h.DocsParsed())
	}
	t.Logf("Hacker News primer candidato: %s (%s)", contract.Redact(first.URL), first.Title)
}

// T-REAL-04: el índice público canónico de iptv-org se descarga una vez, se
// procesa una vez y se expone como canales/candidatos sin configuración manual.
func TestRealNetworkPublicIPTVIndexProvider(t *testing.T) {
	requireRealNetwork(t)
	w := NewWebIndex(WebIndexOptions{
		ID: "iptvindex", Indexes: []string{PublicIPTVIndexURL}, UserAgent: "iptvscan-test/0.0.0",
		MaxBytes: 10 << 20, AllowedContentTypes: []string{"audio/x-mpegurl", "application/x-mpegurl", ""},
	})
	defer w.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	q := Query{Text: "iptv", MaxResults: 5, PageSize: 5, Budget: QueryBudget{MaxPages: 1, MaxBytes: 10 << 20}}
	page, err := w.SearchPublicIndex(ctx, q, Page{})
	if err != nil {
		t.Fatalf("índice público real: %v", err)
	}
	t.Logf("IPTVIndex: %d candidatos, %d canales, downloads=%d docs=%d",
		len(page.Candidates), len(page.Channels), w.Downloads(), w.DocsParsed())
	if len(page.Channels) == 0 {
		t.Fatalf("el índice público no produjo canales")
	}
	if w.Downloads() != 1 || w.DocsParsed() != 1 {
		t.Fatalf("métricas físicas = downloads %d docs %d, quiero 1 y 1", w.Downloads(), w.DocsParsed())
	}
	if page.Quota.Exhausted {
		t.Fatal("cuota inesperadamente agotada en el índice público")
	}
}

// T-REAL-02: el proveedor GitLab responde contra su API pública real, sin token.
func TestRealNetworkGitLabProvider(t *testing.T) {
	requireRealNetwork(t)
	g := NewGitLab(GitLabOptions{UserAgent: "iptvscan-test/0.0.0"})
	defer g.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q := Query{Text: "iptv", MaxResults: 5, Budget: QueryBudget{MaxPages: 1, MaxBytes: 1 << 20}}
	page, err := g.SearchRepositories(ctx, q, Page{})
	if err != nil {
		t.Fatalf("GitLab real: %v", err)
	}
	t.Logf("GitLab: %d candidatos, cuota limit=%d remaining=%d", len(page.Candidates), page.Quota.Limit, page.Quota.Remaining)
	if len(page.Candidates) == 0 {
		t.Fatalf("GitLab no devolvió candidatos para una consulta genérica")
	}
	first := page.Candidates[0]
	if !strings.HasPrefix(first.URL, "https://") {
		t.Fatalf("candidato sin URL https: %q", first.URL)
	}
	if first.Provider != "gitlab" || first.QueryID == "" {
		t.Fatalf("identidad del candidato: %#v", first)
	}
	t.Logf("GitLab primer candidato: %s (%s)", contract.Redact(first.URL), first.Title)
}

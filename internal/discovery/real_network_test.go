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

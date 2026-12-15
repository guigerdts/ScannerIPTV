package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

// T-TREE-01: el árbol de un repositorio público se convierte en candidatos de lista
// con URL raw estable. Es la capacidad que permite llegar a un M3U real desde un
// resultado de búsqueda, en lugar de rastrear la página HTML del repositorio.
func TestGitHubListRepository(t *testing.T) {
	var sawQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/acme/tv/git/trees/HEAD" {
			http.NotFound(w, r)
			return
		}
		sawQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{
			"sha":       "HEAD",
			"truncated": false,
			"tree": []any{
				map[string]any{"path": "README.md", "type": "blob", "size": 10},
				map[string]any{"path": "lists/b.m3u8", "type": "blob", "size": 30},
				map[string]any{"path": "index.m3u", "type": "blob", "size": 20},
				map[string]any{"path": "lists", "type": "tree"},
				map[string]any{"path": "lists/a.M3U", "type": "blob", "size": 15},
			},
		})
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, RawBaseURL: srv.URL, Fetcher: testFetcher()})
	ref, ok := g.RepositoryRef("https://github.com/acme/tv")
	if !ok || ref.Path != "acme/tv" {
		t.Fatalf("referencia: %#v ok=%v", ref, ok)
	}
	if _, ok := g.RepositoryRef("https://github.com/acme/tv/tree/main/lists"); ok {
		t.Fatal("una subpágina del repositorio no es la raíz del repositorio")
	}
	if _, ok := g.RepositoryRef("https://example.com/acme/tv"); ok {
		t.Fatal("un host ajeno no se expande")
	}

	cands, err := g.ListRepository(context.Background(), ref, TreeLimits{MaxFiles: 10, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("ListRepository: %v", err)
	}
	if sawQuery != "recursive=1" {
		t.Fatalf("consulta al árbol: %q", sawQuery)
	}
	// La selección no depende solo de la extensión: los blobs con extensión de
	// lista se priorizan, pero el resto dentro de MaxFiles se conserva para que la
	// detección por contenido decida (y para no descartar listas sin extensión).
	if len(cands) != 4 {
		t.Fatalf("se esperaban 4 candidatos, got %d: %#v", len(cands), cands)
	}
	wantOrder := []string{"index.m3u", "lists/a.M3U", "lists/b.m3u8", "README.md"}
	wantHint := []contract.Kind{contract.KindPlaylistM3U, contract.KindPlaylistM3U, contract.KindPlaylistM3U, contract.KindUnknown}
	for i, want := range wantOrder {
		if cands[i].Title != "acme/tv:"+want {
			t.Errorf("orden[%d] = %q, se esperaba %q", i, cands[i].Title, want)
		}
		if want := srv.URL + "/acme/tv/HEAD/" + want; cands[i].URL != want {
			t.Errorf("URL[%d] = %q, se esperaba %q", i, cands[i].URL, want)
		}
		if cands[i].KindHint != wantHint[i] {
			t.Errorf("KindHint[%d] = %v, se esperaba %v", i, cands[i].KindHint, wantHint[i])
		}
		if cands[i].Provider != "github" {
			t.Errorf("Provider[%d] = %q", i, cands[i].Provider)
		}
	}
}

// T-CONTENT-01: la selección de blobs incluye archivos sin extensión o con
// extensión incorrecta, prioriza los de extensión de lista y respeta el tope de
// tamaño declarado por el proveedor sin descargar nada fuera de MaxFiles.
func TestSelectRepositoryBlobsByContentWithinLimits(t *testing.T) {
	blobs := []repositoryBlob{
		{Path: "docs/guia.txt", Size: 200, SizeKnown: true},
		{Path: "lista_sin_extension", Size: 120, SizeKnown: true},
		{Path: "enorme.bin", Size: 50 << 20, SizeKnown: true},
		{Path: "catalogo.m3u", Size: 80, SizeKnown: true},
		{Path: "sin_tamano.dat"},
	}
	limits := normalizeTreeLimits(TreeLimits{MaxFiles: 4, MaxCandidateBytes: 1 << 20})
	got := selectRepositoryBlobs(blobs, limits)
	if len(got) != 4 {
		t.Fatalf("seleccionados: %d %#v", len(got), got)
	}
	if got[0].Path != "catalogo.m3u" {
		t.Fatalf("la extensión de lista se prioriza: %#v", got)
	}
	for _, b := range got {
		if b.Path == "enorme.bin" {
			t.Fatalf("un blob declarado mayor al tope no debe seleccionarse: %#v", got)
		}
	}
	seen := map[string]bool{}
	for _, b := range got {
		seen[b.Path] = true
	}
	if !seen["lista_sin_extension"] || !seen["sin_tamano.dat"] || !seen["docs/guia.txt"] {
		t.Fatalf("faltan candidatos sin extensión/ajenos: %#v", got)
	}
}

// T-CONTENT-02: GitHub aplica MaxCandidateBytes y conserva blobs sin extensión.
func TestGitHubListRepositoryContentCandidates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tree": []any{
				map[string]any{"path": "lista", "type": "blob", "size": 40},
				map[string]any{"path": "catalogo.txt", "type": "blob", "size": 50},
				map[string]any{"path": "videos.bin", "type": "blob", "size": 20 << 20},
			},
		})
	}))
	defer srv.Close()
	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, RawBaseURL: srv.URL, Fetcher: testFetcher()})
	cands, err := g.ListRepository(context.Background(), RepositoryRef{Host: "github.com", Path: "acme/tv"},
		TreeLimits{MaxFiles: 10, MaxBytes: 1 << 20, MaxCandidateBytes: 1 << 20})
	if err != nil {
		t.Fatalf("ListRepository: %v", err)
	}
	if len(cands) != 2 {
		t.Fatalf("candidatos: %#v", cands)
	}
	for _, c := range cands {
		if c.KindHint != contract.KindUnknown {
			t.Errorf("sin extensión de lista el hint debe ser desconocido: %#v", c)
		}
		if strings.Contains(c.Title, "videos.bin") {
			t.Fatalf("blob mayor al tope seleccionado: %#v", c)
		}
	}
}

// T-TREE-02: el tope de archivos se aplica sin alterar el orden determinista.
func TestGitHubListRepositoryCapsFiles(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tree": []any{
				map[string]any{"path": "a.m3u", "type": "blob", "size": 1},
				map[string]any{"path": "b.m3u", "type": "blob", "size": 1},
				map[string]any{"path": "c.m3u", "type": "blob", "size": 1},
			},
		})
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, RawBaseURL: srv.URL, Fetcher: testFetcher()})
	ref := RepositoryRef{Host: "github.com", Path: "acme/tv"}
	cands, err := g.ListRepository(context.Background(), ref, TreeLimits{MaxFiles: 2, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("ListRepository: %v", err)
	}
	if len(cands) != 2 || cands[0].Title != "acme/tv:a.m3u" || cands[1].Title != "acme/tv:b.m3u" {
		t.Fatalf("tope de archivos: %#v", cands)
	}
}

// T-TREE-03: GitLab pagina el árbol; el motor debe recorrer las páginas declaradas
// por el servidor y no asumir una sola respuesta.
func TestGitLabListRepositoryPaginates(t *testing.T) {
	var pages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/repository/tree") {
			http.NotFound(w, r)
			return
		}
		page := r.URL.Query().Get("page")
		pages = append(pages, page)
		switch page {
		case "1":
			w.Header().Set("X-Next-Page", "2")
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"path": "lists/b.m3u8", "type": "blob"},
				map[string]any{"path": "lists", "type": "tree"},
			})
		case "2":
			w.Header().Set("X-Next-Page", "")
			_ = json.NewEncoder(w).Encode([]any{
				map[string]any{"path": "a.m3u", "type": "blob"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	g := NewGitLab(GitLabOptions{BaseURL: srv.URL, RawBaseURL: srv.URL, Fetcher: testFetcher()})
	ref, ok := g.RepositoryRef("https://gitlab.com/acme/tv")
	if !ok || ref.Path != "acme/tv" {
		t.Fatalf("referencia: %#v ok=%v", ref, ok)
	}
	cands, err := g.ListRepository(context.Background(), ref, TreeLimits{MaxFiles: 10, MaxPages: 3, MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("ListRepository: %v", err)
	}
	if len(pages) != 2 || pages[0] != "1" || pages[1] != "2" {
		t.Fatalf("páginas: %v", pages)
	}
	if len(cands) != 2 {
		t.Fatalf("candidatos: %#v", cands)
	}
	if cands[0].Title != "acme/tv:a.m3u" || cands[1].Title != "acme/tv:lists/b.m3u8" {
		t.Fatalf("orden determinista: %#v", cands)
	}
	if want := srv.URL + "/acme/tv/-/raw/HEAD/a.m3u"; cands[0].URL != want {
		t.Fatalf("URL raw: %q, se esperaba %q", cands[0].URL, want)
	}
}

// T-TREE-04: un árbol inaccesible se informa como error del proveedor; el run cae
// de vuelta al rastreo HTML del candidato en lugar de perderlo.
func TestGitHubListRepositoryError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "no", http.StatusNotFound)
	}))
	defer srv.Close()

	g := NewGitHub(GitHubOptions{BaseURL: srv.URL, RawBaseURL: srv.URL, Fetcher: testFetcher()})
	_, err := g.ListRepository(context.Background(), RepositoryRef{Host: "github.com", Path: "acme/tv"},
		TreeLimits{MaxFiles: 10, MaxBytes: 1 << 20})
	if err == nil {
		t.Fatal("se esperaba error")
	}
	ce := asContractError(err)
	if ce == nil || ce.Class != contract.ClassHTTPStatus || ce.Retryable {
		t.Fatalf("error tipado: %#v", ce)
	}
}

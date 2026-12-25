package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"scanneriptv/internal/contract"
)

// RepositoryRef identifica la raíz de un repositorio público que puede expandirse a
// las listas que contiene. Es una referencia, nunca un canal ni un documento.
type RepositoryRef struct {
	Host string // host normalizado, p. ej. "github.com"
	Path string // ruta del repositorio: "owner/repo"
	Ref  string // referencia opcional (rama/tag); vacío = HEAD
}

// TreeLimits acota la expansión del árbol de un repositorio. Los valores cero toman
// los defaults seguros de normalizeTreeLimits.
type TreeLimits struct {
	MaxFiles int
	MaxPages int
	MaxBytes int64
	// MaxCandidateBytes descarta blobs cuyo tamaño declarado por el proveedor supere
	// este tope. 0 significa que no se filtra por metadato: el techo de documento se
	// sigue aplicando al descargar. Un blob sin tamaño declarado se conserva y decide
	// el límite de descarga.
	MaxCandidateBytes int64
}

// RepositoryLister expande un candidato que es la raíz de un repositorio a los
// candidatos de lista raw que contiene. Un proveedor que la implementa permite que el
// motor llegue a un M3U real sin rastrear la página HTML del repositorio.
type RepositoryLister interface {
	RepositoryRef(rawURL string) (RepositoryRef, bool)
	ListRepository(ctx context.Context, ref RepositoryRef, limits TreeLimits) ([]Candidate, error)
}

const (
	defaultGitHubRawBase = "https://raw.githubusercontent.com"
	defaultGitLabRawBase = "https://gitlab.com"
	treeDefaultMaxFiles  = 200
	treeDefaultMaxBytes  = 8 << 20
)

// playlistSuffixes son extensiones que se priorizan al ordenar candidatos de un
// árbol. La extensión es solo una pista de orden y KindHint: el tipo real lo decide
// la extracción por contenido y cabeceras. También se seleccionan blobs sin
// extensión o con extensión ajena dentro de MaxFiles: una lista puede llamarse
// `lista`, `catalogo.txt` o llegar con MIME incorrecto. Cada blob seleccionado se
// descarga acotado por max_document_bytes y su contenido decide si es lista,
// manifiesto, HTML, JSON no soportado, binario o truncado.
var playlistSuffixes = []string{".m3u", ".m3u8"}

func isPlaylistPath(p string) bool {
	lp := strings.ToLower(p)
	for _, s := range playlistSuffixes {
		if strings.HasSuffix(lp, s) {
			return true
		}
	}
	return false
}

func normalizeTreeLimits(l TreeLimits) TreeLimits {
	if l.MaxFiles <= 0 {
		l.MaxFiles = treeDefaultMaxFiles
	}
	if l.MaxPages <= 0 {
		// Las páginas se derivan del tope configurado de archivos (100 entradas por
		// página): no hay un tope fijo escondido en la ruta de producción.
		l.MaxPages = (l.MaxFiles + 99) / 100
		if l.MaxPages < 1 {
			l.MaxPages = 1
		}
	}
	if l.MaxBytes <= 0 {
		l.MaxBytes = treeDefaultMaxBytes
	}
	return l
}

// repositoryBlob es un archivo candidato del árbol con el tamaño declarado por el
// proveedor cuando lo informa (sizeKnown=false en GitLab si no viene).
type repositoryBlob struct {
	Path      string
	Size      int64
	SizeKnown bool
}

// orderBlobs ordena de forma determinista: primero por profundidad de ruta (raíz
// antes que subdirectorio), luego por ruta en minúsculas y por último por la ruta
// original. Se usa tanto dentro de cada grupo como para el conjunto final.
func orderBlobs(blobs []repositoryBlob) {
	sort.SliceStable(blobs, func(i, j int) bool {
		di, dj := strings.Count(blobs[i].Path, "/"), strings.Count(blobs[j].Path, "/")
		if di != dj {
			return di < dj
		}
		li, lj := strings.ToLower(blobs[i].Path), strings.ToLower(blobs[j].Path)
		if li != lj {
			return li < lj
		}
		return blobs[i].Path < blobs[j].Path
	})
}

// selectRepositoryBlobs selecciona los candidatos de un árbol sin depender solo de
// la extensión. Los blobs con extensión de lista se ordenan primero (para no ser
// desplazados por archivos auxiliares cuando el tope es pequeño) y el resto se
// conserva por orden determinista para que la detección por contenido decida.
// Descarta blobs cuyo tamaño declarado supere maxCandidateBytes (si se conoce) y
// aplica MaxFiles como cota dura de descargas/ candidatos. Nunca descarga nada por sí
// mismo: la cota de bytes de cada descarga la aplica el crawler/extractor.
func selectRepositoryBlobs(blobs []repositoryBlob, limits TreeLimits) []repositoryBlob {
	prioritized := make([]repositoryBlob, 0, len(blobs))
	others := make([]repositoryBlob, 0, len(blobs))
	for _, b := range blobs {
		if b.Path == "" {
			continue
		}
		if limits.MaxCandidateBytes > 0 && b.SizeKnown && b.Size > limits.MaxCandidateBytes {
			continue
		}
		if isPlaylistPath(b.Path) {
			prioritized = append(prioritized, b)
		} else {
			others = append(others, b)
		}
	}
	orderBlobs(prioritized)
	orderBlobs(others)
	kept := append(prioritized, others...)
	if limits.MaxFiles > 0 && len(kept) > limits.MaxFiles {
		kept = kept[:limits.MaxFiles]
	}
	return kept
}

func refOrDefault(ref string) string {
	if strings.TrimSpace(ref) == "" {
		return "HEAD"
	}
	return ref
}

// escapedPath escapa una ruta preservando las barras: "a/b c.m3u" → "a/b%20c.m3u".
func escapedPath(p string) string {
	return (&url.URL{Path: p}).EscapedPath()
}

// repositoryRefFrom valida que rawURL sea exactamente la raíz de un repositorio del
// host esperado (owner/repo, sin subpáginas) y devuelve su forma canónica.
func repositoryRefFrom(rawURL string, hosts ...string) (RepositoryRef, bool) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return RepositoryRef{}, false
	}
	host := strings.ToLower(u.Hostname())
	allowed := false
	for _, h := range hosts {
		if host == h {
			allowed = true
			break
		}
	}
	if !allowed {
		return RepositoryRef{}, false
	}
	trimmed := strings.Trim(u.Path, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return RepositoryRef{}, false
	}
	repo := strings.TrimSuffix(parts[1], ".git")
	if repo == "" {
		return RepositoryRef{}, false
	}
	return RepositoryRef{Host: host, Path: parts[0] + "/" + repo}, true
}

// RepositoryRef reconoce la raíz de un repositorio de GitHub. Una subpágina del
// repositorio (por ejemplo /tree/main/x) no es la raíz y no se expande.
func (g *GitHub) RepositoryRef(rawURL string) (RepositoryRef, bool) {
	return repositoryRefFrom(rawURL, "github.com", "www.github.com")
}

// ListRepository consulta el árbol recursivo de GitHub y devuelve las listas como
// candidatos raw. Si GitHub trunca el árbol, usa lo recibido: el tope de archivos ya
// acota el resultado.
func (g *GitHub) ListRepository(ctx context.Context, ref RepositoryRef, limits TreeLimits) ([]Candidate, error) {
	limits = normalizeTreeLimits(limits)
	if err := ctx.Err(); err != nil {
		return nil, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
	}
	refName := refOrDefault(ref.Ref)
	endpoint := fmt.Sprintf("%s/repos/%s/git/trees/%s?recursive=1",
		g.baseURL, escapedPath(ref.Path), url.PathEscape(refName))
	resp, err := g.doGet(ctx, contract.FetchRequest{
		URL:      endpoint,
		Headers:  contract.HTTPHeaders{UserAgent: g.userAgent},
		MaxBytes: limits.MaxBytes + 1,
	})
	if err != nil {
		g.degrade()
		return nil, err
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, limits.MaxBytes+1))
	if rerr != nil {
		g.degrade()
		return nil, bodyReadError(rerr)
	}
	if int64(len(body)) > limits.MaxBytes {
		g.degrade()
		return nil, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
			fmt.Sprintf("árbol mayor que %d bytes", limits.MaxBytes), nil)
	}
	var parsed struct {
		Truncated bool `json:"truncated"`
		Tree      []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		g.degrade()
		return nil, NewError(contract.ClassFormat, "provider", "json.invalid", false,
			"árbol del repositorio no interpretable", nil)
	}
	g.mu.Lock()
	g.parsed++
	g.mu.Unlock()
	blobs := make([]repositoryBlob, 0, len(parsed.Tree))
	for _, t := range parsed.Tree {
		if t.Type == "blob" {
			blobs = append(blobs, repositoryBlob{Path: t.Path, Size: t.Size, SizeKnown: t.Size > 0})
		}
	}
	return g.playlistCandidates(ref, refName, selectRepositoryBlobs(blobs, limits)), nil
}

func (g *GitHub) playlistCandidates(ref RepositoryRef, refName string, blobs []repositoryBlob) []Candidate {
	base := strings.TrimRight(g.rawBaseURL, "/")
	out := make([]Candidate, 0, len(blobs))
	for i, b := range blobs {
		p := b.Path
		raw := base + "/" + escapedPath(ref.Path) + "/" + url.PathEscape(refName) + "/" + escapedPath(p)
		hint := contract.KindUnknown
		if isPlaylistPath(p) {
			hint = contract.KindPlaylistM3U
		}
		out = append(out, Candidate{
			URL:      raw,
			Title:    ref.Path + ":" + p,
			KindHint: hint,
			Provider: g.id,
			Rank:     i,
		})
	}
	return out
}

// RepositoryRef reconoce la raíz de un repositorio de GitLab. Una subpágina no se
// expande.
func (g *GitLab) RepositoryRef(rawURL string) (RepositoryRef, bool) {
	return repositoryRefFrom(rawURL, "gitlab.com", "www.gitlab.com")
}

// ListRepository recorre el árbol paginado de GitLab (X-Next-Page) y devuelve las
// listas como candidatos raw. No asume una sola página.
func (g *GitLab) ListRepository(ctx context.Context, ref RepositoryRef, limits TreeLimits) ([]Candidate, error) {
	limits = normalizeTreeLimits(limits)
	if err := ctx.Err(); err != nil {
		return nil, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
	}
	refName := refOrDefault(ref.Ref)
	project := url.PathEscape(ref.Path)
	blobs := make([]repositoryBlob, 0, limits.MaxFiles)
	page := 1
	for {
		if err := ctx.Err(); err != nil {
			return nil, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
		}
		endpoint := fmt.Sprintf("%s/api/v4/projects/%s/repository/tree?recursive=true&per_page=100&page=%d&ref=%s",
			g.baseURL, project, page, url.QueryEscape(refName))
		resp, err := g.doGet(ctx, contract.FetchRequest{
			URL:      endpoint,
			Headers:  contract.HTTPHeaders{UserAgent: g.userAgent},
			MaxBytes: limits.MaxBytes + 1,
		})
		if err != nil {
			g.degrade()
			return nil, err
		}
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, limits.MaxBytes+1))
		resp.Body.Close()
		if rerr != nil {
			g.degrade()
			return nil, bodyReadError(rerr)
		}
		if int64(len(body)) > limits.MaxBytes {
			g.degrade()
			return nil, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
				fmt.Sprintf("página de árbol mayor que %d bytes", limits.MaxBytes), nil)
		}
		var entries []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Size int64  `json:"size"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			g.degrade()
			return nil, NewError(contract.ClassFormat, "provider", "json.invalid", false,
				"árbol del repositorio no interpretable", nil)
		}
		g.mu.Lock()
		g.parsed++
		g.mu.Unlock()
		for _, e := range entries {
			if e.Type == "blob" {
				blobs = append(blobs, repositoryBlob{Path: e.Path, Size: e.Size, SizeKnown: e.Size > 0})
			}
		}
		next := strings.TrimSpace(resp.Header.Get("X-Next-Page"))
		if next == "" || page >= limits.MaxPages {
			break
		}
		n, err := strconv.Atoi(next)
		if err != nil || n <= 0 || n == page {
			break
		}
		page = n
	}
	return g.playlistCandidates(ref, refName, selectRepositoryBlobs(blobs, limits)), nil
}

func (g *GitLab) playlistCandidates(ref RepositoryRef, refName string, blobs []repositoryBlob) []Candidate {
	base := strings.TrimRight(g.rawBaseURL, "/")
	out := make([]Candidate, 0, len(blobs))
	for i, b := range blobs {
		p := b.Path
		raw := base + "/" + escapedPath(ref.Path) + "/-/raw/" + url.PathEscape(refName) + "/" + escapedPath(p)
		hint := contract.KindUnknown
		if isPlaylistPath(p) {
			hint = contract.KindPlaylistM3U
		}
		out = append(out, Candidate{
			URL:      raw,
			Title:    ref.Path + ":" + p,
			KindHint: hint,
			Provider: g.id,
			Rank:     i,
		})
	}
	return out
}

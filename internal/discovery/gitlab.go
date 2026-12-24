package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// GitLab busca proyectos públicos con la API oficial de GitLab. Es un proveedor
// independiente de GitHub: no comparte índice, cuota ni credenciales. No usa scraping
// ni tokens; un token opcional solo podría llegar por variable de entorno, nunca por
// flag, y esta implementación no lo requiere.
type GitLab struct {
	mu         sync.Mutex
	id         ProviderID
	baseURL    string
	rawBaseURL string
	fetcher    contract.Fetcher
	userAgent  string
	maxBytes   int64
	status     ProviderStatus
	quota      QuotaState
	exhausted  bool
	retry      retryState
	downloads  int
	parsed     int
}

// GitLabOptions configura el proveedor. BaseURL y Fetcher permiten un servidor local
// en pruebas; en producción ambos quedan en sus defaults.
type GitLabOptions struct {
	BaseURL    string
	RawBaseURL string
	Fetcher    contract.Fetcher
	UserAgent  string
	MaxBytes   int64
	// Settings lleva los límites configurables de red y reintento. Cero toma los
	// defaults documentados; el CLI inyecta `discovery.*`.
	Settings ProviderSettings
}

// NewGitLab construye el proveedor.
func NewGitLab(opt GitLabOptions) *GitLab {
	if opt.BaseURL == "" {
		opt.BaseURL = "https://gitlab.com"
	}
	if opt.RawBaseURL == "" {
		opt.RawBaseURL = defaultGitLabRawBase
	}
	if opt.UserAgent == "" {
		opt.UserAgent = transport.DefaultUserAgent
	}
	if opt.MaxBytes <= 0 {
		opt.MaxBytes = 1 << 20
	}
	if opt.Fetcher == nil {
		opt.Fetcher = transport.New(providerTransportSettings(opt.Settings, opt.UserAgent))
	}
	return &GitLab{
		id:         "gitlab",
		baseURL:    strings.TrimRight(opt.BaseURL, "/"),
		rawBaseURL: strings.TrimRight(opt.RawBaseURL, "/"),
		fetcher:    opt.Fetcher,
		userAgent:  opt.UserAgent,
		maxBytes:   opt.MaxBytes,
		status:     StatusEnabled,
		retry:      newRetryState(opt.Settings),
	}
}

func (g *GitLab) ID() ProviderID              { return g.id }
func (g *GitLab) Capabilities() CapabilitySet { return CapRepository }

// Status informa el estado operativo observado en este run.
func (g *GitLab) Status() ProviderStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

// Close no mantiene recursos propios.
func (g *GitLab) Close() error { return nil }

// Downloads cuenta las respuestas 2xx obtenidas de la API o de contenido público.
func (g *GitLab) Downloads() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.downloads
}

// DocsParsed cuenta las respuestas JSON interpretadas correctamente.
func (g *GitLab) DocsParsed() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.parsed
}

// QuotaExhausted informa si el proveedor agotó su cuota en este run.
func (g *GitLab) QuotaExhausted() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.exhausted
}

// Quota devuelve la última cuota observada.
func (g *GitLab) Quota() QuotaState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.quota
}

type gitlabSearchResponse []struct {
	WebURL          string `json:"web_url"`
	PathWithNS      string `json:"path_with_namespace"`
	Description     string `json:"description"`
	DefaultBranch   string `json:"default_branch"`
	VisibilityLevel int    `json:"visibility_level"`
}

// SearchRepositories consulta /api/v4/projects. Respeta la cuota observada: con cuota
// agotada no emite ninguna solicitud nueva en el run.
func (g *GitLab) SearchRepositories(ctx context.Context, q Query, page Page) (ResultPage, error) {
	if err := ctx.Err(); err != nil {
		return ResultPage{}, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
	}
	g.mu.Lock()
	if g.exhausted {
		g.mu.Unlock()
		return ResultPage{}, NewError(contract.ClassLimit, "provider", "quota.exhausted", false,
			"cuota del proveedor agotada en este run", nil)
	}
	limit := g.maxBytes
	ua := g.userAgent
	g.mu.Unlock()

	if limit <= 0 {
		limit = 1 << 20
	}
	if q.Budget.MaxBytes > 0 && q.Budget.MaxBytes < limit {
		limit = q.Budget.MaxBytes
	}
	num := page.Number
	if num <= 0 {
		num = 1
	}
	perPage := q.PageSize
	if perPage <= 0 {
		perPage = q.MaxResults
	}
	if perPage <= 0 {
		perPage = 30
	}
	if perPage > 100 {
		perPage = 100
	}
	u := fmt.Sprintf("%s/api/v4/projects?search=%s&per_page=%d&page=%d&order_by=star_count&sort=desc",
		g.baseURL, url.QueryEscape(q.Text), perPage, num)

	req := contract.FetchRequest{
		URL:      u,
		Headers:  contract.HTTPHeaders{UserAgent: ua},
		MaxBytes: limit,
	}
	resp, err := g.doGet(ctx, req)
	if err != nil {
		g.degrade()
		return ResultPage{}, err
	}
	defer resp.Body.Close()

	body, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if rerr != nil {
		g.degrade()
		return ResultPage{}, bodyReadError(rerr)
	}
	if int64(len(body)) > limit {
		g.degrade()
		return ResultPage{}, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
			fmt.Sprintf("respuesta mayor que %d bytes", limit), nil)
	}
	var parsed gitlabSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		g.degrade()
		return ResultPage{}, NewError(contract.ClassFormat, "provider", "json.invalid", false,
			"respuesta del proveedor no interpretable", nil)
	}
	g.mu.Lock()
	g.parsed++
	g.mu.Unlock()

	queryID := q.ID
	if queryID == "" {
		queryID = QueryIDFor(g.id, q)
	}
	out := ResultPage{Quota: g.Quota()}
	out.Candidates = make([]Candidate, 0, len(parsed))
	for i, it := range parsed {
		out.Candidates = append(out.Candidates, Candidate{
			URL:      it.WebURL,
			Title:    it.PathWithNS,
			Snippet:  it.Description,
			KindHint: contract.KindUnknown,
			Provider: g.id,
			QueryID:  queryID,
			Rank:     i,
		})
	}
	maxPages := q.Budget.MaxPages
	if len(parsed) == perPage && (maxPages == 0 || num < maxPages) {
		out.Next = &Page{Number: num + 1}
	}
	return out, nil
}

// doGet ejecuta una solicitud con la política de reintentos única del proveedor y
// observa la cuota en cada respuesta, incluidas las no-2xx.
func (g *GitLab) doGet(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	get := func(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
		resp, err := g.fetch(ctx, req)
		if err == nil {
			g.observeQuota(resp.Header)
		}
		return resp, err
	}
	return doProviderGet(ctx, &g.retry, get, req, func(resp *contract.FetchResponse) error {
		return g.statusError(resp)
	})
}

func (g *GitLab) fetch(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	var resp *contract.FetchResponse
	var err error
	if d, ok := g.fetcher.(interface {
		GetDetailed(context.Context, contract.FetchRequest) (*contract.FetchResponse, error)
	}); ok {
		resp, err = d.GetDetailed(ctx, req)
	} else {
		resp, err = g.fetcher.Get(ctx, req)
	}
	if err == nil && resp != nil && resp.Status >= 200 && resp.Status < 300 {
		g.mu.Lock()
		g.downloads++
		g.mu.Unlock()
	}
	return resp, err
}

// observeQuota registra la cuota de GitLab (`RateLimit-*`, con reset en segundos
// epoch) cuando el servidor la declara.
func (g *GitLab) observeQuota(h http.Header) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v := h.Get("RateLimit-Limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			g.quota.Limit = n
		}
	}
	if v := h.Get("RateLimit-Remaining"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			g.quota.Remaining = n
			if n == 0 {
				g.quota.Exhausted = true
				g.exhausted = true
				g.status = StatusDegraded
			}
		}
	}
	if v := h.Get("RateLimit-Reset"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			g.quota.ResetAt = time.Unix(n, 0).UTC()
		}
	}
}

func (g *GitLab) statusError(resp *contract.FetchResponse) *contract.Error {
	code := fmt.Sprintf("http.%d", resp.Status)
	switch resp.Status {
	case 401:
		return NewError(contract.ClassAuth, "provider", code, false, "autorización rechazada", nil)
	case 403:
		// GitLab señala throttling con 429, no con 403. Un 403 es acceso denegado
		// (proyecto privado/borrado o bloqueo), no cuota: no agota el proveedor.
		if resp.Header.Get("RateLimit-Remaining") == "0" {
			g.mu.Lock()
			g.exhausted = true
			g.quota.Exhausted = true
			g.mu.Unlock()
			return NewError(contract.ClassLimit, "provider", "quota.rate_limited", false,
				"límite de tasa del proveedor agotado", nil)
		}
		return NewError(contract.ClassAuth, "provider", code, false, "autorización rechazada", nil)
	case 429:
		g.mu.Lock()
		g.exhausted = true
		g.quota.Exhausted = true
		g.mu.Unlock()
		return NewError(contract.ClassLimit, "provider", code, false, "límite de tasa del proveedor", nil)
	}
	if resp.Status >= 500 {
		return NewError(contract.ClassHTTPStatus, "provider", code, true, "error del proveedor", nil)
	}
	return NewError(contract.ClassHTTPStatus, "provider", code, false, "status no reintentable", nil)
}

func (g *GitLab) degrade() {
	g.mu.Lock()
	g.status = StatusDegraded
	g.mu.Unlock()
}

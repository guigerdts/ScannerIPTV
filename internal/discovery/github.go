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

// GitHub busca repositorios públicos con la API oficial. Es un proveedor
// implementado con pruebas de Nivel 1–4; no es operativo hasta una prueba real
// autorizada (02 §5.1, A-D1). Nunca usa scraping HTML ni credenciales.
type GitHub struct {
	mu        sync.Mutex
	id        ProviderID
	baseURL   string
	fetcher   contract.Fetcher
	userAgent string
	maxBytes  int64
	status    ProviderStatus
	quota     QuotaState
	exhausted bool
}

// GitHubOptions configura el proveedor. BaseURL y Fetcher permiten un servidor local
// en pruebas; en producción ambos quedan en sus defaults.
type GitHubOptions struct {
	BaseURL   string
	Fetcher   contract.Fetcher
	UserAgent string
	MaxBytes  int64
}

// NewGitHub construye el proveedor.
func NewGitHub(opt GitHubOptions) *GitHub {
	if opt.BaseURL == "" {
		opt.BaseURL = "https://api.github.com"
	}
	if opt.UserAgent == "" {
		opt.UserAgent = transport.DefaultUserAgent
	}
	if opt.MaxBytes <= 0 {
		opt.MaxBytes = 1 << 20
	}
	if opt.Fetcher == nil {
		opt.Fetcher = transport.New(transport.Settings{
			DNS:          3 * time.Second,
			Connect:      5 * time.Second,
			TLS:          5 * time.Second,
			Read:         10 * time.Second,
			MaxRedirects: 3,
			UserAgent:    opt.UserAgent,
		})
	}
	return &GitHub{
		id:        "github",
		baseURL:   strings.TrimRight(opt.BaseURL, "/"),
		fetcher:   opt.Fetcher,
		userAgent: opt.UserAgent,
		maxBytes:  opt.MaxBytes,
		status:    StatusEnabled,
	}
}

func (g *GitHub) ID() ProviderID              { return g.id }
func (g *GitHub) Capabilities() CapabilitySet { return CapRepository }

// Status informa el estado operativo observado en este run.
func (g *GitHub) Status() ProviderStatus {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.status
}

// Close no mantiene recursos propios.
func (g *GitHub) Close() error { return nil }

// QuotaExhausted informa si el proveedor agotó su cuota en este run.
func (g *GitHub) QuotaExhausted() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.exhausted
}

// Quota devuelve la última cuota observada.
func (g *GitHub) Quota() QuotaState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.quota
}

type githubSearchResponse struct {
	TotalCount        int  `json:"total_count"`
	IncompleteResults bool `json:"incomplete_results"`
	Items             []struct {
		HTMLURL     string `json:"html_url"`
		FullName    string `json:"full_name"`
		Description string `json:"description"`
	} `json:"items"`
}

// SearchRepositories consulta /search/repositories. Respeta la cuota observada: con
// cuota agotada no emite ninguna solicitud nueva en el run.
func (g *GitHub) SearchRepositories(ctx context.Context, q Query, page Page) (ResultPage, error) {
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
	perPage := q.MaxResults
	if perPage <= 0 {
		perPage = 30
	}
	if perPage > 100 {
		perPage = 100
	}
	u := fmt.Sprintf("%s/search/repositories?q=%s&per_page=%d&page=%d",
		g.baseURL, url.QueryEscape(q.Text), perPage, num)

	req := contract.FetchRequest{
		URL:      u,
		Headers:  contract.HTTPHeaders{UserAgent: ua},
		MaxBytes: limit,
	}
	resp, err := g.fetch(ctx, req)
	if err != nil {
		g.degrade()
		return ResultPage{}, classifyProviderError(err)
	}
	defer resp.Body.Close()

	g.observeQuota(resp.Header)
	if resp.Status >= 400 {
		g.degrade()
		return ResultPage{}, g.statusError(resp)
	}

	body, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if rerr != nil {
		g.degrade()
		return ResultPage{}, NewError(contract.ClassConnect, "provider", "body.incomplete", true,
			"cuerpo de respuesta incompleto", rerr)
	}
	if int64(len(body)) > limit {
		g.degrade()
		return ResultPage{}, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
			fmt.Sprintf("respuesta mayor que %d bytes", limit), nil)
	}
	var parsed githubSearchResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		g.degrade()
		return ResultPage{}, NewError(contract.ClassFormat, "provider", "json.invalid", false,
			"respuesta del proveedor no interpretable", nil)
	}

	queryID := q.ID
	if queryID == "" {
		queryID = QueryIDFor(g.id, q)
	}
	out := ResultPage{
		Partial: parsed.IncompleteResults,
		Quota:   g.Quota(),
	}
	out.Candidates = make([]Candidate, 0, len(parsed.Items))
	for i, it := range parsed.Items {
		out.Candidates = append(out.Candidates, Candidate{
			URL:      it.HTMLURL,
			Title:    it.FullName,
			Snippet:  it.Description,
			KindHint: contract.KindUnknown,
			Provider: g.id,
			QueryID:  queryID,
			Rank:     i,
		})
	}
	maxPages := q.Budget.MaxPages
	if len(parsed.Items) == perPage && (maxPages == 0 || num < maxPages) {
		out.Next = &Page{Number: num + 1}
	}
	return out, nil
}

// fetch usa GetDetailed cuando el transporte lo ofrece (para leer X-RateLimit en
// respuestas 4xx) y cae a Get en cualquier otro contrato.Fetcher.
func (g *GitHub) fetch(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	if d, ok := g.fetcher.(interface {
		GetDetailed(context.Context, contract.FetchRequest) (*contract.FetchResponse, error)
	}); ok {
		return d.GetDetailed(ctx, req)
	}
	return g.fetcher.Get(ctx, req)
}

// observeQuota registra límites y agotamiento a partir de las cabeceras oficiales.
func (g *GitHub) observeQuota(h http.Header) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if v := h.Get("X-RateLimit-Limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			g.quota.Limit = n
		}
	}
	if v := h.Get("X-RateLimit-Remaining"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			g.quota.Remaining = n
			if n == 0 {
				g.quota.Exhausted = true
				g.exhausted = true
				g.status = StatusDegraded
			}
		}
	}
	if v := h.Get("X-RateLimit-Reset"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			g.quota.ResetAt = time.Unix(n, 0).UTC()
		}
	}
}

// statusError traduce el status de una respuesta no-2xx según 02 §4.
func (g *GitHub) statusError(resp *contract.FetchResponse) *contract.Error {
	code := fmt.Sprintf("http.%d", resp.Status)
	switch resp.Status {
	case 401:
		return NewError(contract.ClassAuth, "provider", code, false, "autorización rechazada", nil)
	case 403:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" {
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

// classifyProviderError normaliza la clase de errores del transporte: 429 es cuota
// (limit, no reintentable) y el resto conserva su clase.
func classifyProviderError(err error) error {
	if err == nil {
		return nil
	}
	if ce, ok := err.(*contract.Error); ok {
		if ce.Code == "http.429" {
			ce.Class = contract.ClassLimit
			ce.Retryable = false
		}
		return ce
	}
	return err
}

func (g *GitHub) degrade() {
	g.mu.Lock()
	g.status = StatusDegraded
	g.mu.Unlock()
}

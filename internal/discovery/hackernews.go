package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sync"
	"time"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// HackerNews descubre referencias compartidas en Hacker News mediante la API
// pública de búsqueda de Algolia (hn.algolia.com/api/v1/search). No usa
// credenciales, no scrapea HTML y no elude controles: el endpoint es una API
// documentada y su robots.txt no impone restricciones. Cada hit aporta una URL
// pública verificable; la relevancia se decide después con evidencia real.
type HackerNews struct {
	mu        sync.Mutex
	id        ProviderID
	baseURL   string
	fetcher   contract.Fetcher
	userAgent string
	maxBytes  int64
	status    ProviderStatus
	retry     retryState
	downloads int
	parsed    int
}

type HackerNewsOptions struct {
	BaseURL   string
	Fetcher   contract.Fetcher
	UserAgent string
	MaxBytes  int64
	Settings  ProviderSettings
}

func NewHackerNews(opt HackerNewsOptions) *HackerNews {
	if opt.BaseURL == "" {
		opt.BaseURL = "https://hn.algolia.com"
	}
	if opt.Fetcher == nil {
		opt.Fetcher = transport.New(providerTransportSettings(opt.Settings, opt.UserAgent))
	}
	return &HackerNews{
		id: "hn", baseURL: opt.BaseURL, fetcher: opt.Fetcher, userAgent: opt.UserAgent,
		maxBytes: opt.MaxBytes, status: StatusEnabled, retry: newRetryState(opt.Settings),
	}
}

func (h *HackerNews) ID() ProviderID              { return h.id }
func (h *HackerNews) Capabilities() CapabilitySet { return CapSearch }
func (h *HackerNews) Status() ProviderStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status
}
func (h *HackerNews) Close() error { return nil }

// Downloads cuenta las respuestas 2xx del endpoint de búsqueda pública.
func (h *HackerNews) Downloads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.downloads
}

// DocsParsed cuenta las respuestas JSON interpretadas correctamente.
func (h *HackerNews) DocsParsed() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.parsed
}

type hnResponse struct {
	Hits []struct {
		Title      string `json:"title"`
		StoryTitle string `json:"story_title"`
		URL        string `json:"url"`
		ObjectID   string `json:"objectID"`
	} `json:"hits"`
	NbHits  int `json:"nbHits"`
	NbPages int `json:"nbPages"`
	Page    int `json:"page"`
}

func (h *HackerNews) Search(ctx context.Context, q Query, page Page) (ResultPage, error) {
	if err := ctx.Err(); err != nil {
		return ResultPage{}, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
	}
	h.mu.Lock()
	if h.status != StatusEnabled {
		h.mu.Unlock()
		return ResultPage{StopReason: "provider.disabled"}, NewError(contract.ClassLimit, "provider", "provider.disabled", false, "proveedor no disponible", nil)
	}
	ua, limit := h.userAgent, h.maxBytes
	h.mu.Unlock()
	if limit <= 0 {
		limit = 1 << 20
	}
	if q.Budget.MaxBytes > 0 && q.Budget.MaxBytes < limit {
		limit = q.Budget.MaxBytes
	}
	// La API de Algolia usa páginas 0-based; Page.Number del motor es 1-based.
	index := page.Number - 1
	if index < 0 {
		index = 0
	}
	perPage := firstNonZero(q.PageSize, q.MaxResults, 20)
	if perPage > 100 {
		perPage = 100
	}
	// La API de Algolia usa `query`, no `q`: con `q` responde 400.
	endpoint := fmt.Sprintf("%s/api/v1/search?query=%s&tags=story&hitsPerPage=%d&page=%d",
		h.baseURL, url.QueryEscape(q.Text), perPage, index)
	get := func(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
		if d, ok := h.fetcher.(interface {
			GetDetailed(context.Context, contract.FetchRequest) (*contract.FetchResponse, error)
		}); ok {
			return d.GetDetailed(ctx, req)
		}
		return h.fetcher.Get(ctx, req)
	}
	resp, err := doProviderGet(ctx, &h.retry, get,
		contract.FetchRequest{URL: endpoint, Headers: contract.HTTPHeaders{UserAgent: ua}, MaxBytes: limit + 1},
		hnStatusError)
	if err != nil {
		h.degrade()
		return ResultPage{StopReason: "provider_error"}, err
	}
	h.mu.Lock()
	h.downloads++
	h.mu.Unlock()
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if rerr != nil {
		h.degrade()
		return ResultPage{StopReason: "read_error"}, bodyReadError(rerr)
	}
	if int64(len(body)) > limit {
		h.degrade()
		return ResultPage{StopReason: "limit.bytes"}, NewError(contract.ClassLimit, "provider", "limit.bytes", false, "respuesta mayor que el límite", nil)
	}
	var parsed hnResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		h.degrade()
		return ResultPage{StopReason: "json.invalid"}, NewError(contract.ClassFormat, "provider", "json.invalid", false, "respuesta no interpretable", nil)
	}
	h.mu.Lock()
	h.parsed++
	h.mu.Unlock()
	queryID := q.ID
	if queryID == "" {
		queryID = QueryIDFor(h.id, q)
	}
	cands := make([]Candidate, 0, len(parsed.Hits))
	for i, hit := range parsed.Hits {
		raw := hit.URL
		if raw == "" {
			continue // Ask HN sin URL: no hay referencia que seguir.
		}
		u, perr := url.Parse(raw)
		if perr != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		title := hit.Title
		if title == "" {
			title = hit.StoryTitle
		}
		cands = append(cands, Candidate{
			URL: raw, Title: title, Snippet: "hacker_news:" + hit.ObjectID,
			KindHint: contract.KindUnknown, Provider: h.id, QueryID: queryID, Rank: i,
		})
	}
	out := ResultPage{
		Candidates: cands,
		SourceEvidence: []SourceEvidence{{
			Provider: h.id, QueryID: queryID, Reference: contract.Redact(endpoint),
			Fingerprint: contract.Fingerprint(endpoint), ObservedAt: time.Now().UTC().Format(time.RFC3339),
		}},
	}
	if index+1 < parsed.NbPages && (q.Budget.MaxPages == 0 || index+1 < q.Budget.MaxPages) {
		out.Next = &Page{Number: index + 2}
	} else if q.Budget.MaxPages > 0 && index+1 >= q.Budget.MaxPages {
		out.StopReason = "max_pages"
	} else {
		out.StopReason = "exhausted"
	}
	return out, nil
}

func (h *HackerNews) degrade() {
	h.mu.Lock()
	if h.status == StatusEnabled {
		h.status = StatusDegraded
	}
	h.mu.Unlock()
}

func hnStatusError(resp *contract.FetchResponse) error {
	switch resp.Status {
	case 429:
		return NewError(contract.ClassLimit, "provider", "quota.exhausted", false, "cuota agotada", nil)
	case 401, 403:
		return NewError(contract.ClassAuth, "provider", "access.forbidden", false, "acceso no autorizado", nil)
	}
	if resp.Status >= 500 {
		return NewError(contract.ClassHTTPStatus, "provider", fmt.Sprintf("http.%d", resp.Status), true, "error del servidor", nil)
	}
	if resp.Status >= 400 {
		return NewError(contract.ClassHTTPStatus, "provider", fmt.Sprintf("http.%d", resp.Status), false, "respuesta no 2xx", nil)
	}
	return nil
}

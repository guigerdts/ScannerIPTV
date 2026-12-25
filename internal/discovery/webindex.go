package discovery

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// PublicIPTVIndexURL es el índice público canónico de iptv-org, alojado en
// GitHub Pages con robots.txt que permite el acceso. Es un catálogo público
// operativo, no una URL que el usuario deba proporcionar manualmente.
const PublicIPTVIndexURL = "https://iptv-org.github.io/iptv/index.m3u"

// WebIndex descubre candidatos en superficies web públicas configuradas
// explícitamente: directorios, páginas, blogs, foros y catálogos que exponen
// listas enlazadas. No hace scraping de motores de búsqueda ni elude controles:
// consulta solo índices autorizados, respeta robots.txt y Retry-After, y usa el
// transporte con las mismas garantías SSRF que el resto del producto.
type WebIndex struct {
	mu        sync.Mutex
	id        ProviderID
	indexes   []string
	searchTpl string
	cap       CapabilitySet
	allowed   []string
	fetcher   contract.Fetcher
	userAgent string
	maxBytes  int64
	status    ProviderStatus
	retry     retryState
	now       func() time.Time
	robots    map[string]cachedRobots
	robotsTTL time.Duration
	exhausted bool
	// Requisito de activación que este adaptador declara en el inventario.
	requirementKey         string
	requirementDescription string
	readyWithConfiguration bool
	// Caché por corrida: una descarga física se reutiliza entre consultas del
	// mismo índice; el documento procesado se cuenta por separado.
	docCache  map[string]cachedIndexDocument
	extCache  map[string]ExtractionResult
	downloads int
	processed int
}

type cachedIndexDocument struct {
	body        []byte
	contentType string
	finalURL    string
}

type cachedRobots struct {
	policy  *Robots
	denyAll bool
	at      time.Time
	last    time.Time
}

// WebIndexOptions configura el proveedor. Indexes son URLs públicas declaradas;
// vacío deja el proveedor inactivo (StatusUnavailable), nunca inventa índices.
type WebIndexOptions struct {
	ID ProviderID
	// Indexes son páginas/catálogos/directorios declarados (proveedor webindex).
	Indexes []string
	// SearchTemplate es una plantilla de endpoint de búsqueda autorizado con
	// marcadores {q} y, opcionalmente, {page} (proveedor websearch). Sin {page}
	// el proveedor entrega una sola página y declara exhausted.
	SearchTemplate      string
	Fetcher             contract.Fetcher
	UserAgent           string
	MaxBytes            int64
	Settings            ProviderSettings
	AllowedContentTypes []string
	Now                 func() time.Time
	// RequirementKey y RequirementDescription explicitan el requisito de
	// activación que se reporta en el inventario cuando falta configuración.
	RequirementKey         string
	RequirementDescription string
	// ReadyWithConfiguration indica que el adaptador opera solo porque el
	// operador aportó configuración (webindex/websearch).
	ReadyWithConfiguration bool
}

func NewWebIndex(opt WebIndexOptions) *WebIndex {
	if opt.Fetcher == nil {
		opt.Fetcher = transport.New(providerTransportSettings(opt.Settings, opt.UserAgent))
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	status := StatusUnavailable
	cap := CapDirectory | CapDocument | CapPublicIndex
	if opt.SearchTemplate != "" {
		cap = CapSearch
	}
	if len(opt.Indexes) > 0 || opt.SearchTemplate != "" {
		status = StatusEnabled
	}
	reqKey := opt.RequirementKey
	reqDesc := opt.RequirementDescription
	if reqKey == "" {
		switch opt.ID {
		case "webindex":
			reqKey = "discovery.web_indexes"
			if reqDesc == "" {
				reqDesc = "lista de URLs http(s) de índices, directorios, catálogos, blogs, foros o documentos públicos autorizados"
			}
		case "websearch":
			reqKey = "discovery.web_search_url"
			if reqDesc == "" {
				reqDesc = "URL http(s) de un endpoint de búsqueda autorizado con marcadores {q} y opcionalmente {page}"
			}
		}
	}
	readyWithConfig := opt.ReadyWithConfiguration || opt.ID == "webindex" || opt.ID == "websearch"
	robotsTTL := opt.Settings.RobotsCacheTTL
	if robotsTTL <= 0 {
		robotsTTL = DefaultRobotsTTL
	}
	return &WebIndex{
		id: opt.ID, indexes: append([]string(nil), opt.Indexes...), searchTpl: opt.SearchTemplate,
		cap: cap, allowed: append([]string(nil), opt.AllowedContentTypes...), fetcher: opt.Fetcher,
		userAgent: opt.UserAgent, maxBytes: opt.MaxBytes, status: status,
		retry: newRetryState(opt.Settings), now: opt.Now, robots: map[string]cachedRobots{},
		robotsTTL:      robotsTTL,
		requirementKey: reqKey, requirementDescription: reqDesc,
		readyWithConfiguration: readyWithConfig,
		docCache:               map[string]cachedIndexDocument{}, extCache: map[string]ExtractionResult{},
	}
}

// Requirements declara el requisito exacto de activación. Aunque esté satisfecho
// se conserva visible en el inventario; si falta, nunca se presenta operativo.
// Un adaptador con endpoint público canónico (iptvindex) no declara requisito.
func (w *WebIndex) Requirements() []Requirement {
	satisfied := len(w.indexes) > 0 || w.searchTpl != ""
	if w.requirementKey == "" {
		return nil
	}
	return []Requirement{{
		Kind:        RequirementKindConfiguration,
		Key:         w.requirementKey,
		Description: w.requirementDescription,
		Satisfied:   satisfied,
	}}
}

// Availability evalúa la disponibilidad de inventario antes de ejecutar.
func (w *WebIndex) Availability() AvailabilityState {
	req := w.Requirements()
	if len(req) > 0 && !req[0].Satisfied {
		return AvailabilityConfigurationRequired
	}
	w.mu.Lock()
	status := w.status
	w.mu.Unlock()
	switch status {
	case StatusEnabled:
		if w.readyWithConfiguration {
			return AvailabilityReadyWithConfiguration
		}
		return AvailabilityReady
	case StatusDegraded:
		return AvailabilityTemporarilyUnavailable
	case StatusUnavailable:
		return AvailabilityTemporarilyUnavailable
	case StatusDisabled:
		return AvailabilityUnsupported
	default:
		return AvailabilityUnsupported
	}
}

// Downloads cuenta las descargas físicas de contenido (no la consulta a
// robots.txt) realizadas por este adaptador en su vida útil.
func (w *WebIndex) Downloads() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.downloads
}

// DocsParsed cuenta los documentos procesados por el extractor, que
// pueden ser menos que las consultas cuando la descarga se reutiliza.
func (w *WebIndex) DocsParsed() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.processed
}

func (w *WebIndex) ID() ProviderID              { return w.id }
func (w *WebIndex) Capabilities() CapabilitySet { return w.cap }
func (w *WebIndex) Status() ProviderStatus {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.status
}
func (w *WebIndex) Close() error { return nil }

func (w *WebIndex) Search(ctx context.Context, q Query, page Page) (ResultPage, error) {
	return w.search(ctx, q, page)
}
func (w *WebIndex) SearchDirectory(ctx context.Context, q Query, page Page) (ResultPage, error) {
	return w.search(ctx, q, page)
}
func (w *WebIndex) SearchDocuments(ctx context.Context, q Query, page Page) (ResultPage, error) {
	return w.search(ctx, q, page)
}
func (w *WebIndex) SearchPublicIndex(ctx context.Context, q Query, page Page) (ResultPage, error) {
	return w.search(ctx, q, page)
}

func (w *WebIndex) search(ctx context.Context, q Query, page Page) (ResultPage, error) {
	if err := ctx.Err(); err != nil {
		return ResultPage{}, NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", err)
	}
	w.mu.Lock()
	if w.status != StatusEnabled || w.exhausted {
		reason := "provider.disabled"
		if w.exhausted {
			reason = "quota.exhausted"
		}
		w.mu.Unlock()
		return ResultPage{StopReason: reason}, NewError(contract.ClassLimit, "provider", reason, false,
			"proveedor web no disponible en este run", nil)
	}
	indexes := append([]string(nil), w.indexes...)
	ua := w.userAgent
	limit := w.maxBytes
	w.mu.Unlock()

	n := page.Number
	if n <= 0 {
		n = 1
	}
	var indexURL string
	if w.searchTpl != "" {
		if n > 1 && !strings.Contains(w.searchTpl, "{page}") {
			return ResultPage{StopReason: "exhausted"}, nil
		}
		indexURL = strings.ReplaceAll(w.searchTpl, "{q}", url.QueryEscape(q.Text))
		indexURL = strings.ReplaceAll(indexURL, "{page}", strconv.Itoa(n))
	} else {
		if n > len(indexes) {
			// Agotamiento real: no hay más índices configurados; no se inventa cursor.
			return ResultPage{StopReason: "exhausted"}, nil
		}
		indexURL = indexes[n-1]
	}
	if err := w.robotsAllows(ctx, indexURL); err != nil {
		return ResultPage{StopReason: "robots.disallowed"}, err
	}
	if limit <= 0 {
		limit = 1 << 20
	}
	if q.Budget.MaxBytes > 0 && q.Budget.MaxBytes < limit {
		limit = q.Budget.MaxBytes
	}
	doc, derr := w.fetchIndexDocument(ctx, indexURL, ua, limit)
	if derr != nil {
		return ResultPage{StopReason: "provider_error"}, derr
	}
	body := doc.body
	if int64(len(body)) > limit {
		w.degrade()
		return ResultPage{StopReason: "limit.bytes"}, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
			"índice mayor que el límite configurado", nil)
	}
	contentType := doc.contentType
	if !contentTypeAllowed(w.allowed, contentType) {
		return ResultPage{StopReason: "content_type_not_allowed"},
			NewError(contract.ClassUnsupported, "provider", "content_type.not_allowed", false,
				fmt.Sprintf("tipo de contenido no permitido: %q", contentType), nil)
	}
	base := doc.finalURL
	if base == "" {
		base = indexURL
	}
	queryID := q.ID
	if queryID == "" {
		queryID = QueryIDFor(w.id, q)
	}
	maxRefs := q.PageSize
	if maxRefs <= 0 {
		maxRefs = q.MaxResults
	}
	if maxRefs <= 0 {
		maxRefs = 100
	}
	extKey := indexURL + "|" + strconv.Itoa(maxRefs) + "|" + strconv.FormatInt(limit, 10)
	w.mu.Lock()
	ext, cachedExt := w.extCache[extKey]
	w.mu.Unlock()
	if !cachedExt {
		ext = Extract(ExtractionInput{
			Body: body, ContentType: contentType, BaseURL: base,
			Source:           contract.SourceID{Kind: contract.SourceDiscovered, Label: contract.Redact(indexURL), Digest: contract.Fingerprint(indexURL)},
			MaxDocumentBytes: limit, MaxReferences: maxRefs,
		})
		w.mu.Lock()
		w.extCache[extKey] = ext
		w.processed++
		w.mu.Unlock()
	}
	cands := make([]Candidate, 0, len(ext.References)+len(ext.Channels))
	seen := map[string]struct{}{}
	add := func(raw, title, snippet string) {
		if len(cands) >= maxRefs || raw == "" {
			return
		}
		if _, ok := seen[raw]; ok {
			return
		}
		seen[raw] = struct{}{}
		cands = append(cands, Candidate{
			URL: raw, Title: title, Snippet: snippet, KindHint: contract.KindUnknown,
			Provider: w.id, QueryID: queryID, Rank: len(cands),
		})
	}
	for _, ref := range ext.References {
		add(ref.URL, ref.Origin, "index_reference")
	}
	observed := w.now().UTC().Format(time.RFC3339)
	indexFP := contract.Fingerprint(indexURL)
	evidence := []SourceEvidence{{
		Provider: w.id, QueryID: queryID, Reference: contract.Redact(indexURL),
		Fingerprint: indexFP, ObservedAt: observed,
	}}
	// Defecto B: las entradas M3U son canales completos, no candidatos
	// genéricos. Conservar el objeto contract.Channel evita degradar el nombre,
	// los atributos (tvg-id, tvg-name, tvg-logo, group-title), las directivas y
	// la procedencia al descargar el endpoint HLS como documento.
	channels := make([]contract.Channel, 0, len(ext.Channels))
	for _, ch := range ext.Channels {
		ch.Source = contract.SourceID{
			Kind: contract.SourceDiscovered, Label: contract.Redact(indexURL), Digest: indexFP,
		}
		channels = append(channels, ch)
	}
	out := ResultPage{
		Candidates: cands, Channels: channels, Partial: ext.Truncated,
		SourceEvidence: evidence, Quota: QuotaState{},
		indexSourceURL: indexURL, indexSourceKind: ext.Kind.String(),
		cachedExtraction: cachedExt,
	}
	moreIndexes := w.searchTpl != "" && strings.Contains(w.searchTpl, "{page}") ||
		w.searchTpl == "" && n < len(indexes)
	pageLimit := q.Budget.MaxPages > 0 && n >= q.Budget.MaxPages
	if moreIndexes && !pageLimit {
		out.Next = &Page{Number: n + 1}
	} else {
		out.StopReason = "exhausted"
		if pageLimit {
			out.StopReason = "max_pages"
		}
	}
	return out, nil
}

// fetchIndexDocument descarga el índice una sola vez por URL y reutiliza el
// cuerpo en las siguientes consultas de la misma corrida. Las métricas separan
// la descarga física de las consultas que la consumen.
func (w *WebIndex) fetchIndexDocument(ctx context.Context, indexURL, ua string, limit int64) (cachedIndexDocument, error) {
	w.mu.Lock()
	if doc, ok := w.docCache[indexURL]; ok {
		w.mu.Unlock()
		return doc, nil
	}
	w.mu.Unlock()
	req := contract.FetchRequest{
		URL: indexURL, Headers: contract.HTTPHeaders{UserAgent: ua}, MaxBytes: limit + 1,
	}
	resp, err := doProviderGet(ctx, &w.retry, w.get, req, webStatusError)
	if err != nil {
		w.degrade()
		return cachedIndexDocument{}, err
	}
	defer resp.Body.Close()
	body, rerr := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if rerr != nil {
		w.degrade()
		return cachedIndexDocument{}, bodyReadError(rerr)
	}
	if int64(len(body)) > limit {
		w.degrade()
		return cachedIndexDocument{}, NewError(contract.ClassLimit, "provider", "limit.bytes", false,
			"índice mayor que el límite configurado", nil)
	}
	finalURL := resp.FinalURL
	if finalURL == "" {
		finalURL = indexURL
	}
	doc := cachedIndexDocument{body: body, contentType: resp.Header.Get("Content-Type"), finalURL: finalURL}
	w.mu.Lock()
	w.docCache[indexURL] = doc
	w.downloads++
	w.mu.Unlock()
	return doc, nil
}

func (w *WebIndex) get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	if d, ok := w.fetcher.(interface {
		GetDetailed(context.Context, contract.FetchRequest) (*contract.FetchResponse, error)
	}); ok {
		return d.GetDetailed(ctx, req)
	}
	return w.fetcher.Get(ctx, req)
}

func (w *WebIndex) degrade() {
	w.mu.Lock()
	if w.status == StatusEnabled {
		w.status = StatusDegraded
	}
	w.mu.Unlock()
}

// robotsAllows consulta /robots.txt una vez por host con el parser canónico y
// respeta Allow/Disallow y Crawl-delay. Nunca evita controles ni cambia de agente.
func (w *WebIndex) robotsAllows(ctx context.Context, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return NewError(contract.ClassFormat, "provider", "index.url_invalid", false, "índice sin host", nil)
	}
	host := u.Scheme + "://" + u.Host
	w.mu.Lock()
	cache, ok := w.robots[host]
	fresh := ok && w.now().Sub(cache.at) < w.robotsTTL
	if ok && !fresh {
		delete(w.robots, host)
	}
	w.mu.Unlock()
	if !fresh {
		// RFC 9309 §2.3.1: 4xx (salvo 429, que es un límite activo) significa
		// «sin restricciones»; 5xx, 429 o fallo de red significan «todo prohibido».
		// Antes se parseaba el cuerpo vacío de un 5xx como allow-all (fail-open).
		policy := &Robots{}
		denyAll := false
		resp, gerr := w.get(ctx, contract.FetchRequest{
			URL: host + "/robots.txt", Headers: contract.HTTPHeaders{UserAgent: w.userAgent},
			MaxBytes: robotsMaxBytes + 1,
		})
		if gerr != nil {
			ce := apperr.AsError(gerr)
			// Un Fetcher que solo implementa Get devuelve 4xx como error tipado;
			// se mantiene la misma semántica que con GetDetailed.
			allow := ce != nil && strings.HasPrefix(ce.Code, "http.4") && ce.Code != "http.429"
			denyAll = !allow
		} else {
			status := resp.Status
			data, rerr := io.ReadAll(io.LimitReader(resp.Body, robotsMaxBytes+1))
			_ = resp.Body.Close()
			switch {
			case status == http.StatusTooManyRequests || status >= 500:
				denyAll = true
			case status >= 400 && status < 500:
				// 4xx: sin restricciones.
			case status >= 200 && status < 300:
				if rerr != nil || len(data) > robotsMaxBytes {
					denyAll = true
				} else {
					policy = ParseRobots(data)
				}
			default:
				denyAll = true
			}
		}
		cache = cachedRobots{policy: policy, denyAll: denyAll, at: w.now()}
		w.mu.Lock()
		w.robots[host] = cache
		w.mu.Unlock()
	}
	if cache.denyAll || !cache.policy.Allowed(u.Path, w.userAgent) {
		return NewError(contract.ClassLimit, "provider", "robots.disallowed", false,
			fmt.Sprintf("robots.txt no permite %s", u.Path), nil)
	}
	// Crawl-delay: se espera desde la última solicitud a ese host, sin reintentos
	// que lo eludan. La cancelación del contexto interrumpe la espera.
	if delay := cache.policy.CrawlDelay(w.userAgent); delay > 0 {
		w.mu.Lock()
		last := cache.last
		w.mu.Unlock()
		if wait := delay - w.now().Sub(last); wait > 0 {
			timer := time.NewTimer(wait)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
				return NewError(contract.ClassCancelled, "provider", "ctx.cancelled", false, "", ctx.Err())
			}
		}
	}
	w.mu.Lock()
	cache.last = w.now()
	w.robots[host] = cache
	w.mu.Unlock()
	return nil
}

func firstNonZero(values ...int) int {
	for _, v := range values {
		if v > 0 {
			return v
		}
	}
	return 0
}

// contentTypeAllowed aplica la allowlist configurada en la decisión de fetch:
// un tipo no declarado se rechaza con motivo, nunca se procesa en silencio.
func contentTypeAllowed(allowed []string, raw string) bool {
	if len(allowed) == 0 {
		return true
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	for _, a := range allowed {
		if strings.TrimSpace(strings.ToLower(a)) == ct {
			return true
		}
	}
	return false
}

func webStatusError(resp *contract.FetchResponse) error {
	switch resp.Status {
	case 429:
		return NewError(contract.ClassLimit, "provider", "quota.exhausted", false, "cuota agotada", nil)
	case 401, 403:
		return NewError(contract.ClassAuth, "provider", "access.forbidden", false, "acceso no autorizado", nil)
	case 404:
		return NewError(contract.ClassFormat, "provider", "index.not_found", false, "índice no encontrado", nil)
	}
	if resp.Status >= 500 {
		return NewError(contract.ClassHTTPStatus, "provider", fmt.Sprintf("http.%d", resp.Status), true, "error del servidor", nil)
	}
	if resp.Status >= 400 {
		return NewError(contract.ClassHTTPStatus, "provider", fmt.Sprintf("http.%d", resp.Status), false, "respuesta no 2xx", nil)
	}
	return nil
}

package discovery

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
	"time"

	"scanneriptv/internal/contract"
)

// QueryID identifica una consulta efectiva canónica (prefijo de esquema q1).
type QueryID string

// Query es la consulta efectiva enviada a un proveedor.
type Query struct {
	ID         QueryID
	Text       string
	Params     map[string]string
	MaxResults int
	// PageSize es el tamaño de cada página, distinto del tope total de
	// candidatos. Permite consumir varias páginas sin que el primer corte
	// global invalide la segunda página.
	PageSize int
	Budget   QueryBudget
}

// QueryBudget acota páginas, bytes y plazo de una consulta (por consulta, no por proveedor).
type QueryBudget struct {
	MaxPages int
	MaxBytes int64
	Deadline time.Time
}

// Page selecciona una página: número o cursor según el proveedor.
type Page struct {
	Cursor string
	Number int
}

// QuotaState refleja la cuota observada del proveedor para este run.
type QuotaState struct {
	Limit     int
	Remaining int
	ResetAt   time.Time
	Exhausted bool
}

// Candidate es una referencia entregada por un proveedor. Nunca es un canal.
type Candidate struct {
	URL      string
	Title    string
	Snippet  string
	KindHint contract.Kind // pista, nunca decisión
	Provider ProviderID
	QueryID  QueryID
	Rank     int
}

// SourceEvidence es la procedencia verificable de una página o candidato.
// Nunca contiene la URL completa: viaja redactada y con huella.
type SourceEvidence struct {
	Provider    ProviderID `json:"provider"`
	QueryID     QueryID    `json:"query_id"`
	Reference   string     `json:"reference"`
	Fingerprint string     `json:"fingerprint"`
	ObservedAt  string     `json:"observed_at,omitempty"`
}

// ResultPage es una página de candidatos en orden estable. Next es el cursor
// real devuelto por el proveedor; StopReason nombra por qué se detuvo la página.
type ResultPage struct {
	Candidates []Candidate
	// Channels son objetos de canal ya extraídos de un índice/catálogo M3U,
	// con nombre, atributos, directivas, metadatos y procedencia. No se
	// degradan a referencias genéricas ni se vuelven a crawlear como documentos.
	Channels []contract.Channel
	// indexSourceURL e indexSourceKind transportan dentro del motor la URL exacta
	// y el tipo detectado del índice del que salieron Channels. Nunca se serializan:
	// el informe y la procedencia solo conservan forma redactada y huella (D6).
	indexSourceURL  string
	indexSourceKind string
	// cachedExtraction indica que la página se armó con una extracción ya
	// existente en la caché del proveedor, sin trabajo físico nuevo.
	cachedExtraction bool
	Next             *Page
	Partial          bool
	Quota            QuotaState
	SourceEvidence   []SourceEvidence
	StopReason       string
}

// Provider es obligatorio para todo proveedor; las capacidades son opcionales.
type Provider interface {
	ID() ProviderID
	Capabilities() CapabilitySet
	Status() ProviderStatus
	Close() error
}

// Searcher busca referencias en un índice general.
type Searcher interface {
	Search(ctx context.Context, q Query, page Page) (ResultPage, error)
}

// RepositorySearcher busca repositorios públicos.
type RepositorySearcher interface {
	SearchRepositories(ctx context.Context, q Query, page Page) (ResultPage, error)
}

// DirectorySearcher busca directorios públicos de páginas.
type DirectorySearcher interface {
	SearchDirectory(ctx context.Context, q Query, page Page) (ResultPage, error)
}

// DocumentSearcher busca documentos públicos.
type DocumentSearcher interface {
	SearchDocuments(ctx context.Context, q Query, page Page) (ResultPage, error)
}

// PublicIndexSearcher busca en un índice público de listas.
type PublicIndexSearcher interface {
	SearchPublicIndex(ctx context.Context, q Query, page Page) (ResultPage, error)
}

// canonicalQuery es el esquema q1. El orden de campos es fijo; encoding/json ordena
// las claves de un mapa, de modo que la serialización es determinista.
type canonicalQuery struct {
	ProviderID ProviderID        `json:"provider_id"`
	Text       string            `json:"text"`
	Params     map[string]string `json:"params"`
	MaxResults int               `json:"max_results"`
	PageSize   int               `json:"page_size"`
	MaxPages   int               `json:"max_pages"`
	MaxBytes   int64             `json:"max_bytes"`
}

// CanonicalQueryJSON devuelve el JSON canónico de la consulta efectiva (esquema q1).
func CanonicalQueryJSON(provider ProviderID, q Query) []byte {
	params := q.Params
	if params == nil {
		params = map[string]string{}
	}
	// Se ordena la conversión a pares por clave para fijar también la salida textual:
	// encoding/json ya ordena claves de mapa, pero el orden explícito documenta q1.
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	ordered := make(map[string]string, len(params))
	for _, k := range keys {
		ordered[k] = params[k]
	}
	c := canonicalQuery{
		ProviderID: provider,
		Text:       q.Text,
		Params:     ordered,
		MaxResults: q.MaxResults,
		PageSize:   q.PageSize,
		MaxPages:   q.Budget.MaxPages,
		MaxBytes:   q.Budget.MaxBytes,
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(c) // un struct de tipos primitivos no puede fallar
	out := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return out
}

// QueryIDFor calcula "q1:" + hex(sha256("q1\n" + canonical_json)).
func QueryIDFor(provider ProviderID, q Query) QueryID {
	h := sha256.New()
	h.Write([]byte("q1\n"))
	h.Write(CanonicalQueryJSON(provider, q))
	return QueryID("q1:" + hex.EncodeToString(h.Sum(nil)))
}

// SearchOutcome es el resultado aislado de consultar un proveedor.
type SearchOutcome struct {
	Provider   ProviderID
	Candidates []Candidate
	Status     ProviderStatus
	Partial    bool
	Quota      QuotaState
	Err        error
}

// SearchAll consulta a todos los proveedores en orden determinista
// (provider_id). Un fallo degrada solo a su proveedor; el run continúa.
func SearchAll(ctx context.Context, providers []Provider, q Query) []SearchOutcome {
	ordered := make([]Provider, 0, len(providers))
	for _, p := range providers {
		if p != nil {
			ordered = append(ordered, p)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].ID() < ordered[j].ID() })

	out := make([]SearchOutcome, 0, len(ordered))
	for _, p := range ordered {
		o := SearchOutcome{Provider: p.ID(), Status: p.Status()}
		var res ResultPage
		var err error
		switch sp := p.(type) {
		case Searcher:
			res, err = sp.Search(ctx, q, Page{})
		case RepositorySearcher:
			res, err = sp.SearchRepositories(ctx, q, Page{})
		case DirectorySearcher:
			res, err = sp.SearchDirectory(ctx, q, Page{})
		case DocumentSearcher:
			res, err = sp.SearchDocuments(ctx, q, Page{})
		case PublicIndexSearcher:
			res, err = sp.SearchPublicIndex(ctx, q, Page{})
		default:
			err = NewError(contract.ClassUnsupported, "provider", "capability.none", false,
				"proveedor sin capacidades de búsqueda", nil)
		}
		o.Candidates, o.Partial, o.Quota, o.Err = res.Candidates, res.Partial, res.Quota, err
		if o.Err != nil && o.Status == StatusEnabled {
			o.Status = StatusDegraded
		}
		out = append(out, o)
	}
	return out
}

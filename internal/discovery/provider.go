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
	Budget     QueryBudget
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

// ResultPage es una página de candidatos en orden estable.
type ResultPage struct {
	Candidates []Candidate
	Next       *Page
	Partial    bool
	Quota      QuotaState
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
		switch sp := p.(type) {
		case RepositorySearcher:
			res, err := sp.SearchRepositories(ctx, q, Page{})
			o.Candidates, o.Partial, o.Quota, o.Err = res.Candidates, res.Partial, res.Quota, err
		case Searcher:
			res, err := sp.Search(ctx, q, Page{})
			o.Candidates, o.Partial, o.Quota, o.Err = res.Candidates, res.Partial, res.Quota, err
		case DirectorySearcher, DocumentSearcher, PublicIndexSearcher:
			o.Err = NewError(contract.ClassUnsupported, "provider", "capability.unsupported", false,
				"proveedor sin buscador genérico", nil)
		default:
			o.Err = NewError(contract.ClassUnsupported, "provider", "capability.none", false,
				"proveedor sin capacidades de búsqueda", nil)
		}
		if o.Err != nil && o.Status == StatusEnabled {
			o.Status = StatusDegraded
		}
		out = append(out, o)
	}
	return out
}

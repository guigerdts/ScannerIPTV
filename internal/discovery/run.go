package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// RetryBackoff es la configuración de backoff exponencial con jitter (02 §6).
type RetryBackoff struct {
	Base   time.Duration
	Factor float64
	Jitter float64
	Cap    time.Duration
}

// RunSettings reúne los límites de una corrida de descubrimiento (08 §1.4). Los
// valores de cero no se inventan aquí: la configuración ya los validó; Run solo
// aplica defaults seguros para los límites que el crawler necesita.
type RunSettings struct {
	MaxCandidates           int
	MaxDepth                int
	MaxDocuments            int
	MaxDocumentsPerProvider int
	MaxDocumentsPerDomain   int
	MaxHosts                int
	// MaxRepositories acota cuántos candidatos-repositorio se expanden a sus listas;
	// 0 significa sin tope (solo usable en pruebas; la configuración siempre lo fija).
	MaxRepositories int
	// MaxRepositoryFiles acota cuántas listas se toman de cada árbol.
	MaxRepositoryFiles int
	// MaxChannels acota cuántos canales se entregan al validador. 0 significa sin tope.
	MaxChannels int
	Concurrency int
	PerHost     int
	// DNSTimeout, ConnectTimeout y TLSTimeout son las fases de red (`transport.*`).
	// Cero cae a RequestTimeout.
	DNSTimeout       time.Duration
	ConnectTimeout   time.Duration
	TLSTimeout       time.Duration
	RequestTimeout   time.Duration
	ProviderTimeout  time.Duration
	RunTimeout       time.Duration
	MaxDocumentBytes int64
	MaxWireBytes     int64
	MaxParserNodes   int
	MaxReferences    int
	MaxRedirects     int
	// MinConfidence es el umbral de detección (`detect.min_confidence`). Cero usa el
	// default del detector; el motor no fija un umbral propio.
	MinConfidence float64
	// SniffBytes es el techo de detección (`limits.sniff_bytes`).
	SniffBytes          int
	RetryMaxAttempts    int
	Backoff             RetryBackoff
	RobotsCacheTTL      time.Duration
	AllowedSchemes      []string
	AllowedContentTypes []string
}

// RunOptions configura Run. Los proveedores y el crawler son inyectables para que
// las pruebas no dependan de la red externa ni del reloj real.
type RunOptions struct {
	Settings  RunSettings
	Providers []Provider
	Seeds     []string
	Crawler   *Crawler
	StateDir  string
	RunID     string
	DryRun    bool
	// Resume reabre el directorio de la corrida indicada por RunID: reproduce
	// frontier y procedencia, reutiliza la semilla de backoff persistida y evita
	// reescribir run.json. Un cambio en la configuración relevante es un error, no
	// una corrida nueva silenciosa.
	Resume bool
	// OnSource recibe cada fuente descubierta con sus canales ya extraídos. Los
	// canales conservan la URL completa en memoria; el disco solo guarda la forma
	// redactada. Es el punto de integración con el validador existente.
	OnSource func(DiscoveredSource, []contract.Channel)
	Now      func() time.Time
}

// ProviderReport resume la participación de un proveedor en la corrida.
type ProviderReport struct {
	ID         ProviderID     `json:"id"`
	Status     ProviderStatus `json:"status"`
	Queries    int            `json:"queries"`
	Candidates int            `json:"candidates"`
	Error      string         `json:"error,omitempty"`
}

// QueryReport describe una consulta efectiva (o prevista en dry-run).
type QueryReport struct {
	Provider   ProviderID `json:"provider"`
	QueryID    QueryID    `json:"query_id"`
	Text       string     `json:"text"`
	Candidates int        `json:"candidates"`
	Partial    bool       `json:"partial,omitempty"`
	Error      string     `json:"error,omitempty"`
}

// CandidateReport es un candidato admitido, con URL redactada (D6).
type CandidateReport struct {
	URL      string     `json:"url"`
	Provider ProviderID `json:"provider"`
	QueryID  QueryID    `json:"query_id"`
	Title    string     `json:"title,omitempty"`
	// Tree informa cuántas listas se expandieron de este candidato-repositorio. Un
	// candidato con Tree > 0 no se rastreó como página: se expandió por árbol.
	Tree int `json:"tree,omitempty"`
	// TreeTruncated cuenta las listas del árbol omitidas por el tope global de
	// candidatos (`budget_exhausted`), sin confundirlas con descartes por contenido.
	TreeTruncated int `json:"tree_truncated,omitempty"`
}

// DocumentReport describe un documento descargado y extraído.
type DocumentReport struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256,omitempty"`
	State  string `json:"state"`
	Kind   string `json:"kind,omitempty"`
	// Document nombra el documento declarado cuando el formato no está soportado
	// (por ejemplo "w3u"): el rechazo queda preciso en el reporte por fuente.
	Document   string              `json:"document,omitempty"`
	Code       string              `json:"code,omitempty"`
	Class      contract.ErrorClass `json:"class,omitempty"`
	References int                 `json:"references"`
	// ReferencesOmitted cuenta las referencias del documento no seguidas por
	// `max_depth` (`depth_exceeded`), con su motivo en procedencia e informe.
	ReferencesOmitted int  `json:"references_omitted,omitempty"`
	Channels          int  `json:"channels"`
	Truncated         bool `json:"truncated,omitempty"`
}

// SourceReport describe una fuente de catálogo extraída.
type SourceReport struct {
	URL      string `json:"url"`
	Kind     string `json:"kind,omitempty"`
	Channels int    `json:"channels"`
}

// BudgetReport deja constancia de los límites efectivos usados en la corrida.
type BudgetReport struct {
	MaxDocuments int `json:"max_documents"`
	MaxDepth     int `json:"max_depth"`
	Concurrency  int `json:"concurrency"`
}

// TotalsReport son los contadores del informe.
type TotalsReport struct {
	Providers  int `json:"providers"`
	Queries    int `json:"queries"`
	Candidates int `json:"candidates"`
	Documents  int `json:"documents"`
	Sources    int `json:"sources"`
	Channels   int `json:"channels"`
	// Repositories cuenta los candidatos-repositorio expandidos por árbol.
	Repositories int `json:"repositories"`
	// ChannelsExtracted cuenta los canales extraídos de los documentos, antes del
	// tope de entrega. La diferencia con Channels es el trabajo acotado.
	ChannelsExtracted int `json:"channels_extracted"`
	// Rejected cuenta referencias descartadas con motivo tipado.
	Rejected int `json:"rejected,omitempty"`
	// Truncated cuenta referencias/candidatos omitidos por límites sin procesarse
	// (no son rechazos por contenido). DepthExceeded y BudgetExhausted desglosan el
	// total con los motivos cerrados de procedencia (06 §4).
	Truncated       int `json:"truncated,omitempty"`
	DepthExceeded   int `json:"depth_exceeded,omitempty"`
	BudgetExhausted int `json:"budget_exhausted,omitempty"`
}

// RunReport es el informe determinista de la corrida. No contiene credenciales ni
// URLs completas: todas las URLs pasan por contract.Redact (D6).
type RunReport struct {
	Version    int               `json:"version"`
	RunID      string            `json:"run_id"`
	DryRun     bool              `json:"dry_run"`
	Providers  []ProviderReport  `json:"providers"`
	Queries    []QueryReport     `json:"queries"`
	Candidates []CandidateReport `json:"candidates"`
	Documents  []DocumentReport  `json:"documents"`
	Sources    []SourceReport    `json:"sources"`
	// Rejected cuenta referencias descartadas por una causa nombrada (procedencia
	// `rejected` con motivo). Nunca hay descartes silenciosos.
	Rejected int `json:"rejected,omitempty"`
	// Truncated cuenta referencias/candidatos omitidos por límites sin procesarse
	// (verdict `discarded` en procedencia, motivos `depth_exceeded` y
	// `budget_exhausted`). Se mantiene separado de Rejected para no confundir lo no
	// procesado con un rechazo por contenido o invalidez.
	Truncated       int          `json:"truncated,omitempty"`
	DepthExceeded   int          `json:"depth_exceeded,omitempty"`
	BudgetExhausted int          `json:"budget_exhausted,omitempty"`
	Budget          BudgetReport `json:"budget"`
	Totals          TotalsReport `json:"totals"`
}

const reportVersion = 1

// maxDetailedLimitDiscards acota cuántos registros individuales de procedencia se
// escriben por motivo de truncamiento en una corrida. Más allá del tope, el conteo
// completo se conserva en el informe y en un registro resumen con el motivo, sin
// crecimiento ilimitado de disco/memoria.
const maxDetailedLimitDiscards = 256

// errAllProvidersFailed marca que hubo proveedores consultados y todos fallaron.
var ErrAllProvidersFailed = errors.New("todos los proveedores consultados fallaron")

// Run ejecuta el motor completo: proveedores → candidatos → frontier/BFS →
// extracción → procedencia → informe. Un run con `DryRun` no consulta ni escribe
// nada: solo describe las consultas previstas. Si todos los proveedores consultados
// fallan devuelve el informe con los errores y un error que lo indica.
func Run(ctx context.Context, opt RunOptions) (RunReport, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opt.Now == nil {
		opt.Now = time.Now
	}
	now := opt.Now
	if opt.Resume && opt.RunID == "" {
		return RunReport{}, errors.New("descubrimiento: --resume requiere un run_id")
	}
	runID := opt.RunID
	if runID == "" {
		hexID, err := atomicfile.RandomHex(16)
		if err != nil {
			return RunReport{}, fmt.Errorf("descubrimiento: identificador de corrida: %w", err)
		}
		runID = hexID
	}
	rep := RunReport{
		Version:    reportVersion,
		RunID:      runID,
		DryRun:     opt.DryRun,
		Providers:  []ProviderReport{},
		Queries:    []QueryReport{},
		Candidates: []CandidateReport{},
		Documents:  []DocumentReport{},
		Sources:    []SourceReport{},
		Budget: BudgetReport{
			MaxDocuments: opt.Settings.MaxDocuments,
			MaxDepth:     opt.Settings.MaxDepth,
			Concurrency:  opt.Settings.Concurrency,
		},
	}

	providers := make([]Provider, 0, len(opt.Providers))
	for _, p := range opt.Providers {
		if p != nil {
			providers = append(providers, p)
		}
	}
	sort.SliceStable(providers, func(i, j int) bool { return providers[i].ID() < providers[j].ID() })
	defer func() {
		for _, p := range providers {
			_ = p.Close()
		}
	}()

	if opt.DryRun {
		planDryRun(&rep, providers, opt.Seeds)
		rep.Totals = totalsOf(rep)
		return rep, nil
	}

	runCtx := ctx
	if opt.Settings.RunTimeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, opt.Settings.RunTimeout)
		defer cancel()
	}

	runDir := filepath.Join(opt.StateDir, runID)
	if opt.StateDir == "" {
		return RunReport{}, errors.New("descubrimiento: state_dir vacío")
	}
	relevant := ConfigRelevant{
		MaxDepth:              opt.Settings.MaxDepth,
		MaxDocuments:          opt.Settings.MaxDocuments,
		MaxDocumentsPerDomain: opt.Settings.MaxDocumentsPerDomain,
		AllowedSchemes:        opt.Settings.AllowedSchemes,
		AllowedContentTypes:   opt.Settings.AllowedContentTypes,
	}
	digest := ConfigDigest(relevant)
	retrySeed := now().UnixNano()
	if opt.Resume {
		rc, err := ReadRunConfig(runDir)
		if err != nil {
			return RunReport{}, err
		}
		if rc.ConfigDigest != digest {
			return RunReport{}, fmt.Errorf("descubrimiento: la configuración relevante no coincide con la corrida %s", runID)
		}
		retrySeed = rc.RetrySeed
	} else if err := WriteRunConfig(runDir, RunConfig{
		RunID:        runID,
		CreatedAt:    now().UTC().Format("2006-01-02T15:04:05.000Z"),
		RetrySeed:    retrySeed,
		ConfigDigest: digest,
		Config:       relevant,
	}); err != nil {
		return rep, err
	}
	frontier, err := OpenFrontier(FrontierOptions{
		Dir:          runDir,
		RunID:        runID,
		ConfigDigest: digest,
		Now:          now,
	})
	if err != nil {
		return rep, err
	}
	defer frontier.Close()
	provStore, err := OpenProvenance(ProvenanceOptions{Dir: runDir, RunID: runID, Now: now})
	if err != nil {
		return rep, err
	}
	defer provStore.Close()

	crawler := opt.Crawler
	if crawler == nil {
		phase := func(d time.Duration) time.Duration {
			if d <= 0 {
				return opt.Settings.RequestTimeout
			}
			return d
		}
		crawler = NewCrawler(CrawlerOptions{
			Fetcher: transport.New(transport.Settings{
				DNS:          phase(opt.Settings.DNSTimeout),
				Connect:      phase(opt.Settings.ConnectTimeout),
				TLS:          phase(opt.Settings.TLSTimeout),
				Read:         opt.Settings.RequestTimeout,
				MaxRedirects: opt.Settings.MaxRedirects,
			}),
			MaxWireBytes:     opt.Settings.MaxWireBytes,
			MaxDocumentBytes: opt.Settings.MaxDocumentBytes,
			RobotsTTL:        opt.Settings.RobotsCacheTTL,
			RetryAttempts:    opt.Settings.RetryMaxAttempts,
			RetryBase:        opt.Settings.Backoff.Base,
			RetryFactor:      opt.Settings.Backoff.Factor,
			RetryJitter:      opt.Settings.Backoff.Jitter,
			RetryCap:         opt.Settings.Backoff.Cap,
			RetrySeed:        retrySeed,
			Clock:            now,
		})
	}

	state := &runState{
		opt:           opt,
		rep:           &rep,
		now:           now,
		crawler:       crawler,
		frontier:      frontier,
		prov:          provStore,
		runDir:        runDir,
		seed:          retrySeed,
		seenCand:      map[string]struct{}{},
		queued:        map[string]struct{}{},
		hosts:         map[string]struct{}{},
		perHost:       map[string]int{},
		perProv:       map[ProviderID]int{},
		limitDetail:   map[Reason]int{},
		limitOverflow: map[Reason]int{},
		settled:       map[string]struct{}{},
	}

	queries := GenerateQueries(opt.Seeds, opt.Settings.MaxCandidates)

	allowedProviders := 0
	failedProviders := 0
	for _, p := range providers {
		pr := ProviderReport{ID: p.ID(), Status: p.Status()}
		switch p.Status() {
		case StatusUnavailable, StatusDisabled:
			// No se consulta: el run sigue y el motivo queda visible en el estado.
			rep.Providers = append(rep.Providers, pr)
			continue
		}
		allowedProviders++
		providerFailed := false
		for _, text := range queries {
			if err := runCtx.Err(); err != nil {
				return finishRun(state, rep, err)
			}
			q := Query{
				Text:       text,
				MaxResults: opt.Settings.MaxCandidates,
				Budget: QueryBudget{
					MaxPages: 1,
					MaxBytes: opt.Settings.MaxWireBytes,
				},
			}
			q.ID = QueryIDFor(p.ID(), q)
			qr := QueryReport{Provider: p.ID(), QueryID: q.ID, Text: text}
			searchCtx := runCtx
			var cancel context.CancelFunc
			if opt.Settings.ProviderTimeout > 0 {
				var deadline time.Time
				if !q.Budget.Deadline.IsZero() {
					deadline = q.Budget.Deadline
				}
				if deadline.IsZero() || time.Until(deadline) > opt.Settings.ProviderTimeout {
					searchCtx, cancel = context.WithTimeout(runCtx, opt.Settings.ProviderTimeout)
				} else {
					searchCtx, cancel = context.WithDeadline(runCtx, deadline)
				}
			}
			page, serr := searchProvider(searchCtx, p, q)
			if cancel != nil {
				cancel()
			}
			pr.Queries++
			if serr != nil {
				qr.Error = errorString(serr)
				providerFailed = true
				rep.Queries = append(rep.Queries, qr)
				continue
			}
			qr.Partial = page.Partial
			qr.Candidates = len(page.Candidates)
			rep.Queries = append(rep.Queries, qr)
			pr.Candidates += len(page.Candidates)
			for _, cand := range page.Candidates {
				cand.Provider = p.ID()
				if len(rep.Candidates) >= opt.Settings.MaxCandidates {
					state.discardByLimit(cand.URL, p.ID(), q.ID, 0, ReasonBudgetExhausted, "provider_candidate")
					continue
				}
				expanded, xerr := state.expandRepository(runCtx, p, cand, q.ID)
				if xerr != nil {
					rep.Providers = append(rep.Providers, finishProvider(pr, providerFailed))
					return finishRun(state, rep, xerr)
				}
				if expanded {
					continue
				}
				if err := state.admit(runCtx, cand, p.ID(), q.ID, 0); err != nil {
					rep.Providers = append(rep.Providers, finishProvider(pr, providerFailed))
					return finishRun(state, rep, err)
				}
			}
		}
		if providerFailed {
			failedProviders++
			if pr.Error == "" {
				for _, q := range rep.Queries {
					if q.Provider == p.ID() && q.Error != "" {
						pr.Error = q.Error
						break
					}
				}
			}
		}
		rep.Providers = append(rep.Providers, finishProvider(pr, providerFailed))
	}

	// BFS real: se drena la cola persistente hasta vaciarla o agotar presupuesto.
	// Las referencias extraídas de un documento se encolan y se rastrean aquí, no
	// quedan como trabajo anunciado.
	if err := state.drain(runCtx); err != nil {
		return finishRun(state, rep, err)
	}

	state.flushTruncationSummaries()
	rep.Totals = totalsOf(rep)
	// La cancelación antes de publicar no deja un informe a medias: el rename
	// atómico es el punto de commit y una corrida cancelada no publica.
	if err := runCtx.Err(); err != nil {
		return rep, err
	}
	if err := writeReport(runDir, rep); err != nil {
		return rep, err
	}
	if len(queries) > 0 && allowedProviders > 0 && failedProviders == allowedProviders {
		return rep, ErrAllProvidersFailed
	}
	return rep, nil
}

// finishProvider garantiza que un proveedor con fallo visible conserve su estado
// degraded (coherente con la máquina de estados del proveedor).
func finishProvider(pr ProviderReport, failed bool) ProviderReport {
	if failed && pr.Status == StatusEnabled {
		pr.Status = StatusDegraded
	}
	return pr
}

func finishRun(state *runState, rep RunReport, cause error) (RunReport, error) {
	state.flushTruncationSummaries()
	rep.Totals = totalsOf(rep)
	// Una cancelación o plazo no publica: no hay punto de commit y el llamador
	// reporta cancelación. Los demás fallos sí conservan el informe parcial.
	if !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) {
		_ = writeReport(state.runDir, rep)
	}
	return rep, cause
}

func totalsOf(rep RunReport) TotalsReport {
	extracted := 0
	for _, d := range rep.Documents {
		extracted += d.Channels
	}
	repositories := 0
	for _, c := range rep.Candidates {
		if c.Tree > 0 {
			repositories++
		}
	}
	return TotalsReport{
		Providers:         len(rep.Providers),
		Queries:           len(rep.Queries),
		Candidates:        len(rep.Candidates),
		Documents:         len(rep.Documents),
		Sources:           len(rep.Sources),
		Channels:          countChannels(rep.Sources),
		Repositories:      repositories,
		ChannelsExtracted: extracted,
		Rejected:          rep.Rejected,
		Truncated:         rep.Truncated,
		DepthExceeded:     rep.DepthExceeded,
		BudgetExhausted:   rep.BudgetExhausted,
	}
}

func countChannels(sources []SourceReport) int {
	n := 0
	for _, s := range sources {
		n += s.Channels
	}
	return n
}

func planDryRun(rep *RunReport, providers []Provider, seeds []string) {
	queries := GenerateQueries(seeds, 0)
	for _, p := range providers {
		pr := ProviderReport{ID: p.ID(), Status: p.Status()}
		if p.Status() != StatusUnavailable && p.Status() != StatusDisabled {
			for _, text := range queries {
				q := Query{Text: text}
				q.ID = QueryIDFor(p.ID(), q)
				rep.Queries = append(rep.Queries, QueryReport{Provider: p.ID(), QueryID: q.ID, Text: text})
				pr.Queries++
			}
		}
		rep.Providers = append(rep.Providers, pr)
	}
}

func searchProvider(ctx context.Context, p Provider, q Query) (ResultPage, error) {
	switch sp := p.(type) {
	case RepositorySearcher:
		return sp.SearchRepositories(ctx, q, Page{})
	case Searcher:
		return sp.Search(ctx, q, Page{})
	default:
		return ResultPage{}, NewError(contract.ClassUnsupported, "provider", "capability.none", false,
			"proveedor sin capacidades de búsqueda", nil)
	}
}

func errorString(err error) string {
	if err == nil {
		return ""
	}
	if ce := asContractError(err); ce != nil {
		return ce.Error()
	}
	return err.Error()
}

func asContractError(err error) *contract.Error {
	var ce *contract.Error
	if errors.As(err, &ce) {
		return ce
	}
	return nil
}

type queueItem struct {
	canonical string
	depth     int
	provider  ProviderID
	query     QueryID
	host      string
	taskID    string
	attempts  int
}

type runState struct {
	opt           RunOptions
	rep           *RunReport
	now           func() time.Time
	crawler       *Crawler
	frontier      *Frontier
	prov          *ProvenanceStore
	runDir        string
	seed          int64
	seenCand      map[string]struct{}
	queued        map[string]struct{}
	queue         []queueItem
	seenDoc       int
	hosts         map[string]struct{}
	perHost       map[string]int
	perProv       map[ProviderID]int
	seq           int
	channels      int
	repos         int
	budget        bool
	limitDetail   map[Reason]int
	limitOverflow map[Reason]int
	// settled guarda las huellas canónicas ya resueltas (seguidas o rechazadas) y
	// las truncadas, para que un mismo sujeto no se cuente dos veces ni se
	// sobrescriba un desenlace previo al registrar un truncamiento.
	settled map[string]struct{}
}

// admit valida un candidato, lo registra y lo encola. No descarga: el crawl ocurre
// en el drenaje BFS, de modo que un candidato de proveedor y una referencia extraída
// de un documento siguen exactamente el mismo camino.
func (s *runState) admit(ctx context.Context, cand Candidate, provider ProviderID, query QueryID, depth int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if cand.URL == "" {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassFormat, "admit", "url.empty", false,
			"candidato sin URL", nil))
		return nil
	}
	canonical, ce := CanonicalKey(cand.URL)
	if ce != nil {
		s.reject(cand.URL, provider, query, depth, ce)
		return nil
	}
	if _, seen := s.seenCand[canonical]; seen {
		return nil
	}
	if !s.schemeAllowed(canonical) {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassUnsupported, "admit", "scheme.not_allowed", false,
			"esquema no permitido por la configuración", nil))
		return nil
	}
	u, err := url.Parse(canonical)
	if err != nil || u.Hostname() == "" {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassFormat, "admit", "url.invalid", false,
			"URL sin host utilizable", nil))
		return nil
	}
	host := u.Hostname()
	if !s.claimHost(host) {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassLimit, "admit", "host.budget", false,
			"tope de hosts alcanzado", nil))
		return nil
	}
	s.seenCand[canonical] = struct{}{}
	s.rep.Candidates = append(s.rep.Candidates, CandidateReport{
		URL:      contract.Redact(cand.URL),
		Provider: provider,
		QueryID:  query,
		Title:    cand.Title,
	})
	s.seq++
	recID := fmt.Sprintf("cand-%d", s.seq)
	if rec, err := NewRecord(RecordInput{
		ID:          recID,
		SubjectKind: SubjectCandidate,
		SubjectID:   contract.Fingerprint(cand.URL),
		ProviderID:  string(provider),
		QueryID:     string(query),
		Depth:       depth,
		RawURL:      cand.URL,
		Verdict:     VerdictFollowed,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
	return s.enqueue(canonical, depth, provider, query, host)
}

// expandRepository intenta convertir un candidato-repositorio en las listas raw que
// contiene. Devuelve true solo cuando el candidato se expandió y ya no debe rastrearse
// como página. Un proveedor sin listado de árboles, un candidato que no es la raíz de un
// repositorio, el tope alcanzado o un fallo del árbol devuelven false: el candidato
// sigue el camino normal, de modo que un fallo de expansión nunca pierde el candidato.
func (s *runState) expandRepository(ctx context.Context, p Provider, cand Candidate, query QueryID) (bool, error) {
	lister, ok := p.(RepositoryLister)
	if !ok {
		return false, nil
	}
	if max := s.opt.Settings.MaxRepositories; max > 0 && s.repos >= max {
		return false, nil
	}
	ref, ok := lister.RepositoryRef(cand.URL)
	if !ok {
		return false, nil
	}
	files, err := lister.ListRepository(ctx, ref, TreeLimits{
		MaxFiles:          s.opt.Settings.MaxRepositoryFiles,
		MaxBytes:          s.opt.Settings.MaxDocumentBytes,
		MaxCandidateBytes: s.opt.Settings.MaxDocumentBytes,
	})
	if err != nil || len(files) == 0 {
		evidence := map[string]string{}
		if err != nil {
			code := "tree.failed"
			var ce *contract.Error
			if errors.As(err, &ce) && ce.Code != "" {
				code = ce.Code
			}
			evidence["tree_error"] = code
		} else {
			evidence["tree"] = "empty"
		}
		s.noteCandidate(cand, query, evidence)
		return false, nil
	}
	s.repos++
	candIdx := len(s.rep.Candidates)
	s.rep.Candidates = append(s.rep.Candidates, CandidateReport{
		URL:      contract.Redact(cand.URL),
		Provider: cand.Provider,
		QueryID:  query,
		Title:    cand.Title,
		Tree:     len(files),
	})
	s.seq++
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("cand-%d", s.seq),
		SubjectKind: SubjectCandidate,
		SubjectID:   contract.Fingerprint(cand.URL),
		ProviderID:  string(cand.Provider),
		QueryID:     string(query),
		Depth:       0,
		RawURL:      cand.URL,
		Verdict:     VerdictFollowed,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
	treeTruncated := 0
	for _, f := range files {
		f.Provider = cand.Provider
		if len(s.rep.Candidates) >= s.opt.Settings.MaxCandidates {
			if s.discardByLimit(f.URL, cand.Provider, query, 0, ReasonBudgetExhausted, "repository_file") {
				treeTruncated++
			}
			continue
		}
		if err := s.admit(ctx, f, cand.Provider, query, 0); err != nil {
			if treeTruncated > 0 {
				s.rep.Candidates[candIdx].TreeTruncated = treeTruncated
			}
			return true, err
		}
	}
	if treeTruncated > 0 {
		s.rep.Candidates[candIdx].TreeTruncated = treeTruncated
	}
	return true, nil
}

// discardByLimit registra una referencia o candidato omitido por un límite de la
// corrida sin procesarlo. Actualiza los contadores tipados del informe (separados
// de Rejected para no confundirlo con un rechazo por contenido) y deja en
// procedencia un registro `discarded` con el motivo cerrado y la URL redactada. El
// detalle por elemento está acotado; al superar el tope se conserva el conteo total
// y se emite un resumen de procedencia con el mismo motivo. Devuelve false si el
// sujeto ya tenía un desenlace en esta corrida: no se duplica ni se sobrescribe.
func (s *runState) discardByLimit(rawURL string, provider ProviderID, query QueryID, depth int, reason Reason, origin string) bool {
	switch reason {
	case ReasonDepthExceeded, ReasonBudgetExhausted:
	default:
		return false
	}
	fp := canonicalFingerprint(rawURL)
	if _, done := s.settled[fp]; done {
		return false
	}
	s.settled[fp] = struct{}{}
	switch reason {
	case ReasonDepthExceeded:
		s.rep.DepthExceeded++
	case ReasonBudgetExhausted:
		s.rep.BudgetExhausted++
	}
	s.rep.Truncated++
	if s.limitDetail == nil {
		s.limitDetail = map[Reason]int{}
	}
	if s.limitOverflow == nil {
		s.limitOverflow = map[Reason]int{}
	}
	if s.limitDetail[reason] >= maxDetailedLimitDiscards {
		s.limitOverflow[reason]++
		return true
	}
	s.limitDetail[reason]++
	s.seq++
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("limit-%d", s.seq),
		SubjectKind: SubjectCandidate,
		SubjectID:   contract.Fingerprint(rawURL),
		ProviderID:  string(provider),
		QueryID:     string(query),
		Depth:       depth,
		RawURL:      rawURL,
		Verdict:     VerdictDiscarded,
		Reason:      reason,
		Evidence:    map[string]string{"stage": origin},
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
	return true
}

// canonicalFingerprint calcula la huella de la forma canónica cuando la URL es
// canónica; si no lo es, usa la forma raw. Sirve para reconocer el mismo sujeto sin
// alterar el SubjectID que ya persiste la procedencia.
func canonicalFingerprint(rawURL string) string {
	if canonical, ce := CanonicalKey(rawURL); ce == nil {
		return contract.Fingerprint(canonical)
	}
	return contract.Fingerprint(rawURL)
}

// flushTruncationSummaries escribe en procedencia, por motivo, el conteo total de
// truncamientos cuando el detalle individual superó el tope operativo. Sin esto el
// resumen del informe perdería la procedencia de los elementos no detallados.
func (s *runState) flushTruncationSummaries() {
	if s.prov == nil {
		return
	}
	for _, reason := range []Reason{ReasonDepthExceeded, ReasonBudgetExhausted} {
		overflow := s.limitOverflow[reason]
		if overflow <= 0 {
			continue
		}
		total := s.limitDetail[reason] + overflow
		s.seq++
		if rec, err := NewRecord(RecordInput{
			ID:          fmt.Sprintf("limit-summary-%d", s.seq),
			SubjectKind: SubjectCandidate,
			SubjectID:   contract.Fingerprint("limit-summary:" + string(reason)),
			Verdict:     VerdictDiscarded,
			Reason:      reason,
			Evidence: map[string]string{
				"stage":             "limit_summary",
				"omitted_total":     fmt.Sprintf("%d", total),
				"omitted_unwritten": fmt.Sprintf("%d", overflow),
			},
			RunID: s.rep.RunID,
			Now:   s.now(),
		}); err == nil {
			_, _, _ = s.prov.Record(rec)
		}
		// El resumen se escribe una sola vez aunque finishRun y el cierre normal
		// compartan el flush.
		s.limitOverflow[reason] = 0
	}
}

// reject registra una referencia descartada con su motivo tipado (06 §4) y la cuenta
// en el informe. Un descarte nunca es silencioso: el journal conserva la URL redactada
// y el código estable de la causa.
func (s *runState) reject(rawURL string, provider ProviderID, query QueryID, depth int, ce *contract.Error) {
	reason := ReasonOther
	if ce != nil {
		switch ce.Code {
		case "url.userinfo":
			// La URL trae credenciales embebidas: el motor no las usa por su cuenta.
			reason = ReasonAuthRequired
		case "scheme.not_allowed":
			reason = ReasonSchemeNotAllowed
		case "host.budget":
			reason = ReasonBudgetExhausted
		}
	}
	s.rep.Rejected++
	s.settled[canonicalFingerprint(rawURL)] = struct{}{}
	s.seq++
	evidence := map[string]string{}
	if ce != nil && ce.Code != "" {
		evidence["code"] = ce.Code
	}
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("rej-%d", s.seq),
		SubjectKind: SubjectCandidate,
		SubjectID:   contract.Fingerprint(rawURL),
		ProviderID:  string(provider),
		QueryID:     string(query),
		Depth:       depth,
		RawURL:      rawURL,
		Verdict:     VerdictRejected,
		Reason:      reason,
		Evidence:    evidence,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
}

// noteCandidate agrega evidencia a un candidato que sigue el camino normal. Se usa
// cuando la expansión por árbol no prospera: el fallo queda registrado, no oculto.
func (s *runState) noteCandidate(cand Candidate, query QueryID, evidence map[string]string) {
	s.seq++
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("cand-%d", s.seq),
		SubjectKind: SubjectCandidate,
		SubjectID:   contract.Fingerprint(cand.URL),
		ProviderID:  string(cand.Provider),
		QueryID:     string(query),
		Depth:       0,
		RawURL:      cand.URL,
		Verdict:     VerdictFollowed,
		Evidence:    evidence,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
}

// enqueue registra la tarea en la frontier y la agrega a la cola en memoria. La
// frontier no persiste URLs completas (D6), así que la asociación task_id → URL vive
// solo en esta corrida; --resume reconsulta los proveedores y salta las tareas que ya
// alcanzaron un estado terminal.
func (s *runState) enqueue(canonical string, depth int, provider ProviderID, query QueryID, host string) error {
	// La referencia queda seguida: no puede contarse después como truncada.
	s.settled[contract.Fingerprint(canonical)] = struct{}{}
	rec, err := s.frontier.Enqueue(canonical, depth)
	if err != nil {
		return err
	}
	if _, ok := s.queued[rec.TaskID]; ok {
		return nil
	}
	s.queued[rec.TaskID] = struct{}{}
	if rec.State.Terminal() {
		return nil
	}
	s.queue = append(s.queue, queueItem{
		canonical: canonical,
		depth:     depth,
		provider:  provider,
		query:     query,
		host:      host,
		taskID:    rec.TaskID,
	})
	return nil
}

// claimHost aplica el presupuesto de hosts distintos. Un host ya conocido no consume
// presupuesto; uno nuevo se rechaza si el tope ya se alcanzó.
func (s *runState) claimHost(host string) bool {
	if _, known := s.hosts[host]; known {
		return true
	}
	if s.opt.Settings.MaxHosts > 0 && len(s.hosts) >= s.opt.Settings.MaxHosts {
		return false
	}
	s.hosts[host] = struct{}{}
	return true
}

func (s *runState) schemeAllowed(canonical string) bool {
	if len(s.opt.Settings.AllowedSchemes) == 0 {
		return true
	}
	scheme := ""
	if i := strings.Index(canonical, "://"); i > 0 {
		scheme = canonical[:i]
	}
	for _, a := range s.opt.Settings.AllowedSchemes {
		if a == scheme {
			return true
		}
	}
	return false
}

// drain ejecuta el BFS: consume la cola en orden FIFO determinista hasta vaciarla o
// agotar presupuesto. Un presupuesto agotado marca las tareas restantes como
// budget_exhausted en la frontier, nunca se descartan en silencio.
func (s *runState) drain(ctx context.Context) error {
	for len(s.queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		item := s.queue[0]
		s.queue = s.queue[1:]
		if s.budget {
			_ = s.markBudget(item.taskID)
			continue
		}
		if item.depth > s.opt.Settings.MaxDepth {
			_ = s.markSkipped(item.taskID, "depth_exceeded")
			continue
		}
		if s.opt.Settings.MaxDocuments > 0 && s.seenDoc >= s.opt.Settings.MaxDocuments {
			s.budget = true
			_ = s.markBudget(item.taskID)
			continue
		}
		// Los topes por proveedor y por dominio son locales: saltan solo el elemento
		// afectado. Marcarlos como presupuesto global detendría el run entero y
		// anularía la distribución entre proveedores.
		if item.provider != "" {
			if max := s.opt.Settings.MaxDocumentsPerProvider; max > 0 && s.perProv[item.provider] >= max {
				_ = s.markBudget(item.taskID)
				continue
			}
		}
		if max := s.opt.Settings.MaxDocumentsPerDomain; max > 0 && s.perHost[item.host] >= max {
			_ = s.markBudget(item.taskID)
			continue
		}
		if err := s.fetch(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (s *runState) markSkipped(taskID, reason string) error {
	_, err := s.frontier.Append(taskID, EvLogSkipped, TaskData{Reason: reason})
	return err
}

func (s *runState) markBudget(taskID string) error {
	_, err := s.frontier.Append(taskID, EvLogBudgetExhausted, TaskData{Reason: "budget_exhausted"})
	return err
}

// fetch descarga un elemento de la cola y refleja el desenlace en la frontier. El
// orden de eventos se elige después de conocer el resultado del crawler para no
// escribir una transición que G no permite (por ejemplo, fetching → skipped).
func (s *runState) fetch(ctx context.Context, item queueItem) error {
	res := s.crawler.Fetch(ctx, Candidate{URL: item.canonical, Provider: item.provider, QueryID: item.query})
	if err := ctx.Err(); err != nil {
		return err
	}
	switch {
	case res.Document != nil:
		return s.consumeDocument(item, res)
	case res.State == CrawlSkipped:
		return s.markSkipped(item.taskID, res.Reason)
	case res.State == CrawlPending:
		// Cancelación o plazo: la tarea queda pendiente para una reanudación.
		return nil
	case res.State == CrawlRetryWait:
		if retriesExhausted(item.attempts, s.opt.Settings.RetryMaxAttempts) {
			return s.failPermanent(item, res.Reason)
		}
		item.attempts++
		if err := s.rearm(item, res.Reason); err != nil {
			return err
		}
		s.queue = append(s.queue, item)
		return nil
	default:
		return s.failPermanent(item, res.Reason)
	}
}

// consumeDocument registra el documento, extrae sus canales y referencias, y encola
// las referencias hijas en orden canónico determinista.
func (s *runState) consumeDocument(item queueItem, res CrawlResult) error {
	doc := res.Document
	if err := s.advanceFetched(item.taskID); err != nil {
		return err
	}
	ext := Extract(ExtractionInput{
		Body:             doc.Body,
		ContentType:      doc.ContentType,
		BaseURL:          doc.FinalURL,
		Source:           contract.SourceID{Kind: contract.SourceDiscovered, Label: contract.Redact(item.canonical), Digest: contract.Fingerprint(item.canonical)},
		Truncated:        doc.Truncated,
		MaxDocumentBytes: s.opt.Settings.MaxDocumentBytes,
		MaxReferences:    s.opt.Settings.MaxReferences,
		MaxNodes:         s.opt.Settings.MaxParserNodes,
		MinConfidence:    s.opt.Settings.MinConfidence,
		SniffBytes:       s.opt.Settings.SniffBytes,
	})
	if _, err := s.frontier.Append(item.taskID, EvLogExtracted, TaskData{
		Reason: ext.Code, Fingerprint: doc.SHA256, Redacted: contract.Redact(doc.FinalURL),
	}); err != nil {
		return err
	}
	s.seenDoc++
	if item.provider != "" {
		s.perProv[item.provider]++
	}
	s.perHost[item.host]++
	docIdx := len(s.rep.Documents)
	s.rep.Documents = append(s.rep.Documents, DocumentReport{
		URL:        contract.Redact(doc.FinalURL),
		SHA256:     doc.SHA256,
		State:      string(ext.State),
		Kind:       ext.Kind.String(),
		Document:   reportDocument(ext),
		Code:       ext.Code,
		Class:      ext.Class,
		References: len(ext.References),
		Channels:   len(ext.Channels),
		Truncated:  ext.Truncated,
	})
	s.seq++
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("doc-%d", s.seq),
		SubjectKind: SubjectDocument,
		SubjectID:   doc.SHA256,
		Depth:       item.depth,
		RawURL:      doc.FinalURL,
		Verdict:     VerdictFollowed,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
	if len(ext.Channels) > 0 {
		s.emitSource(item, doc, ext)
	}
	for _, ref := range sortedReferences(ext.References) {
		if item.depth >= s.opt.Settings.MaxDepth {
			// Algunas referencias quedan fuera por profundidad: cada una se registra
			// como descarte por límite con su motivo tipado, nunca en silencio.
			if s.discardByLimit(ref.URL, item.provider, item.query, item.depth+1, ReasonDepthExceeded, "reference_depth") {
				s.rep.Documents[docIdx].ReferencesOmitted++
			}
			continue
		}
		childCanonical, ce := CanonicalKey(ref.URL)
		if ce != nil {
			s.reject(ref.URL, item.provider, item.query, item.depth+1, ce)
			continue
		}
		if !s.schemeAllowed(childCanonical) {
			s.reject(ref.URL, item.provider, item.query, item.depth+1, NewError(contract.ClassUnsupported, "admit", "scheme.not_allowed", false,
				"esquema no permitido por la configuración", nil))
			continue
		}
		childURL, perr := url.Parse(childCanonical)
		if perr != nil || childURL.Hostname() == "" {
			continue
		}
		childHost := childURL.Hostname()
		if !s.claimHost(childHost) {
			s.reject(ref.URL, item.provider, item.query, item.depth+1, NewError(contract.ClassLimit, "admit", "host.budget", false,
				"tope de hosts alcanzado", nil))
			continue
		}
		if err := s.enqueue(childCanonical, item.depth+1, item.provider, item.query, childHost); err != nil {
			return err
		}
	}
	_, err := s.frontier.Append(item.taskID, EvLogDone, TaskData{Depth: item.depth})
	return err
}

// emitSource asigna la identidad de fuente descubierta a cada canal y lo entrega al
// integrador. La URL completa solo vive en memoria.
func (s *runState) emitSource(item queueItem, doc *Document, ext ExtractionResult) {
	chans := make([]contract.Channel, len(ext.Channels))
	copy(chans, ext.Channels)
	for i := range chans {
		ref := chans[i].URL
		if ref == "" {
			ref = chans[i].RawURL
		}
		chans[i].Source = DiscoveredSourceID(ref)
	}
	// El tope de canales acota lo entregado al validador, no lo extraído: el documento
	// conserva el total y el informe expone la diferencia en ChannelsExtracted.
	if max := s.opt.Settings.MaxChannels; max > 0 {
		remaining := max - s.channels
		if remaining <= 0 {
			return
		}
		if len(chans) > remaining {
			chans = chans[:remaining]
		}
	}
	src := DiscoveredSource{
		SourceID:   contract.Fingerprint(item.canonical),
		RawURL:     doc.FinalURL,
		Label:      contract.Redact(item.canonical),
		RunID:      s.rep.RunID,
		Depth:      item.depth,
		ProviderID: string(item.provider),
		QueryID:    string(item.query),
	}
	evidence := map[string]string{"source_kind": ext.Kind.String()}
	if src.ProviderID != "" {
		evidence["source_provider"] = src.ProviderID
	}
	if src.QueryID != "" {
		evidence["source_query"] = src.QueryID
	}
	s.channels += len(chans)
	s.rep.Sources = append(s.rep.Sources, SourceReport{
		URL:      contract.Redact(item.canonical),
		Kind:     ext.Kind.String(),
		Channels: len(chans),
	})
	s.seq++
	if rec, err := NewRecord(RecordInput{
		ID:          fmt.Sprintf("src-%d", s.seq),
		SubjectKind: SubjectSource,
		SubjectID:   src.SourceID,
		Depth:       item.depth,
		RawURL:      doc.FinalURL,
		Verdict:     VerdictKept,
		Evidence:    evidence,
		RunID:       s.rep.RunID,
		Now:         s.now(),
	}); err == nil {
		_, _, _ = s.prov.Record(rec)
	}
	if s.opt.OnSource != nil {
		s.opt.OnSource(src, chans)
	}
}

func (s *runState) advanceFetched(taskID string) error {
	if _, err := s.frontier.Append(taskID, EvLogLease, TaskData{Reason: "lease"}); err != nil {
		return err
	}
	if _, err := s.frontier.Append(taskID, EvLogFetchStart, TaskData{}); err != nil {
		return err
	}
	_, err := s.frontier.Append(taskID, EvLogFetched, TaskData{})
	return err
}

func (s *runState) rearm(item queueItem, reason string) error {
	if _, err := s.frontier.Append(item.taskID, EvLogLease, TaskData{Reason: "lease"}); err != nil {
		return err
	}
	if _, err := s.frontier.Append(item.taskID, EvLogFetchStart, TaskData{}); err != nil {
		return err
	}
	if _, err := s.frontier.Append(item.taskID, EvLogDeferred, TaskData{Reason: reason, Attempts: item.attempts}); err != nil {
		return err
	}
	_, err := s.frontier.Append(item.taskID, EvLogRetryReady, TaskData{Attempts: item.attempts})
	return err
}

// retriesExhausted informa si un elemento que falló de forma reintentable ya
// consumió su presupuesto. attempts cuenta los reintentos ya hechos; maxAttempts es
// el total de intentos permitido (config `retry.max_attempts`), nunca un valor fijo.
func retriesExhausted(attempts, maxAttempts int) bool {
	if maxAttempts < 1 {
		maxAttempts = 1
	}
	return attempts >= maxAttempts-1
}

func (s *runState) failPermanent(item queueItem, reason string) error {
	if _, err := s.frontier.Append(item.taskID, EvLogLease, TaskData{Reason: "lease"}); err != nil {
		return err
	}
	if _, err := s.frontier.Append(item.taskID, EvLogFetchStart, TaskData{}); err != nil {
		return err
	}
	_, err := s.frontier.Append(item.taskID, EvLogFailedPermanent, TaskData{Reason: reason, Depth: item.depth})
	return err
}

func sortedReferences(refs []Reference) []Reference {
	out := make([]Reference, len(refs))
	copy(out, refs)
	sort.SliceStable(out, func(i, j int) bool { return out[i].URL < out[j].URL })
	return out
}

func writeReport(runDir string, rep RunReport) error {
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		return fmt.Errorf("descubrimiento: crear directorio de corrida: %w", err)
	}
	if err := os.Chmod(runDir, 0o700); err != nil {
		return fmt.Errorf("descubrimiento: permisos de corrida: %w", err)
	}
	path := filepath.Join(runDir, "report.json")
	return atomicfile.Publish(path, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.SetEscapeHTML(false)
		return enc.Encode(rep)
	}, func(data []byte) error {
		var check RunReport
		if err := json.Unmarshal(data, &check); err != nil {
			return fmt.Errorf("informe ilegible: %w", err)
		}
		return nil
	})
}

// MarshalReport serializa un informe de forma determinista y sin escapar HTML.
func MarshalReport(rep RunReport) ([]byte, error) {
	var buf []byte
	w := &sliceWriter{buf: &buf}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(rep); err != nil {
		return nil, err
	}
	return buf, nil
}

type sliceWriter struct{ buf *[]byte }

func (s *sliceWriter) Write(p []byte) (int, error) {
	*s.buf = append(*s.buf, p...)
	return len(p), nil
}

// reportDocument expone el documento declarado solo cuando aporta precisión al
// rechazo: un formato no soportado se nombra ("w3u"), mientras los documentos ya
// descritos por Kind no duplican la etiqueta.
func reportDocument(ext ExtractionResult) string {
	if ext.State != ExtractUnsupportedFormat {
		return ""
	}
	return ext.Document
}

package discovery

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"scanneriptv/internal/atomicfile"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/jobs"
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
	PageSize                int
	MaxPages                int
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
	StallTimeout     time.Duration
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
	// UserAgent es el identificador único compartido por crawler y proveedores.
	// Vacío usa UserAgent("") para construcciones directas en pruebas.
	UserAgent string
	Now       func() time.Time
}

// ProviderReport resume la participación de un proveedor en la corrida e
// incluye su estado de inventario: disponibilidad, requisitos exactos,
// inicialización, ejecución y métricas físicas independientes.
type ProviderReport struct {
	ID           ProviderID        `json:"id"`
	Status       ProviderStatus    `json:"status"`
	Capabilities string            `json:"capabilities,omitempty"`
	Availability AvailabilityState `json:"availability,omitempty"`
	Requirements []Requirement     `json:"requirements,omitempty"`
	Executed     bool              `json:"executed,omitempty"`
	Queries      int               `json:"queries"`
	// EffectiveQueries y CachedQueries separan las consultas que hicieron
	// trabajo físico fresco de las resueltas por una extracción ya contabilizada.
	EffectiveQueries int `json:"effective_queries"`
	CachedQueries    int `json:"cached_queries"`
	// Channels y UniqueChannels son los canales en bruto y distintos extraídos
	// para este proveedor (índices y documentos), no solo los entregados.
	Channels       int    `json:"channels"`
	UniqueChannels int    `json:"unique_channels"`
	Candidates     int    `json:"candidates"`
	Downloads      int    `json:"downloads,omitempty"`
	DocsParsed     int    `json:"processed_documents,omitempty"`
	InitError      string `json:"init_error,omitempty"`
	Error          string `json:"error,omitempty"`
}

// QueryReport describe una consulta efectiva (o prevista en dry-run).
type QueryReport struct {
	Provider   ProviderID `json:"provider"`
	QueryID    QueryID    `json:"query_id"`
	Text       string     `json:"text"`
	Candidates int        `json:"candidates"`
	Pages      int        `json:"pages,omitempty"`
	StopReason string     `json:"stop_reason,omitempty"`
	Partial    bool       `json:"partial,omitempty"`
	// Cached indica que la consulta se resolvió íntegramente reutilizando una
	// extracción ya contabilizada (no hizo trabajo físico nuevo).
	Cached bool   `json:"cached,omitempty"`
	Error  string `json:"error,omitempty"`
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
	// Relevance es la decisión explicable de precisión (T2.3). Nunca sustituye
	// a L0–L5: una referencia relevante puede ser no funcional.
	RelevanceState string   `json:"relevance_state,omitempty"`
	RelevanceScore int      `json:"relevance_score,omitempty"`
	Reasons        []string `json:"reasons,omitempty"`
	SourceEvidence string   `json:"source_evidence,omitempty"`
}

// DocumentReport describe un documento descargado y extraído.
type DocumentReport struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256,omitempty"`
	State  string `json:"state"`
	Kind   string `json:"kind,omitempty"`
	// Depth es la profundidad real a la que se consumió el documento; alimenta
	// el presupuesto de profundidad del informe (T1.2).
	Depth int `json:"depth,omitempty"`
	// Document nombra el documento declarado cuando el formato no está soportado
	// (por ejemplo "w3u"): el rechazo queda preciso en el reporte por fuente.
	Document   string              `json:"document,omitempty"`
	Code       string              `json:"code,omitempty"`
	Class      contract.ErrorClass `json:"class,omitempty"`
	References int                 `json:"references"`
	// ReferencesOmitted cuenta las referencias del documento no seguidas por
	// `max_depth` (`depth_exceeded`), con su motivo en procedencia e informe.
	ReferencesOmitted int `json:"references_omitted,omitempty"`
	// ReferencesDropped cuenta las referencias recortadas por el tope de
	// extracción (500 por documento); alimenta `reasons.reference_limit`.
	ReferencesDropped int  `json:"references_dropped,omitempty"`
	Channels          int  `json:"channels"`
	Truncated         bool `json:"truncated,omitempty"`
	// H3/H4 y su motivo (T4.1), más el diagnóstico redactado (T4.2).
	HasReferences    bool       `json:"has_references"`
	HasChannels      bool       `json:"has_channels"`
	ExtractionReason string     `json:"extraction_reason,omitempty"`
	Diagnostic       Diagnostic `json:"diagnostic,omitempty"`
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
	// ChannelsExtracted cuenta los canales en bruto extraídos de documentos e
	// índices, una sola vez por extracción y antes de deduplicar o acotar. La
	// diferencia con Channels es el trabajo acotado.
	ChannelsExtracted int `json:"channels_extracted"`
	// ChannelsExtractedUnique, ChannelsDuplicate y ChannelsLimited desglosan
	// los extraídos: huellas distintas, repeticiones descartadas y canales
	// retenidos por MaxChannels. Channels conserva los entregados (emitted).
	ChannelsExtractedUnique int `json:"channels_extracted_unique"`
	ChannelsDuplicate       int `json:"channels_duplicate"`
	ChannelsLimited         int `json:"channels_limited"`
	// Rejected cuenta referencias descartadas con motivo tipado.
	Rejected int `json:"rejected,omitempty"`
	// Truncated cuenta referencias/candidatos omitidos por límites sin procesarse
	// (no son rechazos por contenido). DepthExceeded y BudgetExhausted desglosan el
	// total con los motivos cerrados de procedencia (06 §4).
	Truncated       int `json:"truncated,omitempty"`
	DepthExceeded   int `json:"depth_exceeded,omitempty"`
	BudgetExhausted int `json:"budget_exhausted,omitempty"`
}

// Estados del objeto individual de canal (T1.1). Un canal extraído nunca
// desaparece por un límite de emisión: queda `limited` con su motivo.
const (
	ChannelStateExtracted  = "extracted"
	ChannelStateLimited    = "limited"
	ChannelStateEmitted    = "emitted"
	ChannelStateValidated  = "validated"
	ChannelStateDiscarded  = "discarded"
	ChannelStatePending    = "pending"
	ChannelStateExported   = "exported"
	ChannelStateDuplicated = "discarded" // alias explícito para motivos de repetición
)

// Modelos del informe. Los informes anteriores a T1.1 no tenían el campo y se
// leen como `legacy_unknown`, sin reescribirlos ni perder su contenido.
const (
	ResultModelV2     = "v2"
	ResultModelLegacy = "legacy_unknown"
)

// Motivos aditivos de T1.2, separados del vocabulario de procedencia para no
// confundir un corte por presupuesto con un rechazo por contenido.
const (
	ReasonChannelLimit   = "channel_limit"
	ReasonReferenceLimit = "reference_limit"
)

// ChannelReport es el objeto individual de un canal extraído (T1.1). La URL se
// conserva redactada (D6); el estado distingue lo entregado de lo acotado.
type ChannelReport struct {
	ChannelID    string     `json:"channel_id"`
	Fingerprint  string     `json:"fingerprint,omitempty"`
	ExtractionID string     `json:"extraction_id,omitempty"`
	RawURL       string     `json:"raw_url"`
	Name         string     `json:"name,omitempty"`
	Group        string     `json:"group,omitempty"`
	State        string     `json:"state"`
	Reason       string     `json:"reason,omitempty"`
	Provider     ProviderID `json:"provider,omitempty"`
	QueryID      QueryID    `json:"query_id,omitempty"`
	DocumentID   string     `json:"document_id,omitempty"`
}

// BudgetPhaseReport es el presupuesto efectivo de una fase (T1.2). `used` es lo
// consumido, no lo descartado, y `reason` nombra el corte cuando lo hubo.
type BudgetPhaseReport struct {
	Phase    string `json:"phase"`
	Limit    int    `json:"limit"`
	Used     int    `json:"used"`
	Reason   string `json:"reason,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// ValidationObservationReport reutiliza contract.Verdict como única fuente de
// verdad: guarda el estado y el nivel ya calculados, nunca una reclasificación.
type ValidationObservationReport struct {
	ObsID      string `json:"obs_id"`
	ChannelID  string `json:"channel_id"`
	Verdict    string `json:"verdict"`
	Level      string `json:"level"`
	Attempts   int    `json:"attempts,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
}

// RunSummary agrupa los resúmenes del informe. `validation` es aditivo: un
// informe antiguo no lo tiene y se lee como legacy_unknown sin pérdida.
type RunSummary struct {
	Validation *ValidationSummary `json:"validation,omitempty"`
}

// ValidationSummary es el resumen aditivo de validación (T1.3). Separa el
// instante observado del instante de escritura y conserva duración y observación
// por canal sin reimplementar classify.
type ValidationSummary struct {
	Total         int                           `json:"total"`
	Functional    int                           `json:"functional"`
	WithWarnings  int                           `json:"with_warnings"`
	NonFunctional int                           `json:"non_functional"`
	Indeterminate int                           `json:"indeterminate"`
	StateCounts   map[string]int                `json:"state_counts"`
	LevelCounts   map[string]int                `json:"level_counts"`
	DurationMs    int64                         `json:"duration_ms,omitempty"`
	ObservedAt    time.Time                     `json:"observed_at,omitempty"`
	WrittenAt     time.Time                     `json:"written_at,omitempty"`
	Observations  []ValidationObservationReport `json:"observations,omitempty"`
}

// MetricsReport separa explícitamente las magnitudes del descubrimiento:
// consultas ejecutadas (y cuántas fueron efectivas o cacheadas), descargas
// físicas, documentos procesados, fuentes únicas, canales extraídos en bruto y
// únicos, duplicados, limitados, emitidos, validados y exportados.
type MetricsReport struct {
	QueriesExecuted   int `json:"queries_executed"`
	QueriesEffective  int `json:"queries_effective"`
	QueriesCached     int `json:"queries_cached"`
	PhysicalDownloads int `json:"physical_downloads"`
	DocumentsHandled  int `json:"processed_documents"`
	UniqueSources     int `json:"unique_sources"`
	ExtractedChannels int `json:"extracted_channels"`
	// ExtractedUniqueChannels cuenta huellas distintas entre los extraídos.
	ExtractedUniqueChannels int `json:"extracted_unique_channels"`
	DuplicateChannels       int `json:"duplicate_channels"`
	LimitedChannels         int `json:"limited_channels"`
	EmittedChannels         int `json:"emitted_channels"`
	// UniqueChannels conserva la etiqueta histórica: huellas distintas entre
	// todos los objetos de canal del informe (incluye limitados). Coincide con
	// ExtractedUniqueChannels.
	UniqueChannels    int `json:"unique_channels"`
	ValidatedChannels int `json:"validated_channels"`
	ExportedChannels  int `json:"exported_channels"`
}

// RunReport es el informe determinista de la corrida. No contiene credenciales ni
// URLs completas: todas las URLs pasan por contract.Redact (D6). Los campos
// ResultModel, Channels, BudgetPhases, Reasons y Summary son aditivos (T1.1–T1.3).
type RunReport struct {
	Version     int               `json:"version"`
	ResultModel string            `json:"result_model,omitempty"`
	RunID       string            `json:"run_id"`
	DryRun      bool              `json:"dry_run"`
	Providers   []ProviderReport  `json:"providers"`
	Metrics     MetricsReport     `json:"metrics"`
	Queries     []QueryReport     `json:"queries"`
	Candidates  []CandidateReport `json:"candidates"`
	Documents   []DocumentReport  `json:"documents"`
	Sources     []SourceReport    `json:"sources"`
	// Channels conserva un objeto por canal extraído, incluidos los acotados por
	// MaxChannels. La URL está redactada; el estado y el motivo explican cada entrega.
	Channels []ChannelReport `json:"channels,omitempty"`
	// BudgetPhases y Reasons hacen visibles los límites y sus motivos sin alterar
	// los contadores históricos conservados en Budget, Rejected y Truncated.
	BudgetPhases []BudgetPhaseReport `json:"budget_phases,omitempty"`
	Reasons      map[string]int      `json:"reasons,omitempty"`
	// Summary.validation es el resumen de validación adjuntado antes de publicar.
	Summary *RunSummary `json:"summary,omitempty"`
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

// ResultModelName declara el modelo del informe. Un informe sin el campo
// aditivo es `legacy_unknown`: se lee sin pérdida y nunca se reescribe.
func (r RunReport) ResultModelName() string {
	if r.ResultModel == "" {
		return ResultModelLegacy
	}
	return r.ResultModel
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
	if strings.TrimSpace(opt.UserAgent) == "" {
		opt.UserAgent = UserAgent("")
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
		Version:      reportVersion,
		ResultModel:  ResultModelV2,
		RunID:        runID,
		DryRun:       opt.DryRun,
		Providers:    []ProviderReport{},
		Queries:      []QueryReport{},
		Candidates:   []CandidateReport{},
		Documents:    []DocumentReport{},
		Sources:      []SourceReport{},
		Channels:     []ChannelReport{},
		BudgetPhases: []BudgetPhaseReport{},
		Reasons:      map[string]int{},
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
		rep.Metrics = metricsOf(nil, rep)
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
	statePagination := map[string]PageProgress{}
	var stateCounters *RunCounters
	if opt.Resume {
		rc, err := ReadRunConfig(runDir)
		if err != nil {
			return RunReport{}, err
		}
		if rc.ConfigDigest != digest {
			return RunReport{}, fmt.Errorf("descubrimiento: la configuración relevante no coincide con la corrida %s", runID)
		}
		// Los objetos de canal persistidos conservan su identidad: no se regeneran
		// ni se pierden al reanudar. El presupuesto de emisión continúa donde quedó.
		prior, err := loadPersistedChannels(runDir)
		if err != nil {
			return RunReport{}, err
		}
		rep.Channels = prior
		pagination, err := loadPagination(runDir)
		if err != nil {
			return RunReport{}, err
		}
		statePagination = pagination
		stateCounters, err = loadRunCounters(runDir)
		if err != nil {
			return RunReport{}, err
		}
		if err := archivePriorReport(runDir); err != nil {
			return RunReport{}, err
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
				UserAgent:    opt.UserAgent,
			}),
			UserAgent:           opt.UserAgent,
			AllowedContentTypes: opt.Settings.AllowedContentTypes,
			MaxWireBytes:        opt.Settings.MaxWireBytes,
			MaxDocumentBytes:    opt.Settings.MaxDocumentBytes,
			RobotsTTL:           opt.Settings.RobotsCacheTTL,
			Heartbeat:           heartbeatFor(opt.Settings.StallTimeout),
			StallTimeout:        opt.Settings.StallTimeout,
			RetryAttempts:       opt.Settings.RetryMaxAttempts,
			RetryBase:           opt.Settings.Backoff.Base,
			RetryFactor:         opt.Settings.Backoff.Factor,
			RetryJitter:         opt.Settings.Backoff.Jitter,
			RetryCap:            opt.Settings.Backoff.Cap,
			RetrySeed:           retrySeed,
			Clock:               now,
		})
	}

	events, err := OpenDiscoveryEvents(runDir, runID, now)
	if err != nil {
		return RunReport{}, err
	}
	defer func() { _ = events.Close() }()
	events.Emit("run_started", runID, map[string]any{"digest": digest})

	state := &runState{
		opt:             opt,
		rep:             &rep,
		now:             now,
		crawler:         crawler,
		frontier:        frontier,
		prov:            provStore,
		events:          events,
		pagination:      statePagination,
		runDir:          runDir,
		seed:            retrySeed,
		channels:        countEmitted(rep.Channels),
		channelReg:      newChannelRegistry(rep.Channels),
		seenCand:        map[string]struct{}{},
		queued:          map[string]struct{}{},
		hosts:           map[string]struct{}{},
		perHost:         map[string]int{},
		perProv:         map[ProviderID]int{},
		candProv:        map[ProviderID]int{},
		emittedChFP:     seedEmittedChannels(rep.Channels),
		indexSourceIdx:  seedIndexSources(rep.Sources),
		indexSourceNode: map[string]string{},
		indexSeen:       map[string]struct{}{},
		nodeByFP:        map[string]string{},
		limitDetail:     map[Reason]int{},
		limitOverflow:   map[Reason]int{},
		settled:         map[string]struct{}{},
	}

	state.restoreCounters(stateCounters)
	// Al reanudar, los contadores pueden restaurar rep.Sources y rep.Channels:
	// reindexarlos aquí evita duplicar fuentes o reenviar canales ya entregados.
	state.emittedChFP = seedEmittedChannels(rep.Channels)
	state.indexSourceIdx = seedIndexSources(rep.Sources)

	queries := GenerateQueries(opt.Seeds, opt.Settings.MaxCandidates)

	allowedProviders := 0
	failedProviders := 0
	for _, p := range providers {
		pr := newProviderReport(p)
		if !pr.Availability.Operational() {
			// No se consulta: el run sigue y el motivo/requisito queda visible.
			rep.Providers = append(rep.Providers, finishProviderFor(p, pr, false))
			continue
		}
		allowedProviders++
		pr.Executed = true
		providerQuotaExhausted := false
		providerNode := state.provNode("prov-"+string(p.ID()), SubjectProvider, string(p.ID()), "",
			p.ID(), "", 0, "", VerdictFollowed, "",
			map[string]string{"capabilities": p.Capabilities().String(), "status": string(p.Status())})
		if state.rootNode == "" {
			state.rootNode = providerNode
		}
		providerFailed := false
		for _, text := range queries {
			if providerQuotaExhausted {
				break
			}
			if err := runCtx.Err(); err != nil {
				return finishRun(state, rep, err)
			}
			maxPages := opt.Settings.MaxPages
			if maxPages <= 0 {
				maxPages = 1
			}
			q := Query{
				Text:       text,
				MaxResults: opt.Settings.MaxCandidates,
				PageSize:   opt.Settings.PageSize,
				Budget: QueryBudget{
					MaxPages: maxPages,
					MaxBytes: opt.Settings.MaxWireBytes,
				},
			}
			q.ID = QueryIDFor(p.ID(), q)
			queryNode := state.provNode("query-"+string(q.ID), SubjectQuery, string(q.ID), providerNode,
				p.ID(), q.ID, 0, "", VerdictFollowed, "",
				map[string]string{"text": contract.Redact(text), "pages": strconv.Itoa(maxPages)})
			state.nodeByFP["query:"+string(q.ID)] = queryNode
			qr := QueryReport{Provider: p.ID(), QueryID: q.ID, Text: text}
			pkey := paginationKey(p.ID(), q.ID)
			progress := state.pagination[pkey]

			admitPage := func(cands []Candidate) error {
				pr.Candidates += len(cands)
				for _, cand := range cands {
					cand.Provider = p.ID()
					if !state.canAdmitCandidate(p.ID()) {
						state.discardByLimit(cand.URL, p.ID(), q.ID, 0, ReasonBudgetExhausted, "provider_candidate")
						continue
					}
					expanded, xerr := state.expandRepository(runCtx, p, cand, q.ID)
					if xerr != nil {
						return xerr
					}
					if expanded {
						continue
					}
					if err := state.admit(runCtx, cand, p.ID(), q.ID, 0); err != nil {
						return err
					}
					state.events.Emit("candidate", contract.Fingerprint(cand.URL), map[string]any{
						"url": redactedURL(cand.URL), "provider": string(p.ID()), "query": string(q.ID),
					})
				}
				return nil
			}

			pr.Queries++
			state.events.Emit("provider_query", string(q.ID), map[string]any{
				"provider": string(p.ID()), "text": text, "max_pages": maxPages,
			})
			if progress.terminal() {
				// La reanudación no repite páginas ya cerradas.
				qr.Pages, qr.StopReason = progress.Pages, progress.StopReason
				qr.Cached = progress.Cached
				rep.Queries = append(rep.Queries, qr)
				continue
			}
			pageNum := progress.NextPage
			if pageNum <= 0 {
				pageNum = 1
			}
			queryPages := 0
			allCached := true
			cursor := Page{Number: pageNum, Cursor: progress.NextCursor}
			seenCursors := map[string]struct{}{}
			if cursor.Cursor != "" {
				seenCursors[cursorKey(p.ID(), q.ID, cursor)] = struct{}{}
			}
			for pageNum <= maxPages {
				if err := runCtx.Err(); err != nil {
					qr.StopReason = "cancelled"
					qr.Error = errorString(err)
					break
				}
				searchCtx := runCtx
				var cancel context.CancelFunc
				if opt.Settings.ProviderTimeout > 0 {
					searchCtx, cancel = context.WithTimeout(runCtx, opt.Settings.ProviderTimeout)
				}
				res, serr := searchProvider(searchCtx, p, q, cursor)
				if cancel != nil {
					cancel()
				}
				if serr != nil {
					qr.Error = errorString(serr)
					qr.StopReason = "provider_error"
					providerFailed = true
					allCached = false
					break
				}
				qr.Pages++
				queryPages++
				progress.Pages++
				qr.Candidates += len(res.Candidates)
				if res.Partial {
					qr.Partial = true
				}
				if err := admitPage(res.Candidates); err != nil {
					rep.Providers = append(rep.Providers, finishProviderFor(p, pr, providerFailed))
					return finishRun(state, rep, err)
				}
				// Defecto B: los canales del índice conservan su objeto completo
				// y se entregan a la validación L0–L5 sin degradarse.
				processed := state.emitIndexChannels(res.Channels, p.ID(), q.ID, res.SourceEvidence,
					res.indexSourceURL, res.indexSourceKind)
				// Una página es cacheada cuando el proveedor reutilizó una
				// extracción existente, o cuando solo devolvió canales de un índice
				// ya incorporado al informe. Así las consultas semilla repetidas
				// dejan de inflar el trabajo efectivo.
				pageCached := res.cachedExtraction ||
					(len(res.Channels) > 0 && len(res.Candidates) == 0 && !processed)
				if !pageCached {
					allCached = false
				}
				tokenHash := ""
				if res.Next != nil {
					sum := sha256.Sum256([]byte(cursorKey(p.ID(), q.ID, *res.Next)))
					tokenHash = hex.EncodeToString(sum[:8])
				}
				state.events.Emit("provider_page", string(q.ID), map[string]any{
					"provider": string(p.ID()), "query_id": string(q.ID), "page_index": pageNum,
					"next_token_hash": tokenHash, "count": len(res.Candidates),
					"stop_reason": res.StopReason,
				})
				progress.Provider, progress.QueryID = string(p.ID()), string(q.ID)
				if res.Next != nil {
					progress.NextPage, progress.NextCursor = res.Next.Number, res.Next.Cursor
					if progress.NextPage <= 0 {
						progress.NextPage = pageNum + 1
					}
				} else {
					progress.NextPage = pageNum + 1
				}
				stop := ""
				switch {
				case res.Quota.Exhausted:
					stop = "quota_exhausted"
				case pageNum >= maxPages:
					// El proveedor pudo devolver Next: el corte lo pone la
					// configuración, no el agotamiento real de resultados.
					stop = "max_pages"
				case res.Next == nil:
					stop = firstNonEmpty(res.StopReason, "exhausted")
				}
				if stop == "" {
					nkey := cursorKey(p.ID(), q.ID, *res.Next)
					if _, repeated := seenCursors[nkey]; repeated {
						stop = "cursor_repeat"
					} else {
						seenCursors[nkey] = struct{}{}
					}
				}
				if stop != "" {
					qr.StopReason, progress.StopReason = stop, stop
					break
				}
				cursor = *res.Next
				pageNum = cursor.Number
				if pageNum <= 0 {
					pageNum++
				}
				progress.NextPage, progress.NextCursor = pageNum, cursor.Cursor
			}
			if qr.StopReason == "" {
				qr.StopReason, progress.StopReason = "max_pages", "max_pages"
			}
			qr.Cached = queryPages > 0 && allCached && qr.Error == ""
			progress.Cached = qr.Cached
			state.pagination[pkey] = progress
			rep.Queries = append(rep.Queries, qr)
			if qr.StopReason == "quota_exhausted" {
				providerQuotaExhausted = true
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
		rep.Providers = append(rep.Providers, finishProviderFor(p, pr, providerFailed))
	}

	// BFS real: se drena la cola persistente hasta vaciarla o agotar presupuesto.
	// Las referencias extraídas de un documento se encolan y se rastrean aquí, no
	// quedan como trabajo anunciado.
	if err := state.drain(runCtx); err != nil {
		return finishRun(state, rep, err)
	}

	rep = finalizeReport(state, rep)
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

// newProviderReport construye el inventario del proveedor antes de ejecutar:
// disponibilidad derivada, requisitos exactos y error de inicialización si lo hay.
func newProviderReport(p Provider) ProviderReport {
	pr := ProviderReport{
		ID:           p.ID(),
		Status:       p.Status(),
		Capabilities: p.Capabilities().String(),
		Availability: ProviderAvailability(p),
		Requirements: ProviderRequirements(p),
	}
	if ie, ok := p.(InitErrorReporter); ok {
		pr.InitError = ie.InitError()
	}
	return pr
}

// finishProviderFor garantiza que un proveedor con fallo visible conserve su
// estado degraded y recoge las métricas físicas independientes del resultado.
func finishProviderFor(p Provider, pr ProviderReport, failed bool) ProviderReport {
	if failed && pr.Status == StatusEnabled {
		pr.Status = StatusDegraded
	}
	if pm, ok := p.(ProviderMetrics); ok {
		pr.Downloads = pm.Downloads()
		pr.DocsParsed = pm.DocsParsed()
	}
	return pr
}

// finalizeReport es el único punto que cierra los campos derivados del informe:
// totales compatibles, presupuesto por fases y razones tipadas (T1.2).
func finalizeReport(state *runState, rep RunReport) RunReport {
	state.flushTruncationSummaries()
	rep.Totals = totalsOf(rep)
	rep.Providers = fillProviderMetrics(rep)
	rep.Metrics = metricsOf(state, rep)
	rep.BudgetPhases = budgetPhasesOf(state, rep)
	rep.Reasons = reasonsOf(state, rep)
	if err := state.saveRunCounters(); err != nil && state.events != nil {
		state.events.Emit("counters_persist_error", rep.RunID, map[string]any{"error": err.Error()})
	}
	if err := state.savePagination(); err != nil && state.events != nil {
		state.events.Emit("pagination_persist_error", rep.RunID, map[string]any{"error": err.Error()})
	}
	if state.events != nil {
		state.events.Emit("run_finished", rep.RunID, map[string]any{
			"version": rep.Version, "providers": rep.Totals.Providers,
			"queries": rep.Totals.Queries, "candidates": rep.Totals.Candidates,
			"documents": rep.Totals.Documents, "sources": rep.Totals.Sources,
			"channels_extracted": rep.Totals.ChannelsExtracted,
			"channels":           rep.Totals.Channels, "truncated": rep.Truncated,
		})
	}
	return rep
}

func finishRun(state *runState, rep RunReport, cause error) (RunReport, error) {
	rep = finalizeReport(state, rep)
	// Una cancelación o plazo no publica: no hay punto de commit y el llamador
	// reporta cancelación. Los demás fallos sí conservan el informe parcial.
	if !errors.Is(cause, context.Canceled) && !errors.Is(cause, context.DeadlineExceeded) {
		_ = writeReport(state.runDir, rep)
	}
	return rep, cause
}

func totalsOf(rep RunReport) TotalsReport {
	raw, unique, duplicates, limited, _ := channelMetrics(rep.Channels)
	repositories := 0
	for _, c := range rep.Candidates {
		if c.Tree > 0 {
			repositories++
		}
	}
	return TotalsReport{
		Providers:               len(rep.Providers),
		Queries:                 len(rep.Queries),
		Candidates:              len(rep.Candidates),
		Documents:               len(rep.Documents),
		Sources:                 len(rep.Sources),
		Channels:                countChannels(rep.Sources),
		Repositories:            repositories,
		ChannelsExtracted:       raw,
		ChannelsExtractedUnique: unique,
		ChannelsDuplicate:       duplicates,
		ChannelsLimited:         limited,
		Rejected:                rep.Rejected,
		Truncated:               rep.Truncated,
		DepthExceeded:           rep.DepthExceeded,
		BudgetExhausted:         rep.BudgetExhausted,
	}
}

// channelMetrics deriva del registro de canales las magnitudes en bruto,
// únicas, duplicadas, limitadas y emitidas. Un registro por canal extraído
// (incluidos limitados y duplicados) hace que cada entrada se cuente una vez.
func channelMetrics(channels []ChannelReport) (raw, unique, duplicates, limited, emitted int) {
	raw = len(channels)
	unique = uniqueChannelCount(channels)
	if unique > raw {
		unique = raw
	}
	duplicates = raw - unique
	for _, c := range channels {
		switch c.State {
		case ChannelStateLimited:
			limited++
		case ChannelStateEmitted:
			emitted++
		}
	}
	return raw, unique, duplicates, limited, emitted
}

// fillProviderMetrics atribuye a cada proveedor sus canales extraídos y sus
// consultas efectivas o cacheadas. Los campos son aditivos y salen del mismo
// registro que sostiene totales y métricas.
func fillProviderMetrics(rep RunReport) []ProviderReport {
	channels := map[ProviderID]int{}
	unique := map[ProviderID]map[string]struct{}{}
	for _, c := range rep.Channels {
		if c.Provider == "" {
			continue
		}
		channels[c.Provider]++
		key := c.Fingerprint
		if key == "" {
			key = c.ChannelID
		}
		if key == "" {
			continue
		}
		if unique[c.Provider] == nil {
			unique[c.Provider] = map[string]struct{}{}
		}
		unique[c.Provider][key] = struct{}{}
	}
	effective := map[ProviderID]int{}
	cached := map[ProviderID]int{}
	for _, q := range rep.Queries {
		if q.Cached {
			cached[q.Provider]++
		} else {
			effective[q.Provider]++
		}
	}
	out := make([]ProviderReport, len(rep.Providers))
	copy(out, rep.Providers)
	for i := range out {
		p := &out[i]
		p.Channels = channels[p.ID]
		p.UniqueChannels = len(unique[p.ID])
		p.EffectiveQueries = effective[p.ID]
		p.CachedQueries = cached[p.ID]
	}
	return out
}

// metricsOf calcula las magnitudes explícitas a partir de contadores ya
// observados en el run. No confunde consultas con descargas físicas ni canales
// extraídos con canales únicos, y separa duplicados, limitados y emitidos.
func metricsOf(state *runState, rep RunReport) MetricsReport {
	downloads := 0
	providerDocs := 0
	for _, p := range rep.Providers {
		downloads += p.Downloads
		providerDocs += p.DocsParsed
	}
	if state != nil {
		downloads += state.crawlDownloads
	}
	effective, cached := 0, 0
	for _, q := range rep.Queries {
		if q.Cached {
			cached++
		} else {
			effective++
		}
	}
	_, unique, duplicates, limited, emitted := channelMetrics(rep.Channels)
	return MetricsReport{
		QueriesExecuted:         len(rep.Queries),
		QueriesEffective:        effective,
		QueriesCached:           cached,
		PhysicalDownloads:       downloads,
		DocumentsHandled:        len(rep.Documents) + providerDocs,
		UniqueSources:           len(rep.Sources),
		ExtractedChannels:       len(rep.Channels),
		ExtractedUniqueChannels: unique,
		DuplicateChannels:       duplicates,
		LimitedChannels:         limited,
		EmittedChannels:         emitted,
		UniqueChannels:          unique,
	}
}

func uniqueChannelCount(channels []ChannelReport) int {
	seen := map[string]struct{}{}
	for _, c := range channels {
		key := c.Fingerprint
		if key == "" {
			key = c.ChannelID
		}
		if key != "" {
			seen[key] = struct{}{}
		}
	}
	return len(seen)
}

// budgetPhasesOf construye la proyección aditiva de presupuesto por fase (T1.2).
// Los totales históricos siguen siendo la proyección de compatibilidad; aquí solo
// se exponen límite, consumo real, motivo y evidencia de cada cota.
func budgetPhasesOf(state *runState, rep RunReport) []BudgetPhaseReport {
	st := state.opt.Settings
	emitted := 0
	for _, c := range rep.Channels {
		if c.State == ChannelStateEmitted {
			emitted++
		}
	}
	dropped, refs, depth := 0, 0, 0
	var limitedDoc, omittedDoc string
	for _, d := range rep.Documents {
		dropped += d.ReferencesDropped
		refs += d.References + d.ReferencesDropped
		if d.Depth > depth {
			depth = d.Depth
		}
		if d.ReferencesDropped > 0 && limitedDoc == "" {
			limitedDoc = "report:document:" + d.SHA256
		}
		if d.ReferencesOmitted > 0 && omittedDoc == "" {
			omittedDoc = "report:document:" + d.SHA256
		}
	}
	exhausted := string(ReasonBudgetExhausted)
	budgetReason := ""
	if rep.BudgetExhausted > 0 {
		budgetReason = exhausted
	}
	refReason := ""
	if dropped > 0 {
		refReason = ReasonReferenceLimit
	}
	depthReason := ""
	if rep.DepthExceeded > 0 {
		depthReason = string(ReasonDepthExceeded)
	}
	channelEvidence := ""
	if len(rep.Channels) > 0 {
		channelEvidence = "report:channel:" + rep.Channels[len(rep.Channels)-1].ChannelID
	}
	maxSeen := int(atomic.LoadInt64(&state.maxActive))
	avgSeen := 0
	if n := atomic.LoadInt64(&state.activeSamples); n > 0 {
		avgSeen = int(atomic.LoadInt64(&state.activeSum) / n)
	}
	seqEvidence := ""
	if state.frontier != nil && state.frontier.Seq() > 0 {
		seqEvidence = fmt.Sprintf("frontier:seq:%d", state.frontier.Seq())
	}
	depthEvidence := omittedDoc
	if depthEvidence == "" {
		depthEvidence = seqEvidence
	}
	return []BudgetPhaseReport{
		{Phase: "candidates", Limit: st.MaxCandidates, Used: len(rep.Candidates), Reason: budgetReason, Evidence: frontierEvidence(state, CrawlBudgetExhausted, "")},
		{Phase: "documents", Limit: st.MaxDocuments, Used: len(rep.Documents), Reason: budgetReason, Evidence: frontierEvidence(state, CrawlBudgetExhausted, "")},
		{Phase: "depth", Limit: st.MaxDepth, Used: depth, Reason: depthReason, Evidence: depthEvidence},
		{Phase: "references", Limit: st.MaxReferences, Used: refs, Reason: refReason, Evidence: firstNonEmpty(limitedDoc, seqEvidence)},
		{Phase: "channels", Limit: st.MaxChannels, Used: emitted, Reason: ReasonChannelLimit, Evidence: channelEvidence},
		// `concurrency` informa la concurrencia MÁXIMA alcanzada en el drenaje;
		// `concurrency_avg` informa el promedio. Ninguno copia la configuración.
		{Phase: "concurrency", Limit: st.Concurrency, Used: maxSeen, Reason: "observed_max", Evidence: seqEvidence},
		{Phase: "concurrency_avg", Limit: st.Concurrency, Used: avgSeen, Reason: "observed_average", Evidence: seqEvidence},
	}
}

// frontierEvidence apunta a un registro persistido real: un evento de tarea con
// su seq, o el último seq aplicado. Nunca fabrica identificadores.
func frontierEvidence(s *runState, wanted CrawlState, reason string) string {
	if s == nil || s.frontier == nil {
		return ""
	}
	for _, t := range s.frontier.Tasks() {
		if wanted != "" && t.State != wanted {
			continue
		}
		if reason != "" && t.Reason != reason {
			continue
		}
		if t.Seq > 0 {
			return fmt.Sprintf("frontier:%s:%d", t.TaskID, t.Seq)
		}
	}
	if seq := s.frontier.Seq(); seq > 0 {
		return fmt.Sprintf("frontier:seq:%d", seq)
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// reasonsOf mantiene motivos tipados separados: un corte por presupuesto nunca se
// suma a un rechazo por contenido, aunque ambos sean visibles en el informe.
func reasonsOf(state *runState, rep RunReport) map[string]int {
	duplicates, collisions := 0, 0
	if state != nil && state.channelReg != nil {
		duplicates, collisions = state.channelReg.duplicate, state.channelReg.collision
	}
	reasons := map[string]int{
		"rejected":                    rep.Rejected,
		"truncated":                   rep.Truncated,
		string(ReasonBudgetExhausted): rep.BudgetExhausted,
		string(ReasonDepthExceeded):   rep.DepthExceeded,
		ReasonReferenceLimit:          0,
		ReasonChannelLimit:            0,
		"channel_duplicate":           duplicates,
		"channel_collision":           collisions,
	}
	for _, d := range rep.Documents {
		reasons[ReasonReferenceLimit] += d.ReferencesDropped
	}
	for _, c := range rep.Channels {
		if c.State == ChannelStateLimited {
			reasons[ReasonChannelLimit]++
		}
	}
	return reasons
}

// seedIndexSources sitúa en rep.Sources las fuentes de índice ya registradas al
// reanudar, evitando duplicar un SourceReport para el mismo índice redactado.
func seedIndexSources(sources []SourceReport) map[string]int {
	idx := make(map[string]int, len(sources))
	for i, s := range sources {
		if s.URL != "" {
			idx[s.URL] = i
		}
	}
	return idx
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
		pr := newProviderReport(p)
		if pr.Availability.Operational() {
			pr.Executed = true
			for _, text := range queries {
				q := Query{Text: text}
				q.ID = QueryIDFor(p.ID(), q)
				rep.Queries = append(rep.Queries, QueryReport{Provider: p.ID(), QueryID: q.ID, Text: text})
				pr.Queries++
				pr.EffectiveQueries++
			}
		}
		rep.Providers = append(rep.Providers, finishProviderFor(p, pr, false))
	}
}

// searchProvider despacha a cualquier capacidad de búsqueda declarada por el
// proveedor, con la página pedida. Añadir un proveedor no exige tocar este bucle.
func searchProvider(ctx context.Context, p Provider, q Query, page Page) (ResultPage, error) {
	switch sp := p.(type) {
	case Searcher:
		return sp.Search(ctx, q, page)
	case RepositorySearcher:
		return sp.SearchRepositories(ctx, q, page)
	case DirectorySearcher:
		return sp.SearchDirectory(ctx, q, page)
	case DocumentSearcher:
		return sp.SearchDocuments(ctx, q, page)
	case PublicIndexSearcher:
		return sp.SearchPublicIndex(ctx, q, page)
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
	opt             RunOptions
	rep             *RunReport
	now             func() time.Time
	crawler         *Crawler
	frontier        *Frontier
	prov            *ProvenanceStore
	events          *DiscoveryEvents
	pagination      map[string]PageProgress
	runDir          string
	seed            int64
	seenCand        map[string]struct{}
	queued          map[string]struct{}
	queue           []queueItem
	seenDoc         int
	hosts           map[string]struct{}
	perHost         map[string]int
	perProv         map[ProviderID]int
	candProv        map[ProviderID]int
	emittedChFP     map[string]string
	indexSourceIdx  map[string]int      // URL redactada del índice → índice en rep.Sources
	indexSourceNode map[string]string   // URL redactada del índice → nodo SubjectSource
	indexSeen       map[string]struct{} // huellas de índices ya incorporados
	indexExtracted  int                 // objetos de canal extraídos de índices M3U
	nodeByFP        map[string]string
	rootNode        string
	seq             int
	channels        int
	channelReg      *channelRegistry
	active          int64
	maxActive       int64
	activeSum       int64
	activeSamples   int64
	repos           int
	crawlDownloads  int
	budget          bool
	limitDetail     map[Reason]int
	limitOverflow   map[Reason]int
	// settled guarda las huellas canónicas ya resueltas (seguidas o rechazadas) y
	// las truncadas, para que un mismo sujeto no se cuente dos veces ni se
	// sobrescriba un desenlace previo al registrar un truncamiento.
	settled map[string]struct{}
}

// canAdmitCandidate reparte el tope global entre proveedores: el primero en
// orden alfabético no debe dejar sin cupo a las demás superficies (DEF-07).
func (s *runState) canAdmitCandidate(provider ProviderID) bool {
	max := s.opt.Settings.MaxCandidates
	if max <= 0 {
		return true
	}
	n := len(s.opt.Providers)
	if n < 1 {
		n = 1
	}
	fair := (max + n - 1) / n
	if fair < 1 {
		fair = 1
	}
	return s.candProv[provider] < fair && len(s.rep.Candidates) < max
}

func (s *runState) countCandidate(provider ProviderID) {
	s.candProv[provider]++
}

// parentFor devuelve el nodo query de la corrida, o la raíz provider cuando
// una observación no pertenece a una consulta concreta (resúmenes de límite).
func (s *runState) parentFor(query QueryID) string {
	if q := s.nodeByFP["query:"+string(query)]; q != "" {
		return q
	}
	return s.rootNode
}

// provNode registra un nodo del grafo con su padre real. Un padre vacío solo
// se usa en la raíz (provider); el resto de nodos debe ser alcanzable (T5.2).
func (s *runState) provNode(id string, kind SubjectKind, subjectID, parentID string,
	provider ProviderID, query QueryID, depth int, rawURL string, verdict Verdict,
	reason Reason, evidence map[string]string) string {
	var parent *string
	if parentID != "" {
		p := parentID
		parent = &p
	}
	rec, err := NewRecord(RecordInput{
		ID: id, SubjectKind: kind, SubjectID: subjectID, ParentID: parent,
		ProviderID: string(provider), QueryID: string(query), Depth: depth,
		RawURL: rawURL, Verdict: verdict, Reason: reason, Evidence: evidence,
		RunID: s.rep.RunID, Now: s.now(),
	})
	if err != nil {
		return ""
	}
	stored, _, err := s.prov.Record(rec)
	if err != nil {
		return ""
	}
	if rawURL != "" {
		s.nodeByFP[contract.Fingerprint(rawURL)] = stored.ID
	}
	return stored.ID
}

// provEdge usa AddEdge en producción: la arista se persiste con la URL del
// hijo redactada y su huella byte-exacta (D6 intacto).
func (s *runState) provEdge(parentID, childURL, rule string) {
	if parentID == "" || childURL == "" {
		return
	}
	edge, err := NewEdge(parentID, childURL, rule, s.now())
	if err == nil {
		_ = s.prov.AddEdge(edge)
	}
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
	if _, seen := s.seenCand[contract.Fingerprint(canonical)]; seen {
		return nil
	}
	if !s.canAdmitCandidate(provider) {
		s.discardByLimit(cand.URL, provider, query, depth, ReasonBudgetExhausted, "provider_candidate")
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
	relevance := ClassifyCandidate(cand)
	if relevance.State == RelevanceRejected {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassUnsupported, "relevance",
			"irrelevant_candidate", false, strings.Join(relevance.Reasons, ","), nil))
		return nil
	}
	host := u.Hostname()
	if !s.claimHost(host) {
		s.reject(cand.URL, provider, query, depth, NewError(contract.ClassLimit, "admit", "host.budget", false,
			"tope de hosts alcanzado", nil))
		return nil
	}
	s.seenCand[contract.Fingerprint(canonical)] = struct{}{}
	s.rep.Candidates = append(s.rep.Candidates, CandidateReport{
		URL:            contract.Redact(cand.URL),
		Provider:       provider,
		QueryID:        query,
		Title:          cand.Title,
		RelevanceState: relevance.State,
		RelevanceScore: relevance.Score,
		Reasons:        relevance.Reasons,
		SourceEvidence: string(query) + "@" + string(provider) + ":" + contract.Fingerprint(cand.URL)[:12],
	})
	s.countCandidate(provider)
	s.events.Emit("candidate_relevance", contract.Fingerprint(cand.URL), map[string]any{
		"provider": string(provider), "query": string(query),
		"state": relevance.State, "score": relevance.Score, "reasons": relevance.Reasons,
	})
	s.seq++
	recID := fmt.Sprintf("cand-%d", s.seq)
	parent := s.nodeByFP["query:"+string(query)]
	recID = s.provNode(recID, SubjectCandidate, contract.Fingerprint(cand.URL), parent,
		provider, query, depth, cand.URL, VerdictFollowed, "", nil)
	s.provEdge(parent, cand.URL, "provider.query_candidate")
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
	relevance := ClassifyCandidate(cand)
	s.rep.Candidates = append(s.rep.Candidates, CandidateReport{
		URL:            contract.Redact(cand.URL),
		Provider:       cand.Provider,
		QueryID:        query,
		Title:          cand.Title,
		Tree:           len(files),
		RelevanceState: relevance.State,
		RelevanceScore: relevance.Score,
		Reasons:        relevance.Reasons,
		SourceEvidence: string(query) + "@" + string(cand.Provider) + ":" + contract.Fingerprint(cand.URL)[:12],
	})
	s.countCandidate(cand.Provider)
	s.events.Emit("candidate_relevance", contract.Fingerprint(cand.URL), map[string]any{
		"provider": string(cand.Provider), "query": string(query),
		"state": relevance.State, "score": relevance.Score, "reasons": relevance.Reasons,
	})
	s.seq++
	parent := s.nodeByFP["query:"+string(query)]
	s.provNode(fmt.Sprintf("cand-%d", s.seq), SubjectCandidate, contract.Fingerprint(cand.URL), parent,
		cand.Provider, query, 0, cand.URL, VerdictFollowed, "", nil)
	s.provEdge(parent, cand.URL, "repository.expansion")
	treeTruncated := 0
	for _, f := range files {
		f.Provider = cand.Provider
		if !s.canAdmitCandidate(cand.Provider) {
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
	s.provNode(fmt.Sprintf("limit-%d", s.seq), SubjectCandidate, contract.Fingerprint(rawURL),
		s.parentFor(query), provider, query, depth, rawURL, VerdictDiscarded, reason,
		map[string]string{"stage": origin})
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
		s.provNode(fmt.Sprintf("limit-summary-%d", s.seq), SubjectCandidate,
			contract.Fingerprint("limit-summary:"+string(reason)), s.rootNode, "", "", 0, "",
			VerdictDiscarded, reason, map[string]string{
				"stage":             "limit_summary",
				"omitted_total":     fmt.Sprintf("%d", total),
				"omitted_unwritten": fmt.Sprintf("%d", overflow),
			})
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
	s.provNode(fmt.Sprintf("rej-%d", s.seq), SubjectCandidate, contract.Fingerprint(rawURL),
		s.parentFor(query), provider, query, depth, rawURL, VerdictRejected, reason, evidence)
}

// noteCandidate agrega evidencia a un candidato que sigue el camino normal. Se usa
// cuando la expansión por árbol no prospera: el fallo queda registrado, no oculto.
func (s *runState) noteCandidate(cand Candidate, query QueryID, evidence map[string]string) {
	s.seq++
	s.provNode(fmt.Sprintf("cand-%d", s.seq), SubjectCandidate, contract.Fingerprint(cand.URL),
		s.parentFor(query), cand.Provider, query, 0, cand.URL, VerdictFollowed, "", evidence)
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

// drain ejecuta el BFS con concurrencia real acotada por `concurrency` y
// `per_host`. La descarga ocurre en paralelo; la aplicación de resultados al
// estado (candidatos, canales, frontier y procedencia) sigue siendo serial y
// determinista porque jobs.Run emite en orden de índice (N-01).
func (s *runState) drain(ctx context.Context) error {
	for len(s.queue) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		batch := make([]queueItem, 0, len(s.queue))
		tempHost := map[string]int{}
		tempProv := map[ProviderID]int{}
		for len(s.queue) > 0 {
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
			if s.opt.Settings.MaxDocuments > 0 && s.seenDoc+len(batch) >= s.opt.Settings.MaxDocuments {
				s.budget = true
				_ = s.markBudget(item.taskID)
				continue
			}
			if max := s.opt.Settings.MaxDocumentsPerProvider; max > 0 && item.provider != "" &&
				tempProv[item.provider] >= max-s.perProv[item.provider] {
				_ = s.markBudget(item.taskID)
				continue
			}
			if max := s.opt.Settings.MaxDocumentsPerDomain; max > 0 &&
				tempHost[item.host] >= max-s.perHost[item.host] {
				_ = s.markBudget(item.taskID)
				continue
			}
			tempHost[item.host]++
			if item.provider != "" {
				tempProv[item.provider]++
			}
			batch = append(batch, item)
		}
		if len(batch) == 0 {
			continue
		}
		workers := s.opt.Settings.Concurrency
		if workers <= 0 {
			workers = 1
		}
		perHost := s.opt.Settings.PerHost
		if perHost <= 0 {
			perHost = 1
		}
		// Defecto A: el watchdog mide inactividad entre latidos, no el timeout
		// de una solicitud individual (RequestTimeout).
		stall := s.opt.Settings.StallTimeout
		if stall <= 0 {
			stall = DefaultStallTimeout
		}
		exec := jobs.New(jobs.Options{Workers: workers, PerHost: perHost, StallTimeout: stall})
		results := make([]CrawlResult, len(batch))
		var firstErr error
		err := jobs.Run(ctx, exec, len(batch),
			func(i int) string { return hostOfCanonical(batch[i].canonical) },
			func(wctx context.Context, i int, progress func()) (CrawlResult, error) {
				progress()
				cur := atomic.AddInt64(&s.active, 1)
				for {
					prev := atomic.LoadInt64(&s.maxActive)
					if cur <= prev || atomic.CompareAndSwapInt64(&s.maxActive, prev, cur) {
						break
					}
				}
				res := s.crawler.Fetch(wctx, Candidate{
					URL: batch[i].canonical, Provider: batch[i].provider, QueryID: batch[i].query,
				}, progress)
				atomic.AddInt64(&s.activeSum, cur)
				atomic.AddInt64(&s.activeSamples, 1)
				atomic.AddInt64(&s.active, -1)
				return res, nil
			},
			func(i int, res CrawlResult, jerr error) {
				if jerr != nil {
					if firstErr == nil {
						firstErr = jerr
					}
					return
				}
				results[i] = res
				if perr := s.processFetchResult(ctx, batch[i], res); perr != nil && firstErr == nil {
					firstErr = perr
				}
			})
		if firstErr != nil {
			return firstErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Única fuente de verdad para los tiempos del watchdog y del latido, compartida
// con internal/config (que importa este paquete).
const (
	DefaultStallTimeout = 30 * time.Second
	MinStallTimeout     = 20 * time.Millisecond
	HeartbeatCap        = 200 * time.Millisecond
)

// heartbeatFor deriva el intervalo de latido del watchdog como una fracción del
// timeout efectivo, siempre estrictamente menor que stall (incluso para valores
// pequeños) y acotado a HeartbeatCap para no saturar el scheduler en corridas
// largas. La validación de configuración exige stall_timeout >= MinStallTimeout,
// de modo que el latido nunca baja de 5 ms en producción.
func heartbeatFor(stall time.Duration) time.Duration {
	if stall <= 0 {
		stall = DefaultStallTimeout
	}
	h := stall / 4
	if h > HeartbeatCap {
		h = HeartbeatCap
	}
	if h < time.Nanosecond {
		h = time.Nanosecond
	}
	return h
}

func hostOfCanonical(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return "local"
	}
	return u.Hostname()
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
	return s.processFetchResult(ctx, item, res)
}

func (s *runState) processFetchResult(ctx context.Context, item queueItem, res CrawlResult) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	switch {
	case res.Document != nil:
		s.crawlDownloads++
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
		URL:               contract.Redact(doc.FinalURL),
		SHA256:            doc.SHA256,
		State:             string(ext.State),
		Kind:              ext.Kind.String(),
		Depth:             item.depth,
		Document:          reportDocument(ext),
		Code:              ext.Code,
		Class:             ext.Class,
		References:        len(ext.References),
		ReferencesDropped: ext.Dropped,
		Channels:          len(ext.Channels),
		Truncated:         ext.Truncated,
		HasReferences:     ext.HasReferences,
		HasChannels:       ext.HasChannels,
		ExtractionReason:  ext.ExtractionReason,
		Diagnostic:        ext.Diagnostic,
	})
	s.events.Emit("document", doc.SHA256, map[string]any{
		"url": redactedURL(doc.FinalURL), "state": string(ext.State),
		"bytes": len(doc.Body), "depth": item.depth,
	})
	s.events.Emit("extraction", doc.SHA256, map[string]any{
		"format": ext.Kind.String(), "references": len(ext.References),
		"channels": len(ext.Channels), "code": ext.Code,
		"has_references": ext.HasReferences, "has_channels": ext.HasChannels,
		"extraction_reason":  ext.ExtractionReason,
		"references_dropped": ext.Dropped,
		"reference_limit":    s.opt.Settings.MaxReferences,
		"diagnostic":         ext.Diagnostic,
	})
	if ext.Dropped > 0 {
		s.events.Emit("reference_limit", doc.SHA256, map[string]any{
			"limit": s.opt.Settings.MaxReferences, "dropped": ext.Dropped,
			"references": len(ext.References),
		})
	}
	s.seq++
	docParent := s.nodeByFP[contract.Fingerprint(item.canonical)]
	docNode := s.provNode(fmt.Sprintf("doc-%d", s.seq), SubjectDocument, doc.SHA256, docParent,
		item.provider, item.query, item.depth, doc.FinalURL, VerdictFollowed, "", nil)
	s.provEdge(docParent, doc.FinalURL, "candidate.fetch")
	extractionID := "ext-" + doc.SHA256
	s.provNode(extractionID, SubjectExtraction, doc.SHA256, docNode,
		item.provider, item.query, item.depth, doc.FinalURL, VerdictFollowed, "",
		map[string]string{"format": ext.Kind.String(), "channels": strconv.Itoa(len(ext.Channels))})
	s.provEdge(docNode, doc.FinalURL, "extract.content")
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

// emitIndexChannels incorpora al pipeline los canales completos extraídos de un
// índice/catálogo M3U sin degradarlos a candidatos ni a referencias genéricas.
// El índice sigue el mismo ciclo de vida de fuente que emitSource: un objeto
// SourceReport por índice distinto (con el número de canales entregados), un nodo
// SubjectSource en la procedencia y una sola entrega a OnSource con los canales
// aceptados. Conserva metadatos, directivas y la arista index_m3u → channel, y
// evita duplicados por huella sin perder el motivo del primer hallazgo (Defecto B).
func (s *runState) emitIndexChannels(chans []contract.Channel, provider ProviderID, query QueryID,
	evidence []SourceEvidence, indexURL, sourceKind string) bool {
	if len(chans) == 0 {
		return false
	}
	indexFP := ""
	redactedIndex := ""
	if len(evidence) > 0 {
		indexFP = evidence[0].Fingerprint
		redactedIndex = evidence[0].Reference
	}
	if indexURL != "" {
		if indexFP == "" {
			indexFP = contract.Fingerprint(indexURL)
		}
		redactedIndex = contract.Redact(indexURL)
	}
	if redactedIndex == "" || indexFP == "" {
		return false
	}
	// Una misma extracción de índice puede llegar por varias consultas semilla
	// (o por la caché del proveedor). Se incorpora una sola vez al informe:
	// repetirla duplicaría canales, eventos y el conteo de extraídos.
	if _, seen := s.indexSeen[indexFP]; seen {
		return false
	}
	s.indexSeen[indexFP] = struct{}{}
	s.indexExtracted += len(chans)
	extractionID := "ext-" + indexFP
	queryNode := s.nodeByFP["query:"+string(query)]
	extractionNode := s.provNode(extractionID, SubjectExtraction, indexFP, queryNode,
		provider, query, 0, "", VerdictFollowed, "", map[string]string{"origin": "index_m3u"})
	s.provEdge(queryNode, indexFP, "provider.query_index")

	accepted := make([]contract.Channel, 0, len(chans))
	sourceNode := s.indexSourceNode[redactedIndex]
	maxChannels := s.opt.Settings.MaxChannels
	for i, ch := range chans {
		ref := ch.URL
		if ref == "" {
			ref = ch.RawURL
		}
		if ref == "" {
			continue
		}
		fp := contract.Fingerprint(ref)
		group, _ := ch.Attr("group-title")
		if _, dup := s.emittedChFP[fp]; dup {
			// Endpoint repetido: se conserva el motivo sin perder el primero.
			s.channelReg.duplicate++
			record := ChannelReport{
				ExtractionID: extractionID, Fingerprint: fp, RawURL: contract.Redact(ref),
				Name: ch.Name, Group: group, State: ChannelStateDiscarded, Reason: "channel_duplicate",
				Provider: provider, QueryID: query, DocumentID: indexFP,
			}
			record.ChannelID = discardedID(s.rep.RunID, record, len(s.rep.Channels))
			s.rep.Channels = append(s.rep.Channels, record)
			s.events.Emit("channel", record.ChannelID, map[string]any{
				"url": record.RawURL, "state": record.State, "reason": record.Reason,
				"extraction": extractionID, "origin": "index_m3u",
			})
			continue
		}
		state := ChannelStateEmitted
		reason := ""
		if maxChannels > 0 && s.channels >= maxChannels {
			state, reason = ChannelStateLimited, ReasonChannelLimit
		}
		record := ChannelReport{
			ExtractionID: extractionID,
			Fingerprint:  fp,
			RawURL:       contract.Redact(ref),
			Name:         ch.Name,
			Group:        group,
			State:        state,
			Reason:       reason,
			Provider:     provider,
			QueryID:      query,
			DocumentID:   indexFP,
		}
		id, fresh := s.channelReg.assign(s.rep.RunID, record, i)
		record.ChannelID = id
		if !fresh {
			record.State, record.Reason = ChannelStateDiscarded, "channel_duplicate"
		}
		s.rep.Channels = append(s.rep.Channels, record)
		s.emittedChFP[fp] = record.ChannelID
		if record.State == ChannelStateEmitted {
			// Un SourceReport por índice distinto, con un canal por cada entrega
			// efectiva; nunca se duplica el objeto aunque el índice reaparezca.
			if idx, ok := s.indexSourceIdx[redactedIndex]; ok {
				s.rep.Sources[idx].Channels++
			} else {
				s.indexSourceIdx[redactedIndex] = len(s.rep.Sources)
				s.rep.Sources = append(s.rep.Sources, SourceReport{
					URL: redactedIndex, Kind: sourceKind, Channels: 1,
				})
			}
			if sourceNode == "" {
				// Nodo SubjectSource bajo la extracción, igual que emitSource hace
				// para un documento; la URL exacta solo vive en memoria (D6).
				s.seq++
				ev := map[string]string{"origin": "index_m3u"}
				if sourceKind != "" {
					ev["source_kind"] = sourceKind
				}
				if provider != "" {
					ev["source_provider"] = string(provider)
				}
				if query != "" {
					ev["source_query"] = string(query)
				}
				sourceNode = s.provNode(fmt.Sprintf("src-%d", s.seq), SubjectSource, indexFP,
					extractionNode, provider, query, 0, indexURL, VerdictKept, "", ev)
				s.indexSourceNode[redactedIndex] = sourceNode
				s.provEdge(extractionNode, indexURL, "source.extracted")
			}
		}
		parent := sourceNode
		if parent == "" {
			parent = extractionNode
		}
		channelNode := s.provNode("chan-"+record.ChannelID, SubjectChannel, fp, parent,
			provider, query, 0, ref, VerdictFollowed, "",
			map[string]string{"state": record.State, "reason": record.Reason, "name": record.Name})
		s.provEdge(parent, ref, "m3u.entry")
		s.events.Emit("channel", record.ChannelID, map[string]any{
			"url": record.RawURL, "state": record.State, "reason": record.Reason,
			"extraction": extractionID, "provenance": channelNode, "origin": "index_m3u",
		})
		if record.State == ChannelStateEmitted {
			s.channels++
			accepted = append(accepted, chans[i])
		}
	}
	if len(accepted) == 0 {
		return true
	}
	src := DiscoveredSource{
		SourceID: indexFP, RawURL: indexURL, Label: redactedIndex,
		RunID: s.rep.RunID, Depth: 0, ProviderID: string(provider), QueryID: string(query),
	}
	if s.opt.OnSource != nil {
		s.opt.OnSource(src, accepted)
	}
	return true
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
	emitted := len(chans)
	if max := s.opt.Settings.MaxChannels; max > 0 {
		remaining := max - s.channels
		if remaining < 0 {
			remaining = 0
		}
		if emitted > remaining {
			emitted = remaining
		}
	}
	// T1.1: un objeto por canal extraído, antes del tope de emisión. Lo acotado
	// queda `limited` con motivo, nunca desaparece del informe.
	extractionID := "ext-" + doc.SHA256
	accepted := make([]contract.Channel, 0, emitted)
	for i, ch := range ext.Channels {
		ref := ch.URL
		if ref == "" {
			ref = ch.RawURL
		}
		state, reason := ChannelStateEmitted, ""
		if i >= emitted {
			state, reason = ChannelStateLimited, ReasonChannelLimit
		}
		fp := contract.Fingerprint(ref)
		if _, dup := s.emittedChFP[fp]; dup {
			// El canal ya fue preservado desde el índice o una ocurrencia anterior:
			// se registra como `discarded` con motivo, sin reenviarlo al validador.
			s.channelReg.duplicate++
			group, _ := ch.Attr("group-title")
			record := ChannelReport{
				ExtractionID: extractionID, Fingerprint: fp, RawURL: contract.Redact(ref),
				Name: ch.Name, Group: group, State: ChannelStateDiscarded, Reason: "channel_duplicate",
				Provider: item.provider, QueryID: item.query, DocumentID: doc.SHA256,
			}
			record.ChannelID = discardedID(s.rep.RunID, record, i)
			s.rep.Channels = append(s.rep.Channels, record)
			s.events.Emit("channel", record.ChannelID, map[string]any{
				"url": record.RawURL, "state": record.State, "reason": record.Reason,
				"extraction": record.ExtractionID,
			})
			continue
		}
		s.emittedChFP[fp] = "" // se completa con el ID al registrar
		group, _ := ch.Attr("group-title")
		record := ChannelReport{
			ExtractionID: extractionID,
			Fingerprint:  contract.Fingerprint(ref),
			RawURL:       contract.Redact(ref),
			Name:         ch.Name,
			Group:        group,
			State:        state,
			Reason:       reason,
			Provider:     item.provider,
			QueryID:      item.query,
			DocumentID:   doc.SHA256,
		}
		id, fresh := s.channelReg.assign(s.rep.RunID, record, i)
		record.ChannelID = id
		if !fresh {
			// T5.1: la ocurrencia repetida no desaparece; se registra como
			// `discarded` con motivo, pero nunca se reenvía al validador.
			record.ChannelID = id
			record.State = ChannelStateDiscarded
			record.Reason = "channel_duplicate"
		}
		s.rep.Channels = append(s.rep.Channels, record)
		s.emittedChFP[fp] = record.ChannelID
		channelNode := s.provNode("chan-"+record.ChannelID, SubjectChannel, contract.Fingerprint(ref),
			extractionID, item.provider, item.query, item.depth, ref, VerdictFollowed, "",
			map[string]string{"state": record.State, "reason": record.Reason})
		s.provEdge(extractionID, ref, "m3u.entry")
		s.events.Emit("channel", id, map[string]any{
			"url": record.RawURL, "state": record.State,
			"reason": record.Reason, "extraction": record.ExtractionID,
			"provenance": channelNode,
		})
		if record.State == ChannelStateEmitted {
			accepted = append(accepted, chans[i])
		}
	}
	if len(accepted) == 0 {
		return
	}
	chans = accepted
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
	s.provNode(fmt.Sprintf("src-%d", s.seq), SubjectSource, src.SourceID, extractionID,
		item.provider, item.query, item.depth, doc.FinalURL, VerdictKept, "", evidence)
	s.provEdge(extractionID, doc.FinalURL, "source.extracted")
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

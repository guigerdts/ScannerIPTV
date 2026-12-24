// Package discovery implementa el motor de descubrimiento de fuentes IPTV definido en
// docs/fase-1-bis/. Declara los enums de sus siete ejes de estado, el contrato de
// proveedor y los límites operativos. No reutiliza enums de otro eje (I-D6) y no
// re-declara contract.State, que sigue siendo la única autoridad de validación.
package discovery

import "scanneriptv/internal/contract"

// Axis identifica el eje de estado al que pertenece un enum. Cada eje tiene un enum y
// un dueño (01 §3); reutilizar un enum en dos ejes es un defecto de contrato.
type Axis string

const (
	AxisCandidateAdmission Axis = "candidate_admission"
	AxisCrawlTask          Axis = "crawl_task"
	AxisCatalogExtraction  Axis = "catalog_extraction"
	AxisChannelIdentify    Axis = "channel_identification"
	AxisExport             Axis = "export"
	AxisSourceProcessing   Axis = "source_processing_projection"
)

// DiscoveryState es el eje A: admisión de candidato.
type DiscoveryState string

const (
	DiscoveryCandidate  DiscoveryState = "candidate"
	DiscoveryDiscovered DiscoveryState = "discovered"
	DiscoveryRejected   DiscoveryState = "rejected"
	DiscoveryAccepted   DiscoveryState = "accepted_for_processing"
)

func (s DiscoveryState) String() string { return string(s) }
func (s DiscoveryState) Axis() Axis     { return AxisCandidateAdmission }

// Valid informa si el valor pertenece al enum cerrado.
func (s DiscoveryState) Valid() bool {
	switch s {
	case DiscoveryCandidate, DiscoveryDiscovered, DiscoveryRejected, DiscoveryAccepted:
		return true
	}
	return false
}

// CrawlState es el eje G, el único estado operativo persistido de una tarea de crawl.
type CrawlState string

const (
	CrawlPending          CrawlState = "pending"
	CrawlLeased           CrawlState = "leased"
	CrawlFetching         CrawlState = "fetching"
	CrawlFetched          CrawlState = "fetched"
	CrawlExtracting       CrawlState = "extracting"
	CrawlRetryWait        CrawlState = "retry_wait"
	CrawlDone             CrawlState = "done"
	CrawlSkipped          CrawlState = "skipped"
	CrawlPermanentFailure CrawlState = "permanent_failure"
	CrawlBudgetExhausted  CrawlState = "budget_exhausted"
)

func (s CrawlState) String() string { return string(s) }
func (s CrawlState) Axis() Axis     { return AxisCrawlTask }

func (s CrawlState) Valid() bool {
	switch s {
	case CrawlPending, CrawlLeased, CrawlFetching, CrawlFetched, CrawlExtracting,
		CrawlRetryWait, CrawlDone, CrawlSkipped, CrawlPermanentFailure, CrawlBudgetExhausted:
		return true
	}
	return false
}

// Terminal informa si G ya no admite transiciones en el run.
func (s CrawlState) Terminal() bool {
	switch s {
	case CrawlDone, CrawlSkipped, CrawlPermanentFailure, CrawlBudgetExhausted:
		return true
	}
	return false
}

// CatalogExtractionState es el eje C: extracción de catálogo del documento.
type CatalogExtractionState string

const (
	ExtractNotAttempted      CatalogExtractionState = "not_attempted"
	ExtractExtracting        CatalogExtractionState = "extracting"
	ExtractExtracted         CatalogExtractionState = "extracted"
	ExtractEmpty             CatalogExtractionState = "empty"
	ExtractUnsupportedFormat CatalogExtractionState = "unsupported_format"
	ExtractParseError        CatalogExtractionState = "parse_error"
)

func (s CatalogExtractionState) String() string { return string(s) }
func (s CatalogExtractionState) Axis() Axis     { return AxisCatalogExtraction }

func (s CatalogExtractionState) Valid() bool {
	switch s {
	case ExtractNotAttempted, ExtractExtracting, ExtractExtracted, ExtractEmpty,
		ExtractUnsupportedFormat, ExtractParseError:
		return true
	}
	return false
}

// Terminal informa si C alcanzó un resultado definitivo.
func (s CatalogExtractionState) Terminal() bool {
	switch s {
	case ExtractExtracted, ExtractEmpty, ExtractUnsupportedFormat, ExtractParseError:
		return true
	}
	return false
}

// ChannelIdentificationState es el eje D: identificación y dedupe de canal.
type ChannelIdentificationState string

const (
	Identified         ChannelIdentificationState = "identified"
	Normalized         ChannelIdentificationState = "normalized"
	Duplicate          ChannelIdentificationState = "duplicate"
	ReadyForValidation ChannelIdentificationState = "ready_for_validation"
)

func (s ChannelIdentificationState) String() string { return string(s) }
func (s ChannelIdentificationState) Axis() Axis     { return AxisChannelIdentify }

func (s ChannelIdentificationState) Valid() bool {
	switch s {
	case Identified, Normalized, Duplicate, ReadyForValidation:
		return true
	}
	return false
}

// ExportState es el eje F: exportación y consolidación.
type ExportState string

const (
	Eligible                  ExportState = "eligible"
	ExcludedPolicyD5          ExportState = "excluded_policy_d5"
	ExcludedNoEvidence        ExportState = "excluded_no_evidence"
	ExcludedDuplicateResolved ExportState = "excluded_duplicate_resolved"
	Exported                  ExportState = "exported"
)

func (s ExportState) String() string { return string(s) }
func (s ExportState) Axis() Axis     { return AxisExport }

func (s ExportState) Valid() bool {
	switch s {
	case Eligible, ExcludedPolicyD5, ExcludedNoEvidence, ExcludedDuplicateResolved, Exported:
		return true
	}
	return false
}

// SourceProcessingState es el eje B, derivado de (G, C, truncated). Nunca se persiste
// ni se asigna a mano; su único productor es ProjectB (ADR-003/ADR-008).
type SourceProcessingState string

const (
	ProcPending           SourceProcessingState = "pending"
	ProcFetching          SourceProcessingState = "fetching"
	ProcFetched           SourceProcessingState = "fetched"
	ProcExtracting        SourceProcessingState = "extracting"
	ProcReady             SourceProcessingState = "ready"
	ProcEmpty             SourceProcessingState = "empty"
	ProcUnsupportedFormat SourceProcessingState = "unsupported_format"
	ProcFormatError       SourceProcessingState = "format_error"
	ProcNetworkError      SourceProcessingState = "network_error"
	ProcAuthError         SourceProcessingState = "auth_error"
	ProcInternalError     SourceProcessingState = "internal_error"
	ProcTruncated         SourceProcessingState = "truncated"
	ProcPolicyRejected    SourceProcessingState = "policy_rejected"
)

func (s SourceProcessingState) String() string { return string(s) }
func (s SourceProcessingState) Axis() Axis     { return AxisSourceProcessing }

func (s SourceProcessingState) Valid() bool {
	switch s {
	case ProcPending, ProcFetching, ProcFetched, ProcExtracting, ProcReady, ProcEmpty,
		ProcUnsupportedFormat, ProcFormatError, ProcNetworkError, ProcAuthError,
		ProcInternalError, ProcTruncated, ProcPolicyRejected:
		return true
	}
	return false
}

// ProviderID identifica un proveedor de descubrimiento de forma estable.
type ProviderID string

func (p ProviderID) String() string { return string(p) }

// ProviderStatus es el eje operativo en runtime de un proveedor.
type ProviderStatus string

const (
	StatusEnabled     ProviderStatus = "enabled"
	StatusDisabled    ProviderStatus = "disabled"
	StatusDegraded    ProviderStatus = "degraded"
	StatusUnavailable ProviderStatus = "unavailable"
)

func (s ProviderStatus) String() string { return string(s) }

func (s ProviderStatus) Valid() bool {
	switch s {
	case StatusEnabled, StatusDisabled, StatusDegraded, StatusUnavailable:
		return true
	}
	return false
}

// AvailabilityState es la taxonomía de inventario de un adaptador registrado:
// si está operativo, si necesita configuración/credenciales o si no está
// disponible. Status sigue siendo el eje de runtime; Availability es la
// evaluación previa a ejecutar y nunca presenta como operativo un adaptador
// al que le falta un requisito.
type AvailabilityState string

const (
	AvailabilityReady                  AvailabilityState = "ready"
	AvailabilityReadyWithConfiguration AvailabilityState = "ready_with_configuration"
	AvailabilityConfigurationRequired  AvailabilityState = "configuration_required"
	AvailabilityCredentialsRequired    AvailabilityState = "credentials_required"
	AvailabilityTemporarilyUnavailable AvailabilityState = "temporarily_unavailable"
	AvailabilityUnsupported            AvailabilityState = "unsupported"
)

func (a AvailabilityState) String() string { return string(a) }

// Operational informa si el adaptador puede ejecutarse en este run.
func (a AvailabilityState) Operational() bool {
	return a == AvailabilityReady || a == AvailabilityReadyWithConfiguration
}

// Kind de un requisito de activación.
const (
	RequirementKindConfiguration = "configuration"
	RequirementKindCredentials   = "credentials"
)

// Requirement describe un requisito de activación exacto y si está satisfecho.
// Un requisito insatisfecho se reporta siempre; nunca se transforma en operativo.
type Requirement struct {
	Kind        string `json:"kind"`
	Key         string `json:"key"`
	Description string `json:"description"`
	Satisfied   bool   `json:"satisfied"`
}

// RequirementReporter lo implementan los adaptadores que dependen de
// configuración o credenciales.
type RequirementReporter interface {
	Requirements() []Requirement
}

// AvailabilityReporter lo implementan los adaptadores que distinguen su estado
// de inventario (por ejemplo Ready vs Ready with configuration).
type AvailabilityReporter interface {
	Availability() AvailabilityState
}

// ProviderMetrics expone los contadores físicos observados por un proveedor:
// descargas reales y documentos procesados, separados de las consultas.
type ProviderMetrics interface {
	Downloads() int
	DocsParsed() int
}

// InitErrorReporter expone el error de inicialización de un adaptador que no
// pudo construirse, para que el informe lo registre sin detener a los demás.
type InitErrorReporter interface {
	InitError() string
}

// ProviderAvailability evalúa la disponibilidad de un proveedor registrado.
// Un proveedor que no reporta Availability se deriva de Status y Requirements.
func ProviderAvailability(p Provider) AvailabilityState {
	if p == nil {
		return AvailabilityTemporarilyUnavailable
	}
	if a, ok := p.(AvailabilityReporter); ok {
		return a.Availability()
	}
	if p.Capabilities() == 0 {
		return AvailabilityUnsupported
	}
	switch p.Status() {
	case StatusEnabled:
		return AvailabilityReady
	case StatusDegraded:
		return AvailabilityTemporarilyUnavailable
	case StatusUnavailable:
		reqs := ProviderRequirements(p)
		missingConfig, missingCreds := false, false
		for _, r := range reqs {
			if r.Satisfied {
				continue
			}
			if r.Kind == RequirementKindCredentials {
				missingCreds = true
			} else {
				missingConfig = true
			}
		}
		if missingCreds {
			return AvailabilityCredentialsRequired
		}
		if missingConfig {
			return AvailabilityConfigurationRequired
		}
		return AvailabilityTemporarilyUnavailable
	default:
		return AvailabilityUnsupported
	}
}

// ProviderRequirements devuelve una copia de los requisitos reportados.
func ProviderRequirements(p Provider) []Requirement {
	if p == nil {
		return nil
	}
	if rr, ok := p.(RequirementReporter); ok {
		reqs := rr.Requirements()
		return append([]Requirement(nil), reqs...)
	}
	return nil
}

// CapabilitySet declara qué interfaces implementa de hecho un proveedor.
type CapabilitySet uint8

const (
	CapSearch      CapabilitySet = 1 << iota // Searcher
	CapRepository                            // RepositorySearcher
	CapDirectory                             // DirectorySearcher
	CapDocument                              // DocumentSearcher
	CapPublicIndex                           // PublicIndexSearcher
)

var capabilityOrder = []struct {
	bit  CapabilitySet
	name string
}{
	{CapSearch, "search"},
	{CapRepository, "repository"},
	{CapDirectory, "directory"},
	{CapDocument, "document"},
	{CapPublicIndex, "public_index"},
}

// Has informa si el conjunto incluye la capacidad pedida.
func (c CapabilitySet) Has(bit CapabilitySet) bool { return c&bit != 0 }

// String devuelve los nombres en orden canónico, separados por «|», o «none».
func (c CapabilitySet) String() string {
	out := ""
	for _, e := range capabilityOrder {
		if c.Has(e.bit) {
			if out != "" {
				out += "|"
			}
			out += e.name
		}
	}
	if out == "" {
		return "none"
	}
	return out
}

// Límites operativos del motor (valores por defecto de configuración).
const (
	DefaultMaxDocumentBytes = 10 << 20 // 10 MiB por documento
	MaxReferencesPerDoc     = 500      // referencias por documento
	MaxHTMLDepth            = 512      // límite documentado de x/net/html.Parse
	DefaultMaxCrawlDepth    = 3
)

// NewError construye un error tipado del dominio reusando contract.ErrorClass.
// class puede quedar vacío cuando la capa que llama clasifica después.
func NewError(class contract.ErrorClass, op, code string, retryable bool, detail string, cause error) *contract.Error {
	return &contract.Error{Class: class, Op: op, Code: code, Retryable: retryable, Detail: detail, Err: cause}
}

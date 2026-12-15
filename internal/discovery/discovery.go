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

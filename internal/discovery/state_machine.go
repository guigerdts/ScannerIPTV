package discovery

import (
	"errors"
	"fmt"

	"scanneriptv/internal/contract"
)

// ErrIntegrity señala una transición o combinación de estados imposible por contrato
// (I-D5). No es un error de operación: es un defecto de quien produce el estado.
var ErrIntegrity = errors.New("discovery: combinación de estado imposible por contrato")

// Event es la causa registrada de una transición. Toda transición exige un evento.
type Event string

const (
	EvPublish Event = "candidate.published"
	EvReject  Event = "candidate.rejected"
	EvAccept  Event = "candidate.accepted"

	EvLease           Event = "crawl.lease"
	EvLeaseExpired    Event = "crawl.lease_expired"
	EvPolicyDenied    Event = "crawl.policy_denied"
	EvBudgetExhausted Event = "crawl.budget_exhausted"
	EvFetchStart      Event = "crawl.fetch_start"
	EvFetchOK         Event = "crawl.fetch_ok"
	EvFetchRetryable  Event = "crawl.fetch_retryable"
	EvFetchPermanent  Event = "crawl.fetch_permanent"
	EvExtractStart    Event = "crawl.extract_start"
	EvExtractDone     Event = "crawl.extract_done"
	EvExtractRetry    Event = "crawl.extract_retryable"
	EvBackoffElapsed  Event = "crawl.backoff_elapsed"

	EvBeginExtract       Event = "catalog.extract_begin"
	EvExtractExtracted   Event = "catalog.extracted"
	EvExtractEmpty       Event = "catalog.empty"
	EvExtractUnsupported Event = "catalog.unsupported_format"
	EvExtractParseError  Event = "catalog.parse_error"

	EvNormalize Event = "channel.normalized"
	EvDuplicate Event = "channel.duplicate"
	EvUnique    Event = "channel.unique"

	EvExportOK                 Event = "export.renamed"
	EvExcludePolicy            Event = "export.excluded_policy_d5"
	EvExcludeNoEvidence        Event = "export.excluded_no_evidence"
	EvExcludeDuplicateResolved Event = "export.excluded_duplicate_resolved"
)

func integrity(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrIntegrity, fmt.Sprintf(format, args...))
}

// StepA valida una transición de admisión de candidato.
func StepA(from DiscoveryState, ev Event, to DiscoveryState) error {
	ok := false
	switch from {
	case DiscoveryCandidate:
		ok = (ev == EvPublish && to == DiscoveryDiscovered) ||
			(ev == EvReject && to == DiscoveryRejected)
	case DiscoveryDiscovered:
		ok = (ev == EvAccept && to == DiscoveryAccepted) ||
			(ev == EvReject && to == DiscoveryRejected)
	}
	if !ok {
		return integrity("A: %s + %s -> %s", from, ev, to)
	}
	return nil
}

// StepC valida una transición de extracción de catálogo.
func StepC(from CatalogExtractionState, ev Event, to CatalogExtractionState) error {
	ok := false
	switch from {
	case ExtractNotAttempted:
		ok = ev == EvBeginExtract && to == ExtractExtracting
	case ExtractExtracting:
		ok = (ev == EvExtractExtracted && to == ExtractExtracted) ||
			(ev == EvExtractEmpty && to == ExtractEmpty) ||
			(ev == EvExtractUnsupported && to == ExtractUnsupportedFormat) ||
			(ev == EvExtractParseError && to == ExtractParseError)
	}
	if !ok {
		return integrity("C: %s + %s -> %s", from, ev, to)
	}
	return nil
}

// StepD valida una transición de identificación de canal.
func StepD(from ChannelIdentificationState, ev Event, to ChannelIdentificationState) error {
	ok := false
	switch from {
	case Identified:
		ok = ev == EvNormalize && to == Normalized
	case Normalized:
		ok = (ev == EvDuplicate && to == Duplicate) ||
			(ev == EvUnique && to == ReadyForValidation)
	}
	if !ok {
		return integrity("D: %s + %s -> %s", from, ev, to)
	}
	return nil
}

// StepF valida una transición de exportación.
func StepF(from ExportState, ev Event, to ExportState) error {
	ok := false
	if from == Eligible {
		ok = (ev == EvExportOK && to == Exported) ||
			(ev == EvExcludePolicy && to == ExcludedPolicyD5) ||
			(ev == EvExcludeNoEvidence && to == ExcludedNoEvidence) ||
			(ev == EvExcludeDuplicateResolved && to == ExcludedDuplicateResolved)
	}
	if !ok {
		return integrity("F: %s + %s -> %s", from, ev, to)
	}
	return nil
}

// StepG aplica un evento a la máquina persistida G y devuelve el nuevo estado.
func StepG(from CrawlState, ev Event) (CrawlState, error) {
	to := CrawlState("")
	switch from {
	case CrawlPending:
		switch ev {
		case EvLease:
			to = CrawlLeased
		case EvPolicyDenied:
			to = CrawlSkipped
		case EvBudgetExhausted:
			to = CrawlBudgetExhausted
		}
	case CrawlLeased:
		switch ev {
		case EvFetchStart:
			to = CrawlFetching
		case EvLeaseExpired:
			to = CrawlPending
		}
	case CrawlFetching:
		switch ev {
		case EvFetchOK:
			to = CrawlFetched
		case EvFetchRetryable:
			to = CrawlRetryWait
		case EvFetchPermanent:
			to = CrawlPermanentFailure
		}
	case CrawlFetched:
		if ev == EvExtractStart {
			to = CrawlExtracting
		}
	case CrawlExtracting:
		switch ev {
		case EvExtractDone:
			to = CrawlDone
		case EvExtractRetry:
			to = CrawlRetryWait
		}
	case CrawlRetryWait:
		if ev == EvBackoffElapsed {
			to = CrawlPending
		}
	}
	if to == "" {
		return "", integrity("G: %s + %s", from, ev)
	}
	return to, nil
}

// Projection es la entrada de la proyección B. G y C son los estados persistidos;
// Truncated marca que el documento no se leyó completo; Class solo se consulta cuando
// G = permanent_failure, porque G por sí solo no distingue la causa del fallo.
type Projection struct {
	G         CrawlState
	C         CatalogExtractionState
	Truncated bool
	Class     contract.ErrorClass
}

// ProjectB implementa projectB(G, C, truncated) de 01 §4.B: una función total y pura
// sobre las combinaciones válidas del contrato. Toda combinación imposible devuelve
// ErrIntegrity, nunca un valor por defecto.
func ProjectB(p Projection) (SourceProcessingState, error) {
	if !p.G.Valid() {
		return "", integrity("G fuera del enum: %q", p.G)
	}
	if !p.C.Valid() {
		return "", integrity("C fuera del enum: %q", p.C)
	}

	// §4.B.3: qué C admite cada G.
	validC := func(c CatalogExtractionState) bool {
		switch p.G {
		case CrawlPending, CrawlRetryWait, CrawlLeased, CrawlFetching, CrawlFetched,
			CrawlSkipped, CrawlBudgetExhausted, CrawlPermanentFailure:
			return c == ExtractNotAttempted
		case CrawlExtracting:
			return c == ExtractNotAttempted || c == ExtractExtracting
		case CrawlDone:
			return c.Terminal()
		}
		return false
	}
	if !validC(p.C) {
		return "", integrity("G=%s con C=%s", p.G, p.C)
	}

	// Precedencia 1: política antes del fetch.
	if p.G == CrawlSkipped || p.G == CrawlBudgetExhausted {
		return ProcPolicyRejected, nil
	}
	// Precedencia 2: fallo permanente de fetch, por clase.
	if p.G == CrawlPermanentFailure {
		switch p.Class {
		case contract.ClassDNS, contract.ClassConnect, contract.ClassTLS,
			contract.ClassTimeout, contract.ClassHTTPStatus:
			return ProcNetworkError, nil
		case contract.ClassAuth:
			return ProcAuthError, nil
		case contract.ClassFormat:
			return ProcFormatError, nil
		case contract.ClassUnsupported, contract.ClassLimit:
			return ProcPolicyRejected, nil
		case contract.ClassInternal:
			return ProcInternalError, nil
		default:
			// ClassCancelled y clases desconocidas son imposibles por contrato.
			return "", integrity("permanent_failure con ErrorClass %q", p.Class)
		}
	}
	// Precedencia 3: documento listo, resuelto por C terminal y truncamiento.
	if p.G == CrawlDone {
		switch p.C {
		case ExtractExtracted:
			if p.Truncated {
				return ProcTruncated, nil
			}
			return ProcReady, nil
		case ExtractEmpty:
			if p.Truncated {
				return ProcTruncated, nil
			}
			return ProcEmpty, nil
		case ExtractUnsupportedFormat:
			return ProcUnsupportedFormat, nil
		case ExtractParseError:
			return ProcFormatError, nil
		}
	}
	// Precedencias 4–7: estrictamente por G.
	switch p.G {
	case CrawlExtracting:
		return ProcExtracting, nil
	case CrawlFetched:
		return ProcFetched, nil
	case CrawlLeased, CrawlFetching:
		return ProcFetching, nil
	case CrawlPending, CrawlRetryWait:
		return ProcPending, nil
	}
	return "", integrity("sin regla para G=%s C=%s", p.G, p.C)
}

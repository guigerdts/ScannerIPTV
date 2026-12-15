package discovery

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

// TestEnumsStable exige que cada enum tenga tokens canónicos estables y Valid() coherente.
func TestEnumsStable(t *testing.T) {
	axes := []struct {
		name   string
		axis   string
		values []interface {
			String() string
			Valid() bool
		}
	}{
		{"DiscoveryState", "candidate_admission", []interface {
			String() string
			Valid() bool
		}{DiscoveryCandidate, DiscoveryDiscovered, DiscoveryRejected, DiscoveryAccepted}},
		{"CrawlState", "crawl_task", []interface {
			String() string
			Valid() bool
		}{CrawlPending, CrawlLeased, CrawlFetching, CrawlFetched, CrawlExtracting,
			CrawlRetryWait, CrawlDone, CrawlSkipped, CrawlPermanentFailure, CrawlBudgetExhausted}},
		{"CatalogExtractionState", "catalog_extraction", []interface {
			String() string
			Valid() bool
		}{ExtractNotAttempted, ExtractExtracting, ExtractExtracted, ExtractEmpty,
			ExtractUnsupportedFormat, ExtractParseError}},
		{"ChannelIdentificationState", "channel_identification", []interface {
			String() string
			Valid() bool
		}{Identified, Normalized, Duplicate, ReadyForValidation}},
		{"ExportState", "export", []interface {
			String() string
			Valid() bool
		}{Eligible, ExcludedPolicyD5, ExcludedNoEvidence, ExcludedDuplicateResolved, Exported}},
		{"SourceProcessingState", "source_processing_projection", []interface {
			String() string
			Valid() bool
		}{ProcPending, ProcFetching, ProcFetched, ProcExtracting, ProcReady, ProcEmpty,
			ProcUnsupportedFormat, ProcFormatError, ProcNetworkError, ProcAuthError,
			ProcInternalError, ProcTruncated, ProcPolicyRejected}},
	}

	for _, ax := range axes {
		seen := map[string]bool{}
		for _, v := range ax.values {
			tok := v.String()
			if tok == "" || strings.HasPrefix(tok, "invalid") || strings.HasPrefix(tok, ax.name) {
				t.Fatalf("%s: token no canónico: %q", ax.name, tok)
			}
			if !v.Valid() {
				t.Fatalf("%s: %q debería ser válido", ax.name, tok)
			}
			if seen[tok] {
				t.Fatalf("%s: token duplicado %q", ax.name, tok)
			}
			seen[tok] = true
		}
	}

	if DiscoveryCandidate.Valid() != true || DiscoveryState("nope").Valid() {
		t.Fatal("DiscoveryState.Valid no discrimina valores")
	}
	if CrawlState("nope").Valid() || ExportState("nope").Valid() {
		t.Fatal("Valid acepta valores fuera del enum")
	}
	if CrawlPending.String() != "pending" || ProcPending.String() != "pending" {
		t.Fatal("tokens canónicos alterados")
	}
	if ProcTruncated.String() != "truncated" || Exported.String() != "exported" {
		t.Fatal("tokens canónicos alterados")
	}
}

// TestAxesAreDistinct exige un eje declarado por enum y ningún eje compartido (I-D6).
func TestAxesAreDistinct(t *testing.T) {
	axes := []Axis{
		DiscoveryCandidate.Axis(), CrawlPending.Axis(), ExtractNotAttempted.Axis(),
		Identified.Axis(), Eligible.Axis(), ProcPending.Axis(),
	}
	want := []Axis{
		AxisCandidateAdmission, AxisCrawlTask, AxisCatalogExtraction,
		AxisChannelIdentify, AxisExport, AxisSourceProcessing,
	}
	for i := range want {
		if axes[i] != want[i] {
			t.Fatalf("eje %d = %q, quiero %q", i, axes[i], want[i])
		}
	}
	seen := map[Axis]bool{}
	for _, a := range axes {
		if seen[a] {
			t.Fatalf("eje reutilizado: %q", a)
		}
		seen[a] = true
	}
}

// TestCapabilitySet verifica el bitset cerrado de cinco capacidades.
func TestCapabilitySet(t *testing.T) {
	all := CapSearch | CapRepository | CapDirectory | CapDocument | CapPublicIndex
	for _, c := range []CapabilitySet{CapSearch, CapRepository, CapDirectory, CapDocument, CapPublicIndex} {
		if !all.Has(c) {
			t.Fatalf("capacidad %v ausente del conjunto completo", c)
		}
		if c == 0 || c&(c-1) != 0 {
			t.Fatalf("capacidad %v no es un bit único", c)
		}
	}
	if CapSearch.Has(CapDocument) {
		t.Fatal("CapSearch declara CapDocument")
	}
	if got := all.String(); got != "search|repository|directory|document|public_index" {
		t.Fatalf("String() = %q", got)
	}
	if CapabilitySet(0).String() != "none" {
		t.Fatalf("conjunto vacío = %q", CapabilitySet(0).String())
	}
	if all&CapSearch == 0 {
		t.Fatal("álgebra de bits roto")
	}
}

// TestProviderIDAndStatus fija los valores de contrato de proveedor.
func TestProviderIDAndStatus(t *testing.T) {
	if ProviderID("github").String() != "github" {
		t.Fatal("ProviderID.String alterado")
	}
	for _, s := range []ProviderStatus{StatusEnabled, StatusDisabled, StatusDegraded, StatusUnavailable} {
		if !s.Valid() {
			t.Fatalf("estado %q inválido", s)
		}
	}
	if ProviderStatus("bogus").Valid() {
		t.Fatal("ProviderStatus.Valid acepta valor fuera de contrato")
	}
}

// TestNoContractStateRedeclared prohíbe re-declarar o aliasar contract.State (I-D6, S3).
func TestNoContractStateRedeclared(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, forbidden := range []string{"type State ", "type State=", "= contract.State"} {
			if strings.Contains(src, forbidden) {
				t.Fatalf("%s re-declara o aliasa contract.State: %q", f, forbidden)
			}
		}
	}
}

// TestErrorHelper construye un error tipado reusando contract.ErrorClass.
func TestErrorHelper(t *testing.T) {
	e := NewError(contract.ClassHTTPStatus, "fetch", "http.429", true, "reintentar", nil)
	if e == nil || e.Op != "fetch" || e.Code != "http.429" || !e.Retryable {
		t.Fatalf("error mal construido: %+v", e)
	}
	if e.Class != contract.ClassHTTPStatus {
		t.Fatalf("clase perdida: %q", e.Class)
	}
	cause := os.ErrNotExist
	e2 := NewError(contract.ClassFormat, "parse", "format", false, "", cause)
	if e2.Err != cause {
		t.Fatal("la causa no se envuelve")
	}
}

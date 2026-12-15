package discovery

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

var allG = []CrawlState{
	CrawlPending, CrawlRetryWait, CrawlLeased, CrawlFetching, CrawlFetched,
	CrawlExtracting, CrawlDone, CrawlSkipped, CrawlBudgetExhausted, CrawlPermanentFailure,
}

var allC = []CatalogExtractionState{
	ExtractNotAttempted, ExtractExtracting, ExtractExtracted, ExtractEmpty,
	ExtractUnsupportedFormat, ExtractParseError,
}

// TestProjectBExhaustive cubre el producto cartesiano G×C: cada celda produce un B
// válido o un error de integridad, nunca ambos ni ninguno (T-DOM-01).
func TestProjectBExhaustive(t *testing.T) {
	valid := 0
	invalid := 0
	for _, g := range allG {
		if !g.Valid() {
			t.Fatalf("G inválido en tabla: %q", g)
		}
		for _, c := range allC {
			if !c.Valid() {
				t.Fatalf("C inválido en tabla: %q", c)
			}
			for _, trunc := range []bool{false, true} {
				got, err := ProjectB(Projection{G: g, C: c, Truncated: trunc, Class: contract.ClassDNS})
				if err != nil {
					if !errors.Is(err, ErrIntegrity) {
						t.Fatalf("G=%s C=%s trunc=%v: error no es de integridad: %v", g, c, trunc, err)
					}
					invalid++
					continue
				}
				if !got.Valid() {
					t.Fatalf("G=%s C=%s trunc=%v: B inválido %q", g, c, trunc, got)
				}
				valid++
			}
		}
	}
	if valid == 0 || invalid == 0 {
		t.Fatalf("tabla no discriminante: valid=%d invalid=%d", valid, invalid)
	}
	// 10 G × 6 C × 2 truncamientos = 120 celdas, todas resueltas.
	if valid+invalid != len(allG)*len(allC)*2 {
		t.Fatalf("celdas cubiertas = %d", valid+invalid)
	}
}

// TestProjectBDone fija las cuatro salidas de G=done y las dos variantes de truncamiento.
func TestProjectBDone(t *testing.T) {
	cases := []struct {
		c     CatalogExtractionState
		trunc bool
		want  SourceProcessingState
	}{
		{ExtractExtracted, false, ProcReady},
		{ExtractExtracted, true, ProcTruncated},
		{ExtractEmpty, false, ProcEmpty},
		{ExtractEmpty, true, ProcTruncated},
		{ExtractUnsupportedFormat, false, ProcUnsupportedFormat},
		{ExtractUnsupportedFormat, true, ProcUnsupportedFormat},
		{ExtractParseError, false, ProcFormatError},
		{ExtractParseError, true, ProcFormatError},
	}
	for _, tc := range cases {
		got, err := ProjectB(Projection{G: CrawlDone, C: tc.c, Truncated: tc.trunc})
		if err != nil || got != tc.want {
			t.Fatalf("done/%s/trunc=%v = %q, %v; quiero %q", tc.c, tc.trunc, got, err, tc.want)
		}
	}
}

// TestProjectBPermanentFailure mapea las diez clases que producen B y rechaza la imposible.
func TestProjectBPermanentFailure(t *testing.T) {
	cases := []struct {
		class contract.ErrorClass
		want  SourceProcessingState
	}{
		{contract.ClassDNS, ProcNetworkError},
		{contract.ClassConnect, ProcNetworkError},
		{contract.ClassTLS, ProcNetworkError},
		{contract.ClassTimeout, ProcNetworkError},
		{contract.ClassHTTPStatus, ProcNetworkError},
		{contract.ClassAuth, ProcAuthError},
		{contract.ClassFormat, ProcFormatError},
		{contract.ClassUnsupported, ProcPolicyRejected},
		{contract.ClassLimit, ProcPolicyRejected},
		{contract.ClassInternal, ProcInternalError},
	}
	for _, tc := range cases {
		got, err := ProjectB(Projection{G: CrawlPermanentFailure, C: ExtractNotAttempted, Class: tc.class})
		if err != nil || got != tc.want {
			t.Fatalf("%s = %q, %v; quiero %q", tc.class, got, err, tc.want)
		}
	}
	for _, class := range []contract.ErrorClass{contract.ClassCancelled, "", "desconocida"} {
		if _, err := ProjectB(Projection{G: CrawlPermanentFailure, C: ExtractNotAttempted, Class: class}); !errors.Is(err, ErrIntegrity) {
			t.Fatalf("clase %q debía ser integridad, got %v", class, err)
		}
	}
}

// TestProjectBSkipsYBudgets exige policy_rejected sin producción de C.
func TestProjectBSkipsYBudgets(t *testing.T) {
	for _, g := range []CrawlState{CrawlSkipped, CrawlBudgetExhausted} {
		got, err := ProjectB(Projection{G: g, C: ExtractNotAttempted})
		if err != nil || got != ProcPolicyRejected {
			t.Fatalf("%s = %q, %v", g, got, err)
		}
		if _, err := ProjectB(Projection{G: g, C: ExtractExtracted}); !errors.Is(err, ErrIntegrity) {
			t.Fatalf("%s con C terminal debía ser integridad", g)
		}
	}
}

// TestProjectBPureza comprueba determinismo, ausencia de estado y errores en combinaciones
// imposibles del contrato.
func TestProjectBPureza(t *testing.T) {
	p := Projection{G: CrawlDone, C: ExtractExtracted}
	first, err := ProjectB(p)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		got, err := ProjectB(p)
		if err != nil || got != first {
			t.Fatalf("proyección no determinista: %q, %v", got, err)
		}
	}
	impossible := []Projection{
		{G: CrawlPending, C: ExtractExtracted},
		{G: CrawlFetching, C: ExtractEmpty},
		{G: CrawlFetched, C: ExtractParseError},
		{G: CrawlDone, C: ExtractNotAttempted},
		{G: CrawlDone, C: ExtractExtracting},
		{G: CrawlExtracting, C: ExtractExtracted},
		{G: CrawlExtracting, C: ExtractParseError},
		{G: "bogus", C: ExtractNotAttempted},
		{G: CrawlPending, C: "bogus"},
	}
	for _, p := range impossible {
		if _, err := ProjectB(p); !errors.Is(err, ErrIntegrity) {
			t.Fatalf("%+v debía ser integridad, got %v", p, err)
		}
	}
}

// TestCrawlTransitions valida el grafo G y sus eventos (I-D5).
func TestCrawlTransitions(t *testing.T) {
	valid := []struct {
		from CrawlState
		ev   Event
		to   CrawlState
	}{
		{CrawlPending, EvLease, CrawlLeased},
		{CrawlPending, EvPolicyDenied, CrawlSkipped},
		{CrawlPending, EvBudgetExhausted, CrawlBudgetExhausted},
		{CrawlLeased, EvFetchStart, CrawlFetching},
		{CrawlLeased, EvLeaseExpired, CrawlPending},
		{CrawlFetching, EvFetchOK, CrawlFetched},
		{CrawlFetching, EvFetchRetryable, CrawlRetryWait},
		{CrawlFetching, EvFetchPermanent, CrawlPermanentFailure},
		{CrawlFetched, EvExtractStart, CrawlExtracting},
		{CrawlExtracting, EvExtractDone, CrawlDone},
		{CrawlExtracting, EvExtractRetry, CrawlRetryWait},
		{CrawlRetryWait, EvBackoffElapsed, CrawlPending},
	}
	for _, tc := range valid {
		got, err := StepG(tc.from, tc.ev)
		if err != nil || got != tc.to {
			t.Fatalf("%s + %s = %q, %v; quiero %q", tc.from, tc.ev, got, err, tc.to)
		}
	}
	if _, err := StepG(CrawlDone, EvLease); !errors.Is(err, ErrIntegrity) {
		t.Fatal("estado terminal aceptó transición")
	}
	if _, err := StepG(CrawlPending, EvFetchOK); !errors.Is(err, ErrIntegrity) {
		t.Fatal("evento fuera de lugar aceptado")
	}
	if _, err := StepG(CrawlFetching, "bogus"); !errors.Is(err, ErrIntegrity) {
		t.Fatal("evento desconocido aceptado")
	}
}

// TestMachinesA_C_D_F valida los grafos de los ejes restantes.
func TestMachinesA_C_D_F(t *testing.T) {
	if err := StepA(DiscoveryCandidate, EvPublish, DiscoveryDiscovered); err != nil {
		t.Fatal(err)
	}
	if err := StepA(DiscoveryCandidate, EvReject, DiscoveryRejected); err != nil {
		t.Fatal(err)
	}
	if err := StepA(DiscoveryDiscovered, EvAccept, DiscoveryAccepted); err != nil {
		t.Fatal(err)
	}
	if err := StepA(DiscoveryCandidate, EvAccept, DiscoveryAccepted); !errors.Is(err, ErrIntegrity) {
		t.Fatal("A aceptó salto inválido")
	}
	if err := StepA(DiscoveryRejected, EvAccept, DiscoveryAccepted); !errors.Is(err, ErrIntegrity) {
		t.Fatal("A reabrió un rechazado")
	}

	if err := StepC(ExtractNotAttempted, EvBeginExtract, ExtractExtracting); err != nil {
		t.Fatal(err)
	}
	if err := StepC(ExtractExtracting, EvExtractExtracted, ExtractExtracted); err != nil {
		t.Fatal(err)
	}
	if err := StepC(ExtractExtracting, EvExtractUnsupported, ExtractUnsupportedFormat); err != nil {
		t.Fatal(err)
	}
	if err := StepC(ExtractNotAttempted, EvExtractExtracted, ExtractExtracted); !errors.Is(err, ErrIntegrity) {
		t.Fatal("C extrajo sin extraer")
	}

	if err := StepD(Identified, EvNormalize, Normalized); err != nil {
		t.Fatal(err)
	}
	if err := StepD(Normalized, EvDuplicate, Duplicate); err != nil {
		t.Fatal(err)
	}
	if err := StepD(Normalized, EvUnique, ReadyForValidation); err != nil {
		t.Fatal(err)
	}
	if err := StepD(Identified, EvDuplicate, Duplicate); !errors.Is(err, ErrIntegrity) {
		t.Fatal("D dedujo sin normalizar")
	}

	if err := StepF(Eligible, EvExportOK, Exported); err != nil {
		t.Fatal(err)
	}
	if err := StepF(Eligible, EvExcludePolicy, ExcludedPolicyD5); err != nil {
		t.Fatal(err)
	}
	if err := StepF(Exported, EvExportOK, Exported); !errors.Is(err, ErrIntegrity) {
		t.Fatal("F reexportó un terminal")
	}
}

// TestNoHandWrittenB prohíbe construir B con literales fuera de la proyección: el
// único lugar del paquete que puede nombrar los valores de B es state_machine.go.
func TestNoHandWrittenB(t *testing.T) {
	if err := assertBOnlyInProjection("."); err != nil {
		t.Fatal(err)
	}
}

// assertBOnlyInProjection busca tokens Proc* fuera de discovery.go (declaración) y
// state_machine.go (proyección).
func assertBOnlyInProjection(dir string) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return err
	}
	for _, f := range files {
		base := filepath.Base(f)
		if base == "discovery.go" || base == "state_machine.go" || strings.HasSuffix(base, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		if strings.Contains(string(b), "Proc") {
			return errBInWrongFile(base)
		}
	}
	return nil
}

func errBInWrongFile(name string) error {
	return errors.New("SourceProcessingState asignado a mano en " + name)
}

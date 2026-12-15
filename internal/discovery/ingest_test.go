package discovery

import (
	"bytes"
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
	"scanneriptv/internal/source"
)

func ingestTestSource(t *testing.T, raw string) DiscoveredSource {
	t.Helper()
	canon, cerr := CanonicalKey(raw)
	if cerr != nil {
		t.Fatalf("CanonicalKey: %v", cerr)
	}
	edge, err := NewEdge("doc-1", raw, "m3u.entry", fixedNow())
	if err != nil {
		t.Fatalf("NewEdge: %v", err)
	}
	return DiscoveredSource{
		SourceID:   contract.Fingerprint(canon),
		RawURL:     raw,
		Label:      contract.Redact(raw),
		RunID:      "run-test",
		Depth:      1,
		ProviderID: "provider-a",
		QueryID:    "q1:test",
		Lineage:    []ReferenceEdge{edge},
	}
}

func ingestTestChannels() []IPTVChannel {
	return []IPTVChannel{
		{
			Seq:        1,
			Name:       "Canal A",
			RawURL:     "https://cdn.example.com/a.m3u8",
			URL:        "https://cdn.example.com/a.m3u8",
			HTTP:       contract.HTTPHeaders{UserAgent: "UA-test", Referer: "https://ref.example.com/"},
			Directives: []contract.Directive{{Tag: "#EXTVLCOPT", Value: "http-user-agent=UA-test", Line: 1}},
			Line:       2,
		},
		{
			Seq:    2,
			Name:   "Canal B",
			RawURL: "https://cdn.example.com/b.m3u8",
			URL:    "https://cdn.example.com/b.m3u8",
			Line:   3,
		},
	}
}

// T-INT-03 (postcondición) — cada entrada usa SourceKind=discovered con la huella de
// su propia referencia; el orden y las cabeceras se conservan sin dedupe.
func TestIngestProducesDiscoveredInputs(t *testing.T) {
	src := ingestTestSource(t, "https://example.com/list.m3u8")
	chans := ingestTestChannels()

	inputs, err := Ingest(context.Background(), src, chans)
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if len(inputs) != 2 {
		t.Fatalf("entradas = %d, quiero 2", len(inputs))
	}
	if inputs[0].Ref != "https://cdn.example.com/a.m3u8" || inputs[1].Ref != "https://cdn.example.com/b.m3u8" {
		t.Fatalf("orden alterado: %+v", inputs)
	}
	if inputs[0].Xtream != nil {
		t.Fatal("una fuente descubierta no puede ser Xtream")
	}
	if inputs[0].Headers.UserAgent != "UA-test" || inputs[0].Headers.Referer != "https://ref.example.com/" {
		t.Fatalf("cabeceras no preservadas: %+v", inputs[0].Headers)
	}
	for i, ch := range chans {
		if ch.Source.Kind != contract.SourceDiscovered {
			t.Fatalf("canal %d: Kind = %q, quiero discovered", i, ch.Source.Kind)
		}
		if ch.Source.Digest != contract.Fingerprint(inputs[i].Ref) {
			t.Fatalf("canal %d: Digest no es la huella de su referencia", i)
		}
		if ch.Source.Label != contract.Redact(inputs[i].Ref) {
			t.Fatalf("canal %d: Label no está redactada", i)
		}
	}
	if src.SourceID != contract.Fingerprint("https://example.com/list.m3u8") {
		t.Fatal("SourceID no es url_fingerprint de la URL canónica")
	}
}

// T-INT-06 — ingerir dos veces produce exactamente las mismas entradas.
func TestIngestIdempotent(t *testing.T) {
	src := ingestTestSource(t, "https://example.com/list.m3u8")
	first, err := Ingest(context.Background(), src, ingestTestChannels())
	if err != nil {
		t.Fatalf("primer Ingest: %v", err)
	}
	second, err := Ingest(context.Background(), src, ingestTestChannels())
	if err != nil {
		t.Fatalf("segundo Ingest: %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("longitudes %d != %d", len(first), len(second))
	}
	for i := range first {
		if first[i].Ref != second[i].Ref {
			t.Fatalf("entrada %d cambió entre ingestiones", i)
		}
	}
}

// Contrato: `SourceID` sin digest es error de contrato, no ingesta parcial silenciosa.
func TestIngestRejectsMissingDigest(t *testing.T) {
	src := ingestTestSource(t, "https://example.com/list.m3u8")
	src.SourceID = ""
	inputs, err := Ingest(context.Background(), src, ingestTestChannels())
	if err == nil {
		t.Fatal("sin digest debe fallar")
	}
	if len(inputs) != 0 {
		t.Fatal("no puede haber ingesta parcial")
	}
	var ce *contract.Error
	if !errors.As(err, &ce) {
		t.Fatalf("error = %T, quiero *contract.Error", err)
	}
	if ce.Code != "ingest.source_id" {
		t.Fatalf("código = %q, quiero ingest.source_id", ce.Code)
	}
}

// I-D2 — una fuente sin camino de procedencia no se ingiere.
func TestIngestRequiresLineage(t *testing.T) {
	src := ingestTestSource(t, "https://example.com/list.m3u8")
	src.Lineage = nil
	if _, err := Ingest(context.Background(), src, ingestTestChannels()); !errors.Is(err, ErrNoLineage) {
		t.Fatalf("sin linaje: %v, quiero ErrNoLineage", err)
	}
}

// T-INT-05 — con ctx cancelado no se ingiere nada y lo ya devuelto por llamadas
// previas queda en manos del llamador.
func TestIngestCancellationBetweenSources(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	first, err := Ingest(ctx, ingestTestSource(t, "https://example.com/a.m3u8"), ingestTestChannels())
	if err != nil {
		t.Fatalf("primer Ingest: %v", err)
	}
	if len(first) != 2 {
		t.Fatalf("primer Ingest = %d entradas", len(first))
	}

	cancel()
	second, err := Ingest(ctx, ingestTestSource(t, "https://example.com/b.m3u8"), ingestTestChannels())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("segundo Ingest: %v, quiero context.Canceled", err)
	}
	if len(second) != 0 {
		t.Fatal("la fuente cancelada no puede producir entradas")
	}
	if len(first) != 2 {
		t.Fatal("las entradas ya devueltas deben conservarse")
	}
}

// T-INT-04 (lado descubrimiento) — dos fuentes con el mismo canal conservan ambas
// procedencias; la ingesta no deduplica ni reordena.
func TestIngestTwoSourcesSameChannelKeepBothLineages(t *testing.T) {
	const chURL = "https://cdn.example.com/shared.m3u8"
	chans := []IPTVChannel{{Seq: 1, RawURL: chURL, URL: chURL, Line: 2}, {Seq: 2, RawURL: chURL, URL: chURL, Line: 3}}

	a := ingestTestSource(t, "https://a.example.com/list.m3u8")
	b := ingestTestSource(t, "https://b.example.com/list.m3u8")
	inA, err := Ingest(context.Background(), a, chans)
	if err != nil {
		t.Fatalf("Ingest A: %v", err)
	}
	inB, err := Ingest(context.Background(), b, chans)
	if err != nil {
		t.Fatalf("Ingest B: %v", err)
	}
	if len(inA) != 2 || len(inB) != 2 {
		t.Fatalf("la ingesta deduplicó canales: %d/%d", len(inA), len(inB))
	}
	if a.SourceID == b.SourceID {
		t.Fatal("dos fuentes distintas deben conservar identidades distintas")
	}

	dir := t.TempDir()
	store, err := OpenProvenance(ProvenanceOptions{Dir: dir, RunID: "run-test", Now: fixedNow})
	if err != nil {
		t.Fatalf("OpenProvenance: %v", err)
	}
	defer func() { _ = store.Close() }()
	for _, s := range []DiscoveredSource{a, b} {
		for _, e := range s.Lineage {
			if err := store.AddEdge(e); err != nil {
				t.Fatalf("AddEdge: %v", err)
			}
		}
	}
	if got := len(store.Edges()); got != 2 {
		t.Fatalf("caminos conservados = %d, quiero 2", got)
	}
}

// T-INT-01 (lado descubrimiento) — la ingesta no produce ningún veredicto ni estado de
// validación: la entrada es solo una referencia. El gate L5 real vive en `classify` y
// en la suite e2e; aquí se prueba que el descubrimiento no puede saltárselo.
func TestIngestCarriesNoValidationState(t *testing.T) {
	inputs, err := Ingest(context.Background(), ingestTestSource(t, "https://example.com/list.m3u8"), ingestTestChannels())
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	for i, in := range inputs {
		if in.Ref == "" {
			t.Fatalf("entrada %d sin referencia", i)
		}
		if in.Xtream != nil {
			t.Fatalf("entrada %d no puede ser Xtream", i)
		}
	}
}

// T-INT-02 + T-INT-07 — verificación estática: el paquete de descubrimiento no importa
// `classify` ni `journal`, no referencia `contract.State`, `source.State` ni
// `source.Result`. Sin esa superficie, no puede asignar ni leer estados de validación.
func TestDiscoveryNeverTouchesValidationState(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	fset := token.NewFileSet()
	scanned := 0
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly|parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		scanned++
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			if p == "scanneriptv/internal/classify" || p == "scanneriptv/internal/journal" {
				t.Fatalf("%s importa %q: el descubrimiento no puede clasificar ni escribir el journal", path, p)
			}
		}
	}

	// Segunda pasada con el AST completo para los selectores prohibidos.
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch id.Name {
			case "contract":
				if sel.Sel.Name == "State" {
					t.Fatalf("%s referencia contract.State", path)
				}
			case "source":
				if sel.Sel.Name == "State" || sel.Sel.Name == "Result" {
					t.Fatalf("%s referencia source.%s", path, sel.Sel.Name)
				}
			case "classify":
				t.Fatalf("%s referencia classify.%s", path, sel.Sel.Name)
			}
			return true
		})
	}
	if scanned == 0 {
		t.Fatal("no se escaneó ningún archivo de producción")
	}
}

// T-INT-03 (comportamiento) — `SourceKind=discovered` no cambia lo que el validador ve:
// el mismo canal con `http` o con `discovered` exporta bytes idénticos.
func TestDiscoveredKindDoesNotChangeExport(t *testing.T) {
	const list = "#EXTM3U\n#EXTINF:-1,Canal A\nhttps://cdn.example.com/a.m3u8\n"
	httpSrc := contract.SourceID{Kind: contract.SourceHTTP, Label: "src", Digest: "d"}
	discSrc := contract.SourceID{Kind: contract.SourceDiscovered, Label: "src", Digest: "d"}

	plHTTP, err := m3u.Parse(strings.NewReader(list), contract.ParseOptions{Base: "https://example.com/l.m3u8", Source: httpSrc})
	if err != nil {
		t.Fatalf("Parse http: %v", err)
	}
	plDisc, err := m3u.Parse(strings.NewReader(list), contract.ParseOptions{Base: "https://example.com/l.m3u8", Source: discSrc})
	if err != nil {
		t.Fatalf("Parse discovered: %v", err)
	}
	var bufHTTP, bufDisc bytes.Buffer
	if err := (m3u.Writer{}).Write(context.Background(), &bufHTTP, plHTTP.Channels); err != nil {
		t.Fatalf("Write http: %v", err)
	}
	if err := (m3u.Writer{}).Write(context.Background(), &bufDisc, plDisc.Channels); err != nil {
		t.Fatalf("Write discovered: %v", err)
	}
	if bufHTTP.String() != bufDisc.String() {
		t.Fatalf("el kind declarativo cambió la exportación:\nhttp:\n%s\ndiscovered:\n%s", bufHTTP.String(), bufDisc.String())
	}
}

// `source.Load` recibe el `source.Input` producido sin cambios de comportamiento: la
// referencia efectiva se conserva byte a byte y las cabeceras viajan intactas.
func TestIngestInputsAreSourceInputs(t *testing.T) {
	inputs, err := Ingest(context.Background(), ingestTestSource(t, "https://example.com/list.m3u8"), ingestTestChannels())
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	var _ []source.Input = inputs
	if inputs[0].Ref != "https://cdn.example.com/a.m3u8" {
		t.Fatalf("Ref alterada: %q", inputs[0].Ref)
	}
}

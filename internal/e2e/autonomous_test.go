package e2e

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/app"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/discovery"
	"scanneriptv/internal/transport"
)

// stubDiscoverProvider entrega candidatos fijos y registra las consultas que recibió,
// de modo que la prueba pueda demostrar que fue el motor de consultas —y no una
// semilla literal— quien condujo la búsqueda.
type stubDiscoverProvider struct {
	cands     []discovery.Candidate
	queries   []string
	status    discovery.ProviderStatus
	requested bool
}

func (s *stubDiscoverProvider) ID() discovery.ProviderID { return "stub" }
func (s *stubDiscoverProvider) Capabilities() discovery.CapabilitySet {
	return discovery.CapRepository
}
func (s *stubDiscoverProvider) Status() discovery.ProviderStatus { return s.status }
func (s *stubDiscoverProvider) Close() error                     { return nil }
func (s *stubDiscoverProvider) SearchRepositories(_ context.Context, q discovery.Query, _ discovery.Page) (discovery.ResultPage, error) {
	s.queries = append(s.queries, q.Text)
	s.requested = true
	out := discovery.ResultPage{}
	queryID := q.ID
	if queryID == "" {
		queryID = discovery.QueryIDFor(s.ID(), q)
	}
	for _, c := range s.cands {
		c.Provider = s.ID()
		c.QueryID = queryID
		out.Candidates = append(out.Candidates, c)
	}
	return out, nil
}

// TestAutonomousDiscoveryToExport es la prueba integral del núcleo del producto:
// sin ningún --input, sin lista y sin URL inicial, el motor genera consultas, un
// proveedor responde, el crawler sigue las referencias de un documento HTML hasta la
// lista M3U, extrae el canal, y el validador existente lo lleva hasta L5 antes de
// exportarlo. La única pieza sustituida es el proveedor externo (un servidor local);
// el medio, el transporte, la extracción y la validación son los reales.
func TestAutonomousDiscoveryToExport(t *testing.T) {
	mediaDir := t.TempDir()
	makeHLSTS(t, mediaDir, 6)
	writeFile(t, mediaDir, "lista.m3u",
		"#EXTM3U\n"+
			"#EXTINF:-1 tvg-id=\"auto1\" group-title=\"Descubierto\",Canal Autónomo\n"+
			"__BASE__/index.m3u8?token=abc&x=1\n")
	writeFile(t, mediaDir, "page.html",
		`<html><body><a href="/lista.m3u">lista de canales</a></body></html>`)

	srv := serveDir(t, mediaDir)
	// La lista se sirvió antes de conocer el puerto: se reescribe con la base real.
	listaPath := filepath.Join(mediaDir, "lista.m3u")
	writeFile(t, mediaDir, "lista.m3u", strings.Replace(
		readFile(t, listaPath), "__BASE__", srv.URL, 1))

	cfg := testConfig(t)
	cfg.Discovery.StateDir = filepath.Join(t.TempDir(), "discovery-state")
	cfg.Export.Output = filepath.Join(t.TempDir(), "ListaIPTV.m3u")

	settings := discovery.RunSettings{
		MaxCandidates:           5,
		MaxDepth:                2,
		MaxDocuments:            5,
		MaxDocumentsPerProvider: 5,
		MaxDocumentsPerDomain:   5,
		MaxHosts:                5,
		Concurrency:             2,
		PerHost:                 2,
		RequestTimeout:          5 * time.Second,
		ProviderTimeout:         5 * time.Second,
		RunTimeout:              30 * time.Second,
		MaxDocumentBytes:        discovery.DefaultMaxDocumentBytes,
		MaxWireBytes:            discovery.DefaultMaxWireBytes,
		MaxParserNodes:          discovery.DefaultMaxParserNodes,
		MaxReferences:           discovery.DefaultMaxReferences,
		MaxRedirects:            3,
		RetryMaxAttempts:        1,
		Backoff:                 discovery.RetryBackoff{Base: 10 * time.Millisecond, Factor: 2, Cap: 50 * time.Millisecond},
		RobotsCacheTTL:          time.Hour,
		AllowedSchemes:          []string{"http", "https"},
	}
	crawler := discovery.NewCrawler(discovery.CrawlerOptions{
		Fetcher: transport.New(transport.Settings{
			AllowLoopback: true,
			DNS:           time.Second,
			Connect:       time.Second,
			TLS:           time.Second,
			Read:          5 * time.Second,
			MaxRedirects:  3,
			UserAgent:     "iptvscan-test",
		}),
		MaxWireBytes:     settings.MaxWireBytes,
		MaxDocumentBytes: settings.MaxDocumentBytes,
		RetryAttempts:    1,
		RetryBase:        settings.Backoff.Base,
		RetryCap:         settings.Backoff.Cap,
	})

	prov := &stubDiscoverProvider{
		status: discovery.StatusEnabled,
		cands:  []discovery.Candidate{{URL: srv.URL + "/page.html", Title: "página de prueba"}},
	}

	var channels []contract.Channel
	// Seeds nil: la corrida no recibe ninguna entrada del usuario.
	rep, err := discovery.Run(context.Background(), discovery.RunOptions{
		Settings:  settings,
		Providers: []discovery.Provider{prov},
		Crawler:   crawler,
		StateDir:  cfg.Discovery.StateDir,
		RunID:     "run-autonomo",
		OnSource: func(_ discovery.DiscoveredSource, chans []contract.Channel) {
			channels = append(channels, chans...)
		},
	})
	if err != nil {
		t.Fatalf("descubrimiento: %v", err)
	}
	if !prov.requested || len(prov.queries) == 0 {
		t.Fatalf("el motor de consultas no condujo la búsqueda: %#v", prov.queries)
	}
	if len(rep.Documents) != 2 {
		t.Fatalf("documentos = %d, se esperaba HTML + M3U: %#v", len(rep.Documents), rep.Documents)
	}
	if len(channels) != 1 {
		t.Fatalf("canales descubiertos = %d", len(channels))
	}
	// La identidad de fuente descubierta vive en memoria: el M3U exportado no la
	// transporta, así que se verifica antes de validar y exportar.
	if channels[0].Source.Kind != contract.SourceDiscovered {
		t.Fatalf("la fuente del canal no es discovered: %#v", channels[0].Source)
	}

	// Política de responsabilidad: no se exige declaración de derechos por fuente.
	// Un canal descubierto y funcional (L5) se exporta; la validez técnica la decide
	// D5/L5 y la responsabilidad legal es del usuario (advertencia oficial).
	code, rep2 := app.Run(context.Background(), app.Options{
		Config:   cfg,
		Channels: channels,
		Output:   cfg.Export.Output,
		Version:  "test",
		Command:  []string{"discover"},
		Stderr:   &strings.Builder{},
	})
	if code != 0 {
		t.Fatalf("exportación sin declaración de derechos: exit %d, se esperaba 0", code)
	}
	if rep2.Exportable != 1 {
		t.Fatalf("exportables = %d, detalle: %#v", rep2.Exportable, rep2.States)
	}

	pl := parsePlaylist(t, cfg.Export.Output)
	if len(pl.Channels) != 1 {
		t.Fatalf("canales exportados = %d", len(pl.Channels))
	}
	ch := pl.Channels[0]
	if ch.Name != "Canal Autónomo" {
		t.Fatalf("nombre = %q", ch.Name)
	}
	if ch.RawURL != srv.URL+"/index.m3u8?token=abc&x=1" {
		t.Fatalf("URL no preservada: %q", ch.RawURL)
	}
	if n := verifyOutput(t, cfg.Export.Output); n != 1 {
		t.Fatalf("verificación independiente: %d entradas", n)
	}
}

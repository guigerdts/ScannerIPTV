package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"scanneriptv/internal/app"
	"scanneriptv/internal/catalog"
	"scanneriptv/internal/detect"
	"scanneriptv/internal/source"
	"scanneriptv/internal/transport"
	"scanneriptv/internal/urlutil"
)

func runCatalogProject(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog project", flag.ContinueOnError)
	fs.SetOutput(stderr)
	input := fs.String("input", "", "ruta local o URL de la fuente a proyectar")
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if strings.TrimSpace(*input) == "" || fs.NArg() > 0 {
		fmt.Fprintln(stderr, "error: catalog project requiere --input y no acepta posicionales")
		catalogUsage(stderr)
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	fetcher := transport.New(transport.Settings{
		AllowLoopback: cfg.Transport.AllowLoopback,
		DNS:           cfg.Transport.DNSTimeout.Std(),
		Connect:       cfg.Transport.ConnectTimeout.Std(),
		TLS:           cfg.Transport.TLSTimeout.Std(),
		Read:          cfg.Transport.ReadTimeout.Std(),
		MaxRedirects:  cfg.Transport.MaxRedirects,
		KeepAlive:     cfg.Transport.KeepAlive,
	})
	res := source.Load(context.Background(), source.Settings{
		Fetcher:       fetcher,
		Detector:      detect.NewWithSniff(cfg.Detect.MinConfidence, int(cfg.Limits.SniffBytes)),
		MaxBytes:      cfg.Limits.ManifestBytes,
		MaxEntries:    cfg.Limits.MaxEntries,
		AllowLocalDir: false,
		SniffBytes:    int(cfg.Limits.SniffBytes),
	}, source.Input{Ref: *input})
	if len(res.Channels) == 0 {
		fmt.Fprintf(stderr, "error: fuente %s sin canales (%s)\n", res.ID.Label, res.State)
		return ExitNoArtifact
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	runID := fmt.Sprintf("project-%d", time.Now().UnixNano())
	states := map[string]int{}
	projected := 0
	for _, ch := range res.Channels {
		// M3U URLs may be relative to the playlist directory. The validator and
		// the catalog need an unambiguous local path for playback.
		if urlutil.IsLocalPath(ch.URL) {
			resolved := ch.URL
			// m3u.Parse resolves even absolute paths against the playlist base;
			// RawURL keeps the original bytes and is preferred when it exists.
			if ch.RawURL != "" {
				if _, statErr := os.Stat(ch.RawURL); statErr == nil {
					resolved = ch.RawURL
				}
			}
			if _, statErr := os.Stat(resolved); statErr != nil {
				resolved = filepath.Join(filepath.Dir(*input), ch.URL)
			}
			ch.URL = resolved
			ch.RawURL = resolved
		}
		verdict := app.ValidateChannel(context.Background(), cfg, ch)
		if _, err := cat.ProjectChannel(context.Background(), catalog.ChannelProjection{
			Channel:  ch,
			State:    verdict.State,
			MaxLevel: verdict.Level,
			RunID:    runID,
		}); err != nil {
			fmt.Fprintf(stderr, "error: proyectar canal: %v\n", err)
			return ExitNoArtifact
		}
		states[verdict.State.String()]++
		projected++
	}
	out := struct {
		SourceLabel string         `json:"source_label"`
		SourceState string         `json:"source_state"`
		RunID       string         `json:"run_id"`
		Entries     int            `json:"entries"`
		Projected   int            `json:"projected"`
		States      map[string]int `json:"states"`
	}{SourceLabel: res.ID.Label, SourceState: string(res.State), RunID: runID,
		Entries: res.Entries, Projected: projected, States: states}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

func runCatalogPrune(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("catalog prune", flag.ContinueOnError)
	fs.SetOutput(stderr)
	cfgPath := fs.String("config", "", "archivo JSON de configuración")
	if err := fs.Parse(args); err != nil {
		return ExitUsage
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: argumentos posicionales no admitidos: %v\n", fs.Args())
		return ExitUsage
	}
	cfg, code := loadConfig(*cfgPath, stderr)
	if code != 0 {
		return code
	}
	cat, err := catalog.Open(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "error: catálogo no disponible: %v\n", err)
		return ExitNoArtifact
	}
	defer func() { _ = cat.Close() }()
	removed, err := cat.Prune(context.Background(), time.Now().UTC())
	if err != nil {
		fmt.Fprintf(stderr, "error: podar catálogo: %v\n", err)
		return ExitNoArtifact
	}
	out := struct {
		Removed       int64 `json:"removed"`
		RetentionDays int   `json:"retention_days"`
	}{Removed: removed, RetentionDays: cfg.Storage.RetentionDays}
	if err := writeJSON(stdout, out); err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return ExitNoArtifact
	}
	return ExitOK
}

package exportplan

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/catalog"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

// T8.2 / P-N05: el rename confirma la publicación aunque falle el manifiesto;
// el estado publicado y el código de salida no deben contradecirse.
func TestPublishKeepsPublishedStateOnManifestFailure(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.Storage.Path = filepath.Join(dir, "catalog.sqlite")
	cfg.Journal.Dir = filepath.Join(dir, "runs")
	raw := "https://example.test/canal.ts"
	cat, err := catalog.Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cat.ProjectChannel(context.Background(), catalog.ChannelProjection{
		Channel: contract.Channel{URL: raw, RawURL: raw, Name: "Canal"},
		State:   contract.StateFunctional, MaxLevel: contract.LevelAdvance, RunID: "run-n05",
	}); err != nil {
		t.Fatal(err)
	}
	if err := cat.Close(); err != nil {
		t.Fatal(err)
	}
	// Read-only: Build y publish funcionan, RecordExportManifest debe fallar.
	ro, err := catalog.OpenReadOnly(cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	output := filepath.Join(dir, "out.m3u")
	plan, manifestID, err := Publish(context.Background(), cfg, ro, Options{}, output)
	if err != nil {
		t.Fatalf("Publish: %v", err)
	}
	if manifestID != "" {
		t.Fatalf("manifest inesperado: %s", manifestID)
	}
	if plan.ManifestError == "" || !strings.Contains(plan.ManifestError, "read-only") {
		t.Fatalf("error de manifiesto no reportado: %#v", plan)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("artefacto no publicado: %v", err)
	}
	if !strings.Contains(string(data), raw) {
		t.Fatalf("M3U no contiene el canal: %s", data)
	}
}

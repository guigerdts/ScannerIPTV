package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

// T-INT-08 — el run.json de un run con fuentes descubiertas conserva el esquema D6:
// cada fuente se serializa exactamente con kind/label/digest, y `discovered` es un
// valor más del enum, no un campo nuevo ni una rama especial.
func TestRunJSONAcceptsDiscoveredSourceByteCompatible(t *testing.T) {
	dir := t.TempDir()
	j := &Journal{
		dir: dir,
		info: RunInfo{
			Version: "test",
			Sources: []contract.SourceID{{
				Kind:   contract.SourceDiscovered,
				Label:  "https://***/list.m3u8",
				Digest: "abc123",
			}},
		},
	}
	if err := j.writeRunJSON(); err != nil {
		t.Fatalf("writeRunJSON: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatalf("leer run.json: %v", err)
	}
	var out struct {
		Sources []map[string]string `json:"sources"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("run.json ilegible: %v", err)
	}
	if len(out.Sources) != 1 {
		t.Fatalf("fuentes = %d, quiero 1", len(out.Sources))
	}
	src := out.Sources[0]
	if len(src) != 3 {
		t.Fatalf("la fuente tiene %d claves, quiero 3 (kind/label/digest): %v", len(src), src)
	}
	if src["kind"] != string(contract.SourceDiscovered) {
		t.Fatalf("kind = %q, quiero %q", src["kind"], contract.SourceDiscovered)
	}
	if src["label"] != "https://***/list.m3u8" || src["digest"] != "abc123" {
		t.Fatalf("label/digest alterados: %v", src)
	}
}

// TestRunJSONHasNoRightsKey fija que el journal no reinterpreta la responsabilidad
// legal: run.json no incluye la clave que el gate manual de derechos usaba.
func TestRunJSONHasNoRightsKey(t *testing.T) {
	dir := t.TempDir()
	j := &Journal{dir: dir, info: RunInfo{Version: "test"}}
	if err := j.writeRunJSON(); err != nil {
		t.Fatalf("writeRunJSON: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), `"rights"`) {
		t.Fatalf("run.json no debe incluir la clave de derechos: %s", data)
	}
}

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

func TestRunJSONRightsAreRedactedAndOptional(t *testing.T) {
	dir := t.TempDir()
	j := &Journal{
		dir: dir,
		info: RunInfo{
			Version: "test",
			Rights: []contract.RightsRecord{{
				State:    contract.RightsLicenseDeclared,
				Source:   "https://example.test/list.m3u?token=SECRET",
				License:  "CC-BY-4.0",
				Evidence: []string{"https://example.test/lic?token=SECRET2"},
				Date:     "2026-12-15",
				Scope:    "M3U",
			}},
		},
	}
	if err := j.writeRunJSON(); err != nil {
		t.Fatalf("writeRunJSON: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SECRET") {
		t.Fatalf("run.json filtra secretos: %s", data)
	}
	var out struct {
		Rights []contract.RightsRecord `json:"rights"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Rights) != 1 || out.Rights[0].State != contract.RightsLicenseDeclared {
		t.Fatalf("rights = %#v", out.Rights)
	}

	// Sin derechos no se emite la clave (compatibilidad con el esquema anterior).
	dir2 := t.TempDir()
	j2 := &Journal{dir: dir2, info: RunInfo{Version: "test"}}
	if err := j2.writeRunJSON(); err != nil {
		t.Fatal(err)
	}
	data2, err := os.ReadFile(filepath.Join(dir2, "run.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data2), `"rights"`) {
		t.Fatalf("run.json sin derechos no debe incluir la clave: %s", data2)
	}
}

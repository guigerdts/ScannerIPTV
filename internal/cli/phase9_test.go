package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/discovery"
)

// T9.1 / P-DEF08/P-DEF10: todas las formas de ayuda salen de una sola tabla,
// sin duplicados y con el mismo código de salida.
func TestHelpFormsAreCoherent(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}} {
		var out strings.Builder
		if code := Run(args, nil, &out); code != ExitOK {
			t.Fatalf("%v → %d", args, code)
		}
		text := out.String()
		if strings.Count(text, "iptvscan catalog project") != 0 {
			t.Fatalf("ayuda global incluye líneas de catalog: %s", text)
		}
		if !strings.Contains(text, "iptvscan catalog <init|import|project|prune|query|integrity>") {
			t.Fatalf("ayuda global sin índice de catalog: %s", text)
		}
	}
	var cat strings.Builder
	if code := Run([]string{"catalog", "--help"}, nil, &cat); code != ExitOK {
		t.Fatalf("catalog --help → %d", code)
	}
	if got := strings.Count(cat.String(), "iptvscan catalog project"); got != 1 {
		t.Fatalf("catalog project duplicado (%d): %s", got, cat.String())
	}
	if !strings.Contains(cat.String(), "iptvscan catalog prune") {
		t.Fatalf("catalog help sin prune: %s", cat.String())
	}
	for _, args := range [][]string{{"discover", "--help"}, {"catalog", "query", "--help"}} {
		var out strings.Builder
		if code := Run(args, nil, &out); code != ExitOK {
			t.Fatalf("%v → %d: %s", args, code, out.String())
		}
	}
}

// T9.2 / P-N10: la matriz única de códigos de salida es verificable.
func TestExitCodeMatrix(t *testing.T) {
	want := map[string]int{
		"published": ExitOK, "published_incomplete": ExitPublishedIncomplete,
		"no_artifact": ExitNoArtifact, "usage": ExitUsage, "cancelled": ExitCancelled,
	}
	for name, code := range want {
		if exitCodeMatrix[name] != code {
			t.Errorf("%s: matriz=%d, constante=%d", name, exitCodeMatrix[name], code)
		}
	}
	if len(want) != len(exitCodeMatrix) {
		t.Fatalf("matriz incompleta: %#v", exitCodeMatrix)
	}
}

// T9.1/N-08: frontier.Compact se invoca desde una operación productiva
// explícita y conserva la integridad del frontier tras compactar.
func TestFrontierCompactIsProductive(t *testing.T) {
	stateDir := t.TempDir()
	runID := "compact-run"
	dir := filepath.Join(stateDir, runID)
	rc := discovery.RunConfig{RunID: runID, Config: discovery.ConfigRelevant{MaxDepth: 1}}
	if err := discovery.WriteRunConfig(dir, rc); err != nil {
		t.Fatal(err)
	}
	f, err := discovery.OpenFrontier(discovery.FrontierOptions{
		Dir: dir, RunID: runID, ConfigDigest: rc.ConfigDigest,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Enqueue("https://example.test/lista.m3u", 0); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	var out, errOut strings.Builder
	code := runFrontierCompact([]string{"--run", runID, "--dir", stateDir}, &out, &errOut)
	if code != ExitOK {
		t.Fatalf("code=%d err=%s", code, errOut.String())
	}
	if !strings.Contains(out.String(), `"compacted":true`) {
		t.Fatalf("salida=%s", out.String())
	}
	again, err := discovery.OpenFrontier(discovery.FrontierOptions{
		Dir: dir, RunID: runID, ConfigDigest: rc.ConfigDigest,
	})
	if err != nil {
		t.Fatalf("frontier tras compactar: %v", err)
	}
	defer again.Close()
	if len(again.PendingIDs()) != 1 {
		t.Fatalf("tareas tras compactar=%v", again.PendingIDs())
	}
}

package journal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/contract"
)

// T6.2: el evento `export` solo existe tras commit confirmado y usa seq único.
func TestJournalExportEventAfterCommit(t *testing.T) {
	base := t.TempDir()
	j, err := New(base, RunInfo{Version: "test"}, false, &advanceClock{t: time.Now(), step: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := j.Export("abc", "https://example.test/a.ts?token=SECRETO", false); err == nil {
		t.Fatal("export sin commit aceptado")
	}
	v := contract.Verdict{Channel: contract.Channel{Seq: 7, URL: "https://example.test/a.ts"},
		State: contract.StateFunctional, Level: contract.LevelAdvance}
	if err := j.Verdict(v); err != nil {
		t.Fatal(err)
	}
	if err := j.Export("abc", "https://example.test/a.ts?token=SECRETO", true); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(2); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(j.Dir(), "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "SECRETO") {
		t.Fatalf("export filtró secreto: %s", data)
	}
	seqs := map[uint64]string{}
	types := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var ev struct {
			Seq  uint64 `json:"seq"`
			Type string `json:"type"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		if _, dup := seqs[ev.Seq]; dup {
			t.Fatalf("seq duplicado %d", ev.Seq)
		}
		seqs[ev.Seq] = ev.Type
		types[ev.Type] = true
	}
	if !types["validation"] || !types["export"] {
		t.Fatalf("tipos = %#v", types)
	}
	for seq, typ := range seqs {
		if (typ == "validation" && seq != 1) || (typ == "export" && seq != 2) {
			t.Fatalf("secuencias = %#v", seqs)
		}
	}
}

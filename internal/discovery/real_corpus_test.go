package discovery

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type realCorpusRow struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	Snippet       string `json:"snippet"`
	Category      string `json:"category"`
	ExpectedState string `json:"expected_state"`
	Provider      string `json:"provider"`
}

// T2.3: corpus de resultados REALES etiquetados, separado del corpus sintético.
// No exige accuracy perfecta: documenta aciertos y errores observados.
func TestRelevanceRealCorpusMetrics(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "relevance_real_corpus.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []realCorpusRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var row realCorpusRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatalf("corpus real: %v", err)
		}
		rows = append(rows, row)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 50 {
		t.Fatalf("corpus real insuficiente: %d", len(rows))
	}
	providers := map[string]bool{}
	categories := map[string]bool{}
	tp, fp, fn, tn, uncertain := 0, 0, 0, 0, 0
	byProvider := map[string][2]int{}
	for _, row := range rows {
		providers[row.Provider] = true
		categories[row.Category] = true
		got := ClassifyCandidate(Candidate{URL: row.URL, Title: row.Title, Snippet: row.Snippet})
		if got.State == RelevanceUncertain {
			uncertain++
		}
		hit := got.State == row.ExpectedState
		if hit {
			if got.State == RelevanceAccepted {
				tp++
			} else {
				tn++
			}
		} else if got.State == RelevanceAccepted {
			fp++
		} else {
			fn++
		}
		stats := byProvider[row.Provider]
		if hit {
			stats[0]++
		} else {
			stats[1]++
		}
		byProvider[row.Provider] = stats
	}
	if len(providers) < 3 {
		t.Fatalf("sin diversidad de proveedores: %d", len(providers))
	}
	correct := tp + tn
	total := len(rows)
	t.Logf("corpus real: filas=%d proveedores=%d categorías=%d accuracy=%.3f precision(accepted)=%.3f recall(accepted)=%.3f tp=%d fp=%d fn=%d tn=%d uncertain=%d",
		total, len(providers), len(categories), float64(correct)/float64(total),
		float64(tp)/float64(tp+fp), float64(tp)/float64(tp+fn), tp, fp, fn, tn, uncertain)
	for p, s := range byProvider {
		t.Logf("  %s: aciertos=%d errores=%d", p, s[0], s[1])
	}
	if fp+fn == 0 && tp+tn == 0 {
		t.Fatal("métricas no calculadas")
	}
}

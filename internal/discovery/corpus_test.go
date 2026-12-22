package discovery

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

type corpusRow struct {
	URL           string `json:"url"`
	Title         string `json:"title"`
	Snippet       string `json:"snippet"`
	Category      string `json:"category"`
	ExpectedState string `json:"expected_state"`
}

// T2.3: corpus etiquetado de 60 referencias en ocho categorías. Las métricas
// se calculan sobre las decisiones reales de ClassifyCandidate, no sobre casos
// elegidos a mano. La relevancia no equivale a disponibilidad multimedia (L5).
func TestRelevanceCorpusMetrics(t *testing.T) {
	f, err := os.Open(filepath.Join("testdata", "relevance_corpus.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []corpusRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var row corpusRow
		if err := json.Unmarshal(sc.Bytes(), &row); err != nil {
			t.Fatalf("corpus: %v", err)
		}
		rows = append(rows, row)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(rows) < 50 {
		t.Fatalf("corpus insuficiente: %d filas", len(rows))
	}
	categories := map[string]bool{}
	tp, fp, fn, tn, correct := 0, 0, 0, 0, 0
	for _, row := range rows {
		categories[row.Category] = true
		got := ClassifyCandidate(Candidate{URL: row.URL, Title: row.Title, Snippet: row.Snippet})
		if len(got.Reasons) == 0 {
			t.Errorf("%s sin razones: %#v", row.URL, got)
		}
		if got.State == row.ExpectedState {
			correct++
			if got.State == RelevanceAccepted {
				tp++
			} else {
				tn++
			}
			continue
		}
		if got.State == RelevanceAccepted {
			fp++
		} else {
			fn++
		}
	}
	if len(categories) < 8 {
		t.Fatalf("categorías insuficientes: %d", len(categories))
	}
	accuracy := float64(correct) / float64(len(rows))
	precision := float64(tp) / float64(tp+fp)
	recall := float64(tp) / float64(tp+fn)
	t.Logf("corpus=%d categorías=%d accuracy=%.3f precision(accepted)=%.3f recall(accepted)=%.3f tp=%d fp=%d fn=%d tn=%d",
		len(rows), len(categories), accuracy, precision, recall, tp, fp, fn, tn)
	if accuracy < 0.90 {
		t.Fatalf("accuracy %.3f por debajo de 0.90", accuracy)
	}
	if precision < 0.85 {
		t.Fatalf("precision %.3f por debajo de 0.85", precision)
	}
}

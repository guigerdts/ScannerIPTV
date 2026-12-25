package discovery

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"scanneriptv/internal/atomicfile"
)

// RunCounters es el estado acotado que debe sobrevivir a la reanudación.
// Solo guarda huellas y agregados: nunca URLs completas (D6).
type RunCounters struct {
	Version        int            `json:"version"`
	SeenCand       []string       `json:"seen_cand"`
	Settled        []string       `json:"settled"`
	SeenDocs       int            `json:"seen_docs"`
	Channels       int            `json:"channels"`
	Repositories   int            `json:"repositories"`
	PerProvider    map[string]int `json:"per_provider,omitempty"`
	PerHost        map[string]int `json:"per_host,omitempty"`
	LimitDetail    map[string]int `json:"limit_detail,omitempty"`
	LimitOverflow  map[string]int `json:"limit_overflow,omitempty"`
	Sources        []SourceReport `json:"sources,omitempty"`
	IndexExtracted int            `json:"index_extracted,omitempty"`
	// IndexSeen guarda las huellas de índices cuya extracción ya se
	// incorporó al informe, para no contarla dos veces al reanudar.
	IndexSeen []string `json:"index_seen,omitempty"`
}

const runCountersVersion = 1

func countersPath(runDir string) string { return filepath.Join(runDir, "run-counters.json") }

func loadRunCounters(runDir string) (*RunCounters, error) {
	data, err := os.ReadFile(countersPath(runDir))
	if os.IsNotExist(err) {
		return &RunCounters{Version: runCountersVersion}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("descubrimiento: leer contadores: %w", err)
	}
	var c RunCounters
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("descubrimiento: contadores ilegibles: %w", err)
	}
	if c.Version != runCountersVersion {
		return nil, fmt.Errorf("descubrimiento: versión de contadores %d no soportada", c.Version)
	}
	return &c, nil
}

func (s *runState) saveRunCounters() error {
	c := RunCounters{Version: runCountersVersion, SeenDocs: s.seenDoc, Channels: s.channels,
		Repositories: s.repos, PerProvider: map[string]int{}, PerHost: map[string]int{},
		LimitDetail: map[string]int{}, LimitOverflow: map[string]int{}}
	for k := range s.seenCand {
		c.SeenCand = append(c.SeenCand, k)
	}
	for k := range s.settled {
		c.Settled = append(c.Settled, k)
	}
	sort.Strings(c.SeenCand)
	sort.Strings(c.Settled)
	for k, v := range s.perProv {
		c.PerProvider[string(k)] = v
	}
	for k, v := range s.perHost {
		c.PerHost[k] = v
	}
	for k, v := range s.limitDetail {
		c.LimitDetail[string(k)] = v
	}
	for k, v := range s.limitOverflow {
		c.LimitOverflow[string(k)] = v
	}
	c.Sources = append(c.Sources, s.rep.Sources...)
	c.IndexExtracted = s.indexExtracted
	for fp := range s.indexSeen {
		c.IndexSeen = append(c.IndexSeen, fp)
	}
	sort.Strings(c.IndexSeen)
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Publish(countersPath(s.runDir), func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}, func(b []byte) error {
		var check RunCounters
		return json.Unmarshal(b, &check)
	})
}

func (s *runState) restoreCounters(c *RunCounters) {
	if c == nil {
		return
	}
	s.seenCand = map[string]struct{}{}
	for _, fp := range c.SeenCand {
		s.seenCand[fp] = struct{}{}
	}
	s.settled = map[string]struct{}{}
	for _, fp := range c.Settled {
		s.settled[fp] = struct{}{}
	}
	s.seenDoc = c.SeenDocs
	s.channels = c.Channels
	s.repos = c.Repositories
	for k, v := range c.PerProvider {
		s.perProv[ProviderID(k)] = v
	}
	for k, v := range c.PerHost {
		s.perHost[k] = v
	}
	for k, v := range c.LimitDetail {
		s.limitDetail[Reason(k)] = v
	}
	for k, v := range c.LimitOverflow {
		s.limitOverflow[Reason(k)] = v
	}
	s.rep.Sources = append(s.rep.Sources, c.Sources...)
	s.indexExtracted = c.IndexExtracted
	for _, fp := range c.IndexSeen {
		s.indexSeen[fp] = struct{}{}
	}
}

// archivePriorReport conserva el informe anterior antes de que la reanudación
// escriba uno nuevo: ningún reporte histórico se sobrescribe.
func archivePriorReport(runDir string) error {
	path := filepath.Join(runDir, "report.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	n := 1
	for {
		name := filepath.Join(runDir, "report-prev-"+strconv.Itoa(n)+".json")
		if _, err := os.Stat(name); os.IsNotExist(err) {
			return atomicfile.Publish(name, func(w io.Writer) error {
				_, err := w.Write([]byte(strings.TrimSpace(string(data)) + "\n"))
				return err
			}, func(b []byte) error {
				var check RunReport
				return json.Unmarshal(b, &check)
			})
		}
		n++
	}
}

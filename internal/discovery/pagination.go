package discovery

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"scanneriptv/internal/atomicfile"
)

// PageProgress es el estado persistido de la paginación de una consulta. La
// reanudación continúa desde NextPage/NextCursor y nunca repite una página
// declarada terminal.
type PageProgress struct {
	Provider   string `json:"provider"`
	QueryID    string `json:"query_id"`
	NextPage   int    `json:"next_page"`
	NextCursor string `json:"next_cursor,omitempty"`
	Pages      int    `json:"pages"`
	StopReason string `json:"stop_reason,omitempty"`
	// Cached conserva si la consulta reutilizó una extracción ya contabilizada,
	// para que la reanudación no la vuelva a contar como efectiva.
	Cached bool `json:"cached,omitempty"`
}

func (p PageProgress) terminal() bool {
	switch p.StopReason {
	case "exhausted", "quota_exhausted", "cursor_repeat", "robots.disallowed":
		return true
	}
	return false
}

func paginationKey(provider ProviderID, query QueryID) string {
	return string(provider) + "\x00" + string(query)
}

func cursorKey(provider ProviderID, query QueryID, page Page) string {
	return string(provider) + "\x00" + string(query) + "\x00" +
		strconv.Itoa(page.Number) + "\x00" + page.Cursor
}

func loadPagination(runDir string) (map[string]PageProgress, error) {
	path := filepath.Join(runDir, "pagination.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]PageProgress{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("descubrimiento: leer paginación: %w", err)
	}
	out := map[string]PageProgress{}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("descubrimiento: paginación ilegible: %w", err)
	}
	return out, nil
}

func (s *runState) savePagination() error {
	path := filepath.Join(s.runDir, "pagination.json")
	data, err := json.MarshalIndent(s.pagination, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Publish(path, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}, func(b []byte) error {
		var check map[string]PageProgress
		return json.Unmarshal(b, &check)
	})
}

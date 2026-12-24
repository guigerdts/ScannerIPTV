package e2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/cli"
)

// Defecto B / extremo a extremo: un índice M3U descubierto autónomamente por
// iptvindex conserva metadatos y procedencia, valida L0–L5 y exporta el canal
// funcional a M3U con sus atributos.
func TestIndexChannelValidatesAndExports(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg ausente")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe ausente")
	}
	segDir := t.TempDir()
	cmd := exec.Command("ffmpeg", "-v", "error",
		"-f", "lavfi", "-i", "testsrc=size=64x64:rate=10:duration=6",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=6",
		"-c:v", "mpeg2video", "-c:a", "mp2",
		"-f", "segment", "-segment_time", "2", "-segment_format", "mpegts",
		filepath.Join(segDir, "seg%d.ts"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("no se pudieron generar segmentos: %v %s", err, out)
	}
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Path == "/index.m3u" {
			w.Header().Set("Content-Type", "audio/x-mpegurl")
			fmt.Fprintf(w, "#EXTM3U\n"+
				"#EXTINF:-1 tvg-id=\"vivo-1\" tvg-name=\"Vivo Uno\" tvg-logo=\"https://img.test/vivo.png\" group-title=\"Prueba\",Vivo Uno\n%s/live/index.m3u8\n"+
				"#EXTINF:-1 tvg-id=\"caido-1\",Canal Caido\nhttp://127.0.0.1:1/unreachable.m3u8\n", srv.URL)
			return
		}
		if r.URL.Path == "/live/index.m3u8" {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			_, _ = w.Write([]byte("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:0\n" +
				"#EXTINF:2.0,\nseg0.ts\n#EXTINF:2.0,\nseg1.ts\n#EXTINF:2.0,\nseg2.ts\n#EXT-X-ENDLIST\n"))
			return
		}
		if strings.HasPrefix(r.URL.Path, "/live/seg") {
			w.Header().Set("Content-Type", "video/mp2t")
			http.ServeFile(w, r, filepath.Join(segDir, strings.TrimPrefix(r.URL.Path, "/live/")))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "cfg.json")
	cfg := fmt.Sprintf(`{
		"transport": {"allow_loopback": true},
		"discovery": {
			"providers": ["webindex"], "seeds": ["iptv"],
			"web_indexes": [%q], "state_dir": %q,
			"max_candidates": 10, "max_pages": 1, "max_depth": 0,
			"max_documents": 1, "max_channels": 10, "concurrency": 2,
			"request_timeout": "10s", "run_timeout": "2m"
		},
		"storage": {"path": %q},
		"journal": {"dir": %q, "keep_runs": 1, "state": false},
		"export": {"output": %q}
	}`, srv.URL+"/index.m3u", filepath.ToSlash(filepath.Join(dir, "state")),
		filepath.ToSlash(filepath.Join(dir, "catalog.sqlite")),
		filepath.ToSlash(filepath.Join(dir, "runs")),
		filepath.ToSlash(filepath.Join(dir, "ListaIPTV.m3u")))
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	var stderr strings.Builder
	code := cli.Run([]string{"discover", "--config", cfgPath, "--out", filepath.Join(dir, "report.json")}, nil, &stderr)
	if code != 0 {
		data, _ := os.ReadFile(filepath.Join(dir, "report.json"))
		t.Fatalf("exit=%d stderr=%s\nreport=%s", code, stderr.String(), string(data)[:min(2000, len(data))])
	}
	m3u, err := os.ReadFile(filepath.Join(dir, "ListaIPTV.m3u"))
	if err != nil {
		t.Fatalf("M3U no exportado: %v", err)
	}
	text := string(m3u)
	for _, want := range []string{`tvg-id="vivo-1"`, `tvg-name="Vivo Uno"`, `tvg-logo="https://img.test/vivo.png"`, `group-title="Prueba"`, srv.URL + "/live/index.m3u8"} {
		if !strings.Contains(text, want) {
			t.Fatalf("M3U sin %q: %s", want, text)
		}
	}
	if !strings.Contains(stderr.String(), "functional") {
		t.Fatalf("sin veredicto funcional en stderr: %s", stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(dir, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep struct {
		Sources []struct {
			URL      string `json:"url"`
			Kind     string `json:"kind"`
			Channels int    `json:"channels"`
		} `json:"sources"`
		Totals struct {
			Sources           int `json:"sources"`
			Channels          int `json:"channels"`
			ChannelsExtracted int `json:"channels_extracted"`
		} `json:"totals"`
		Summary struct {
			Validation struct {
				StateCounts map[string]int `json:"state_counts"`
			} `json:"validation"`
		} `json:"summary"`
		Metrics struct {
			QueriesExecuted   int `json:"queries_executed"`
			PhysicalDownloads int `json:"physical_downloads"`
			DocumentsHandled  int `json:"processed_documents"`
			UniqueSources     int `json:"unique_sources"`
			ExtractedChannels int `json:"extracted_channels"`
			UniqueChannels    int `json:"unique_channels"`
			ValidatedChannels int `json:"validated_channels"`
			ExportedChannels  int `json:"exported_channels"`
		} `json:"metrics"`
	}
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Sources) != 1 || rep.Sources[0].Kind != "playlist_m3u" || rep.Sources[0].Channels != 2 {
		t.Fatalf("fuentes del índice=%#v, quiero 1 fuente playlist_m3u con 2 canales", rep.Sources)
	}
	if rep.Totals.Sources != 1 || rep.Totals.Channels != 2 || rep.Totals.ChannelsExtracted != 2 {
		t.Fatalf("totales=%#v, quiero sources=1 channels=2 channels_extracted=2", rep.Totals)
	}
	if rep.Summary.Validation.StateCounts["functional"] != 1 {
		t.Fatalf("conteo funcional=%#v, quiero 1", rep.Summary.Validation.StateCounts)
	}
	if rep.Metrics.QueriesExecuted != 1 || rep.Metrics.PhysicalDownloads != 1 ||
		rep.Metrics.DocumentsHandled != 1 || rep.Metrics.UniqueSources != 1 ||
		rep.Metrics.ExtractedChannels != 2 || rep.Metrics.UniqueChannels != 2 ||
		rep.Metrics.ValidatedChannels != 2 || rep.Metrics.ExportedChannels != 1 {
		t.Fatalf("métricas=%#v, quiero 1 consulta/1 descarga/1 documento/1 fuente/2 extraídos/2 únicos/2 validados/1 exportado", rep.Metrics)
	}
	// El resumen de CLI no contradice al report.json ni al M3U exportado.
	for _, want := range []string{"1 fuentes, 2 canales (2 extraídos)", "validación: 2 canales, 1 exportables"} {
		if !strings.Contains(stderr.String(), want) {
			t.Fatalf("stderr sin %q: %s", want, stderr.String())
		}
	}
	// La fuente del índice existe como nodo SubjectSource en la procedencia.
	matches, err := filepath.Glob(filepath.Join(dir, "state", "*", "provenance.jsonl"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("procedencia no encontrada: %v %v", matches, err)
	}
	prov, err := os.ReadFile(matches[0])
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(prov), `"subject_kind":"source"`) || !strings.Contains(string(prov), `"origin":"index_m3u"`) {
		t.Fatalf("SubjectSource del índice ausente en procedencia: %s", string(prov)[:min(2000, len(prov))])
	}
}

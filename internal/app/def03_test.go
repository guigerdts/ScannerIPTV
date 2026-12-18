package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/adapters/hls"
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/classify"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
)

// def03TS construye un TS pequeño con dos PTS distintos que abarcan 1 s y lo
// rellena con paquetes nulos para superar validate.direct_min_sample_bytes.
// Sirve para dar L5 real sin ffprobe en las pruebas de arranque lento.
func def03TS() []byte {
	var b bytes.Buffer
	b.Write(tsPTS(0x100, 0))
	b.Write(tsPTS(0x100, 90000))
	null := make([]byte, 188)
	null[0] = 0x47
	null[1], null[2], null[3] = 0x1f, 0xff, 0x10
	for b.Len() < 4096 {
		b.Write(null)
	}
	return b.Bytes()
}

func def03LocalFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "canal.ts")
	if err := os.WriteFile(path, def03TS(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func def03Cfg(threshold time.Duration) config.Config {
	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	cfg.Retry.Base = config.Duration(time.Millisecond)
	cfg.Retry.Cap = config.Duration(time.Millisecond)
	cfg.Validation.SlowStartThreshold = config.Duration(threshold)
	return cfg
}

// metricProber sustituye a ffprobe con un resultado tipado configurable. Sigue
// recibiendo siempre una ruta local: registra cada archivo para verificar la
// barrera SSRF.
type metricProber struct {
	res   contract.ProbeResult
	err   error
	files []string
}

func (p *metricProber) Kind() contract.Kind { return contract.KindDirectStream }

func (p *metricProber) Probe(_ context.Context, req contract.ProbeRequest, _ contract.Budget) (contract.ProbeResult, error) {
	p.files = append(p.files, req.File)
	if p.err != nil {
		return contract.ProbeResult{}, p.err
	}
	res := p.res
	if res.Level == contract.LevelNone {
		res.Level = contract.LevelProbe
	}
	if len(res.Tracks) == 0 {
		res.Tracks = []contract.Track{{Type: "video", Codec: "h264"}}
	}
	return res, nil
}

func def03Prober(tracks ...contract.ProbeTrackDecode) *metricProber {
	res := contract.ProbeResult{Level: contract.LevelProbe, DecodeMetricAvailable: true, TrackDecode: tracks}
	for _, tr := range tracks {
		res.Tracks = append(res.Tracks, contract.Track{Type: tr.Type, Codec: "x"})
	}
	return &metricProber{res: res}
}

func def03HighProber() *metricProber {
	return def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 20, Frames: 20, Errors: 2})
}

func def03Validate(cfg config.Config, fetch contract.Fetcher, url string, p contract.Prober) contract.Verdict {
	v := newValidator(cfg, fetch)
	v.prober = p
	return v.validate(context.Background(), contract.Channel{URL: url}, func() {})
}

func def03ExpectHighBlock(t *testing.T, v contract.Verdict) {
	t.Helper()
	if v.State != contract.StateIndeterminate {
		t.Fatalf("estado=%s, se esperaba indeterminate; ev=%+v warns=%+v err=%+v", v.State, v.Evidence, v.Warnings, v.Err)
	}
	if !hasEvidenceCode(v.Evidence, "probe.decode_errors_high") {
		t.Fatalf("faltó probe.decode_errors_high: %+v", v.Evidence)
	}
	if hasEvidenceCode(v.Evidence, "probe.ok") {
		t.Fatalf("ratio alto no debe conceder probe.ok: %+v", v.Evidence)
	}
	if classify.HasLevel(v.Evidence, contract.LevelAdvance, true) {
		t.Fatalf("ratio alto no debe alcanzar L5: %+v", v.Evidence)
	}
	if v.Err != nil {
		t.Fatalf("ratio alto no es format_error: %+v", v.Err)
	}
	if hasWarning(v.Warnings, contract.PlayDecodeErrorsLow) {
		t.Fatalf("ratio alto no emite play.decode_errors_low: %+v", v.Warnings)
	}
}

func def03HLS() (string, string, mapFetcher) {
	const base = "https://hls.example/"
	masterURL, mediaURL := base+"master.m3u8", base+"media.m3u8"
	seg0, seg1 := base+"seg0.ts", base+"seg1.ts"
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nmedia.m3u8\n"
	media := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"
	return masterURL, mediaURL, mapFetcher{
		masterURL: []byte(master),
		mediaURL:  []byte(media),
		seg0:      tsBody(0, 45000),
		seg1:      tsBody(90000, 135000),
	}
}

func def03DASH() (string, mapFetcher) {
	const base = "https://dash.example/"
	manifestURL := base + "manifest.mpd"
	manifest := fmt.Sprintf(`<?xml version="1.0"?>
<MPD><Period><AdaptationSet mimeType="video/mp4"><Representation id="v" bandwidth="%d">
<SegmentTemplate timescale="1000" initialization="init.m4s" media="seg-$Number$.m4s" startNumber="1">
<SegmentTimeline><S t="0" d="2000" r="1"/></SegmentTimeline>
</SegmentTemplate></Representation></AdaptationSet></Period></MPD>`, 400000)
	return manifestURL, mapFetcher{
		manifestURL:        []byte(manifest),
		base + "init.m4s":  appFMP4Init(),
		base + "seg-1.m4s": appFMP4Segment(0),
		base + "seg-2.m4s": appFMP4Segment(180000),
	}
}

// CA-10 / S3: el TTFB se mide solo en el intento exitoso que entrega el primer
// byte del cuerpo, y solo se convierte en advertencia si el canal alcanza L5.
func TestPlaySlowStart(t *testing.T) {
	const threshold = time.Second
	body := def03TS()

	t.Run("bajo umbral", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		cfg := def03Cfg(threshold)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, srv.URL+"/v.ts", def03Prober())
		if ver.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("no debía emitirse play.slow_start: %+v", ver.Warnings)
		}
		if !classify.HasLevel(ver.Evidence, contract.LevelAdvance, true) {
			t.Fatalf("el canal debía alcanzar L5: %+v", ver.Evidence)
		}
	})

	t.Run("sobre umbral con L5", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "video/mp2t")
			time.Sleep(1500 * time.Millisecond)
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		cfg := def03Cfg(threshold)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, srv.URL+"/v.ts", def03Prober())
		if ver.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if got := countWarnings(ver.Warnings, contract.PlaySlowStart); got != 1 {
			t.Fatalf("play.slow_start=%d, se esperaba 1: %+v", got, ver.Warnings)
		}
		for _, w := range ver.Warnings {
			if w.Code == contract.PlaySlowStart && (w.Class != contract.WarningPlayback || w.Level != contract.LevelHTTP) {
				t.Fatalf("advertencia mal clasificada: %+v", w)
			}
		}
		if !classify.HasLevel(ver.Evidence, contract.LevelAdvance, true) {
			t.Fatalf("play.slow_start exige L5: %+v", ver.Evidence)
		}
	})

	t.Run("timeout antes del primer byte", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(250 * time.Millisecond)
			_, _ = io.WriteString(w, "tarde")
		}))
		defer srv.Close()
		cfg := def03Cfg(10 * time.Millisecond)
		cfg.Transport.ReadTimeout = config.Duration(60 * time.Millisecond)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, srv.URL+"/v.ts", def03Prober())
		if ver.State != contract.StateNetworkError {
			t.Fatalf("estado=%s, se esperaba network_error; err=%+v ev=%+v", ver.State, ver.Err, ver.Evidence)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("un timeout nunca se convierte en advertencia: %+v", ver.Warnings)
		}
	})

	t.Run("error de red", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		url := srv.URL + "/v.ts"
		srv.Close()
		cfg := def03Cfg(threshold)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, url, def03Prober())
		if ver.State != contract.StateNetworkError {
			t.Fatalf("estado=%s, se esperaba network_error; err=%+v", ver.State, ver.Err)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("un error de red nunca se convierte en advertencia: %+v", ver.Warnings)
		}
	})

	t.Run("archivo local no observa TTFB", func(t *testing.T) {
		path := def03LocalFile(t)
		cfg := def03Cfg(10 * time.Millisecond)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, path, def03Prober())
		if ver.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v", ver.State, ver.Evidence)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("un archivo local no tiene TTFB: %+v", ver.Warnings)
		}
	})

	t.Run("prefetch no observa TTFB", func(t *testing.T) {
		cfg := def03Cfg(threshold)
		v := newValidator(cfg, prefetchedFetcher{data: body})
		_, _, _, _, firstByte, cerr := v.getSniff(context.Background(), "prefetch://local",
			&contract.Channel{URL: "prefetch://local"}, sniffBytes)
		if cerr != nil {
			t.Fatalf("getSniff: %v", cerr)
		}
		if firstByte != 0 {
			t.Fatalf("FirstByte=%s, se esperaba 0", firstByte)
		}
	})

	t.Run("intento fallido y backoff no cuentan", func(t *testing.T) {
		var calls int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if atomic.AddInt32(&calls, 1) == 1 {
				time.Sleep(1500 * time.Millisecond)
				http.Error(w, "retryable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "video/mp2t")
			_, _ = w.Write(body)
		}))
		defer srv.Close()
		cfg := def03Cfg(threshold)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, srv.URL+"/v.ts", def03Prober())
		if ver.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("el retardo del intento fallido no debe atribuirse al servidor: %+v", ver.Warnings)
		}
	})

	t.Run("relectura del manifiesto no actualiza TTFB", func(t *testing.T) {
		var manifestCalls int32
		manifest := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#" +
			strings.Repeat("p", 200) + "\n#EXT-X-ENDLIST\n"
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/m.m3u8":
				if atomic.AddInt32(&manifestCalls, 1) > 1 {
					time.Sleep(1500 * time.Millisecond)
				}
				w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
				_, _ = io.WriteString(w, manifest)
			case "/seg0.ts":
				_, _ = w.Write(tsBody(0, 45000))
			case "/seg1.ts":
				_, _ = w.Write(tsBody(90000, 135000))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()
		cfg := def03Cfg(threshold)
		cfg.Limits.SniffBytes = 128
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, srv.URL+"/m.m3u8", def03Prober())
		if atomic.LoadInt32(&manifestCalls) < 2 {
			t.Fatal("el manifiesto truncado por el sniff debía releerse completo")
		}
		if ver.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlaySlowStart) {
			t.Fatalf("la relectura no debe actualizar el TTFB: %+v", ver.Warnings)
		}
	})
}

// D2 / CA-03 / CA-04 / CA-06: la métrica es por pista, con umbral por pista y
// precedencia alto > insuficiente con déficits > bajo > sin advertencia.
func TestPlayDecodeErrorsLow(t *testing.T) {
	const base = "https://hls.example/"

	t.Run("ratio bajo con L5", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 37, Frames: 37, Errors: 1})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if got := countWarnings(ver.Warnings, contract.PlayDecodeErrorsLow); got != 1 {
			t.Fatalf("play.decode_errors_low=%d, se esperaba 1: %+v", got, ver.Warnings)
		}
		if !hasEvidenceCode(ver.Evidence, "probe.ok") || !classify.HasLevel(ver.Evidence, contract.LevelAdvance, true) {
			t.Fatalf("L4 y L5 debían concederse: %+v", ver.Evidence)
		}
		for _, w := range ver.Warnings {
			if w.Code == contract.PlayDecodeErrorsLow && (w.Class != contract.WarningPlayback || w.Level != contract.LevelProbe) {
				t.Fatalf("advertencia mal clasificada: %+v", w)
			}
		}
	})

	t.Run("ratio bajo sin L5", func(t *testing.T) {
		url := base + "m.m3u8"
		seg0, seg1 := base+"seg0.ts", base+"seg1.ts"
		// Dos segmentos accesibles sostienen L4, pero sin timestamps no hay L5.
		fetch := mapFetcher{
			url:  []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"),
			seg0: []byte("sin timestamps suficientes"),
			seg1: []byte("sin timestamps suficientes"),
		}
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 37, Frames: 37, Errors: 1})
		ver := def03Validate(def03Cfg(5*time.Second), fetch, url, p)
		if ver.State != contract.StateIndeterminate {
			t.Fatalf("estado=%s, se esperaba indeterminate; ev=%+v", ver.State, ver.Evidence)
		}
		// N1: la métrica se calculó en L4 (probe.ok + ratio bajo), pero sin L5
		// la advertencia no debe filtrarse a Verdict.Warnings ni al journal.
		if hasWarning(ver.Warnings, contract.PlayDecodeErrorsLow) {
			t.Fatalf("un indeterminate no debe emitir play.decode_errors_low: %+v", ver.Warnings)
		}
		if len(ver.Warnings) != 0 {
			t.Fatalf("advertencias residuales sin L5: %+v", ver.Warnings)
		}
		if classify.HasLevel(ver.Evidence, contract.LevelAdvance, true) {
			t.Fatalf("sin dos segmentos no hay L5: %+v", ver.Evidence)
		}
	})

	t.Run("muestra corta sin errores no contamina", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 5, Frames: 5, Errors: 0})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlayDecodeErrorsLow) {
			t.Fatalf("U<min y E=0 no debe emitir advertencia: %+v", ver.Warnings)
		}
	})

	t.Run("muestra corta con errores bloquea L4", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 5, Frames: 5, Errors: 1})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateIndeterminate {
			t.Fatalf("estado=%s, se esperaba indeterminate; ev=%+v", ver.State, ver.Evidence)
		}
		if !hasEvidenceCode(ver.Evidence, "probe.decode_sample_insufficient") {
			t.Fatalf("faltó probe.decode_sample_insufficient: %+v", ver.Evidence)
		}
		if hasEvidenceCode(ver.Evidence, "probe.ok") || hasWarning(ver.Warnings, contract.PlayDecodeErrorsLow) {
			t.Fatalf("muestra insuficiente no concede L4 ni advertencia baja: %+v %+v", ver.Evidence, ver.Warnings)
		}
	})

	t.Run("un solo error con U=10 es alto", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 10, Frames: 10, Errors: 1})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		def03ExpectHighBlock(t, ver)
	})

	t.Run("un solo error con U=20 es bajo", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 20, Frames: 20, Errors: 1})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFunctionalWithWarnings || countWarnings(ver.Warnings, contract.PlayDecodeErrorsLow) != 1 {
			t.Fatalf("ratio=0.05 debe ser bajo: estado=%s ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
	})

	t.Run("pista limpia no oculta la baja", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 20, Frames: 20, Errors: 0},
			contract.ProbeTrackDecode{StreamIndex: 1, Type: "audio", Units: 20, Frames: 20, Errors: 1},
		)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if got := countWarnings(ver.Warnings, contract.PlayDecodeErrorsLow); got != 1 {
			t.Fatalf("play.decode_errors_low=%d, se esperaba 1: %+v", got, ver.Warnings)
		}
	})

	t.Run("aislamiento audio limpio y video alto", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "audio", Units: 1000, Frames: 1000, Errors: 0},
			contract.ProbeTrackDecode{StreamIndex: 1, Type: "video", Units: 20, Frames: 20, Errors: 2},
		)
		def03ExpectHighBlock(t, def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p))
	})

	t.Run("aislamiento video limpio y audio alto", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 1000, Frames: 1000, Errors: 0},
			contract.ProbeTrackDecode{StreamIndex: 1, Type: "audio", Units: 20, Frames: 20, Errors: 2},
		)
		def03ExpectHighBlock(t, def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p))
	})

	t.Run("alto prevalece sobre bajo", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "audio", Units: 20, Frames: 20, Errors: 1},
			contract.ProbeTrackDecode{StreamIndex: 1, Type: "video", Units: 20, Frames: 20, Errors: 2},
		)
		def03ExpectHighBlock(t, def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p))
	})

	// CA-02 a nivel app: el truncamiento de stdout es límite de recursos, no
	// formato inválido ni advertencia de reproducción.
	t.Run("stdout truncado", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := &metricProber{res: contract.ProbeResult{Level: contract.LevelProbe, OutputTruncated: true,
			Tracks: []contract.Track{{Type: "video", Codec: "h264"}}}}
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateIndeterminate || !hasEvidenceCode(ver.Evidence, "probe.output_truncated") {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if ver.Err != nil || classify.HasLevel(ver.Evidence, contract.LevelAdvance, true) || len(ver.Warnings) != 0 {
			t.Fatalf("truncamiento: err=%+v warns=%+v ev=%+v", ver.Err, ver.Warnings, ver.Evidence)
		}
	})

	// CA-07 / D5: sin estructura de métrica no se infiere E=0 ni se bloquea L4.
	t.Run("metrica no disponible", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := &metricProber{res: contract.ProbeResult{Level: contract.LevelProbe,
			Tracks: []contract.Track{{Type: "video", Codec: "h264"}}}}
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFunctional || !hasEvidenceCode(ver.Evidence, "probe.decode_metric_unavailable") {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if hasWarning(ver.Warnings, contract.PlayDecodeErrorsLow) {
			t.Fatalf("no se inventa la advertencia baja: %+v", ver.Warnings)
		}
	})
}

// D7 / CA-09: una pista A/V presente en `streams` sin frames observados recibe
// un código independiente, nunca `play.track_missing` ni la advertencia baja.
func TestPlayTrackUnobserved(t *testing.T) {
	const base = "https://hls.example/"
	cleanVideo := contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 37, Frames: 37, Errors: 0}
	deadAudio := contract.ProbeTrackDecode{StreamIndex: 1, Type: "audio", Units: 0, Frames: 0, Errors: 0}

	t.Run("directo con L5", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(cleanVideo, deadAudio)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v", ver.State, ver.Evidence, ver.Warnings)
		}
		if got := countWarnings(ver.Warnings, contract.PlayTrackUnobserved); got != 1 {
			t.Fatalf("play.track_unobserved=%d, se esperaba 1: %+v", got, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlayDecodeErrorsLow) || hasWarning(ver.Warnings, contract.PlayTrackMissing) {
			t.Fatalf("no se reutilizan otros códigos: %+v", ver.Warnings)
		}
		for _, w := range ver.Warnings {
			if w.Code == contract.PlayTrackUnobserved && (w.Class != contract.WarningPlayback || w.Level != contract.LevelProbe) {
				t.Fatalf("advertencia mal clasificada: %+v", w)
			}
		}
	})

	t.Run("sin L5", func(t *testing.T) {
		url := base + "m.m3u8"
		seg0, seg1 := base+"seg0.ts", base+"seg1.ts"
		fetch := mapFetcher{
			url:  []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"),
			seg0: []byte("sin timestamps suficientes"),
			seg1: []byte("sin timestamps suficientes"),
		}
		ver := def03Validate(def03Cfg(5*time.Second), fetch, url, def03Prober(cleanVideo, deadAudio))
		if ver.State != contract.StateIndeterminate || countWarnings(ver.Warnings, contract.PlayTrackUnobserved) != 1 {
			t.Fatalf("estado=%s warns=%+v", ver.State, ver.Warnings)
		}
	})

	t.Run("mezcla con ratio alto prevalece", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(deadAudio,
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 20, Frames: 20, Errors: 2})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		def03ExpectHighBlock(t, ver)
		if hasWarning(ver.Warnings, contract.PlayTrackUnobserved) {
			t.Fatalf("un bloqueo de L4 suprime play.track_unobserved: %+v", ver.Warnings)
		}
	})

	t.Run("mezcla con muestra insuficiente prevalece", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		p := def03Prober(deadAudio,
			contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 5, Frames: 5, Errors: 1})
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateIndeterminate || !hasEvidenceCode(ver.Evidence, "probe.decode_sample_insufficient") {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if hasWarning(ver.Warnings, contract.PlayTrackUnobserved) {
			t.Fatalf("un bloqueo de L4 suprime play.track_unobserved: %+v", ver.Warnings)
		}
	})

	t.Run("master HLS conserva track_missing sin duplicar", func(t *testing.T) {
		masterURL, mediaURL, fetch := def03HLS()
		fetch[masterURL] = []byte("#EXTM3U\n" +
			"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"es\",URI=\"a.m3u8\"\n" +
			"#EXT-X-STREAM-INF:BANDWIDTH=800000,AUDIO=\"aud\"\nmedia.m3u8\n")
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 37, Frames: 37, Errors: 0})
		ver := def03Validate(def03Cfg(5*time.Second), fetch, masterURL, p)
		if got := countWarnings(ver.Warnings, contract.PlayTrackMissing); got != 1 {
			t.Fatalf("play.track_missing=%d, se esperaba 1: %+v", got, ver.Warnings)
		}
		if hasWarning(ver.Warnings, contract.PlayTrackUnobserved) {
			t.Fatalf("la pista ausente de streams no es track_unobserved: %+v", ver.Warnings)
		}
		_ = mediaURL
	})
}

// CA-06 / D4: un ratio alto bloquea L4 y detiene las cuatro rutas antes de L5,
// sin convertirse en format_error; un fallo real de formato sí lo conserva.
func TestPlayDecodeErrorsHighAllRoutes(t *testing.T) {
	cfg := def03Cfg(5 * time.Second)

	t.Run("directo local completo", func(t *testing.T) {
		p := def03HighProber()
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		def03ExpectHighBlock(t, ver)
		if len(p.files) != 1 {
			t.Fatalf("L4 debe recibir una ruta local: %v", p.files)
		}
	})

	t.Run("directo remoto con prefijo truncado", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		cfg.Limits.ProbePrefixBytes = 512
		url := "https://directo.example/v.ts"
		fetch := mapFetcher{url: def03TS()}
		p := def03HighProber()
		ver := def03Validate(cfg, fetch, url, p)
		def03ExpectHighBlock(t, ver)
		if len(p.files) != 1 || strings.HasPrefix(p.files[0], "http") {
			t.Fatalf("ffprobe debe recibir un archivo local, no la URL: %v", p.files)
		}
	})

	for _, tc := range []struct{ name, url string }{{"master HLS", "master"}, {"media HLS", "media"}} {
		t.Run(tc.name, func(t *testing.T) {
			masterURL, mediaURL, fetch := def03HLS()
			url := masterURL
			if tc.url == "media" {
				url = mediaURL
			}
			ver := def03Validate(cfg, fetch, url, def03HighProber())
			def03ExpectHighBlock(t, ver)
		})
	}

	t.Run("DASH con init y segmento", func(t *testing.T) {
		url, fetch := def03DASH()
		ver := def03Validate(cfg, fetch, url, def03HighProber())
		def03ExpectHighBlock(t, ver)
	})

	t.Run("control con fallo real de formato", func(t *testing.T) {
		p := &metricProber{err: apperr.New(contract.ClassFormat, "probe", "probe.failed", false, "fallo real")}
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), p)
		if ver.State != contract.StateFormatError || ver.Err == nil || ver.Err.Code != "probe.failed" {
			t.Fatalf("estado=%s err=%+v ev=%+v", ver.State, ver.Err, ver.Evidence)
		}
	})
}

// recordingFetcher registra las URLs pedidas para demostrar qué segmentos se
// midieron, no solo si aparece o no una cadena de advertencia.
type recordingFetcher struct {
	inner contract.Fetcher
	urls  []string
}

func (r *recordingFetcher) Get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	r.urls = append(r.urls, req.URL)
	return r.inner.Get(ctx, req)
}

func (r *recordingFetcher) segments() []string {
	var out []string
	for _, u := range r.urls {
		if strings.HasSuffix(u, ".ts") {
			out = append(out, u)
		}
	}
	return out
}

func assertFetched(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("segmentos medidos=%v, se esperaban %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("segmentos medidos=%v, se esperaban %v", got, want)
		}
	}
}

// N1: la métrica se calcula en L4, pero la advertencia playback solo se emite
// cuando el veredicto final confirma L5. El journal escribe Verdict.Warnings.
func TestPlayDecodeErrorsLowRequiresL5(t *testing.T) {
	low := func() *metricProber {
		return def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 37, Frames: 37, Errors: 1})
	}
	noL5Fetch := func() mapFetcher {
		const base = "https://sin-l5.example/"
		return mapFetcher{
			base + "m.m3u8": []byte("#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\ns0.ts\n#EXTINF:1.0,\ns1.ts\n#EXT-X-ENDLIST\n"),
			base + "s0.ts":  []byte("sin timestamps suficientes"),
			base + "s1.ts":  []byte("sin timestamps suficientes"),
		}
	}

	t.Run("bajo con L5", func(t *testing.T) {
		cfg := def03Cfg(5 * time.Second)
		ver := def03Validate(cfg, routerFetcher{remote: testTransport(cfg)}, def03LocalFile(t), low())
		if ver.State != contract.StateFunctionalWithWarnings || countWarnings(ver.Warnings, contract.PlayDecodeErrorsLow) != 1 {
			t.Fatalf("estado=%s warns=%+v", ver.State, ver.Warnings)
		}
		if !hasEvidenceCode(ver.Evidence, "probe.ok") {
			t.Fatalf("la métrica debió calcularse en L4: %+v", ver.Evidence)
		}
	})

	t.Run("bajo sin L5 no contamina el journal", func(t *testing.T) {
		ver := def03Validate(def03Cfg(5*time.Second), noL5Fetch(), "https://sin-l5.example/m.m3u8", low())
		if ver.State != contract.StateIndeterminate {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if !hasEvidenceCode(ver.Evidence, "probe.ok") {
			t.Fatalf("la métrica provisional debe conservarse: %+v", ver.Evidence)
		}
		if len(ver.Warnings) != 0 {
			t.Fatalf("advertencias residuales en Verdict.Warnings/journal: %+v", ver.Warnings)
		}
	})

	t.Run("alto sin L5", func(t *testing.T) {
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 20, Frames: 20, Errors: 2})
		ver := def03Validate(def03Cfg(5*time.Second), noL5Fetch(), "https://sin-l5.example/m.m3u8", p)
		if ver.State != contract.StateIndeterminate || !hasEvidenceCode(ver.Evidence, "probe.decode_errors_high") {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if len(ver.Warnings) != 0 {
			t.Fatalf("advertencias residuales: %+v", ver.Warnings)
		}
	})

	t.Run("muestra insuficiente sin L5", func(t *testing.T) {
		p := def03Prober(contract.ProbeTrackDecode{StreamIndex: 0, Type: "video", Units: 5, Frames: 5, Errors: 1})
		ver := def03Validate(def03Cfg(5*time.Second), noL5Fetch(), "https://sin-l5.example/m.m3u8", p)
		if ver.State != contract.StateIndeterminate || !hasEvidenceCode(ver.Evidence, "probe.decode_sample_insufficient") {
			t.Fatalf("estado=%s ev=%+v", ver.State, ver.Evidence)
		}
		if len(ver.Warnings) != 0 {
			t.Fatalf("advertencias residuales: %+v", ver.Warnings)
		}
	})
}

// N2: la advertencia de discontinuidad solo se emite si el avance medido viene
// del tramo posterior al salto. Las URLs registradas demuestran el tramo elegido.
func TestPlayTimestampDiscontinuityMeasuredRun(t *testing.T) {
	const chURL = "http://n2.example/index.m3u8"
	cfg := config.Default()
	seg := func(s string) string { return "http://n2.example/" + s + ".ts" }
	good := func(base int64) []byte { return tsBody(base, base+45000) }

	t.Run("salto despues del segundo: mide el tramo previo", func(t *testing.T) {
		s0, s1, s2 := seg("s0"), seg("s1"), seg("s2")
		rec := &recordingFetcher{inner: mapFetcher{s0: good(0), s1: good(90000), s2: good(18000000)}}
		v := newValidator(cfg, rec)
		segs := []hls.Segment{{URI: s0}, {URI: s1}, {URI: s2, Discontinuity: true}}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &contract.Channel{URL: chURL}, "", segs, 2*time.Second, &ev, &warns)
		assertFetched(t, rec.segments(), []string{s0, s1})
		if !classify.HasLevel(ev, contract.LevelAdvance, true) || hasWarning(warns, contract.PlayTimestampDiscont) {
			t.Fatalf("avance previo al salto: ev=%+v warns=%+v", ev, warns)
		}
	})

	t.Run("primer tramo insuficiente: mide el posterior", func(t *testing.T) {
		s0, s1, s2 := seg("s0"), seg("s1"), seg("s2")
		rec := &recordingFetcher{inner: mapFetcher{s0: []byte("corto"), s1: good(0), s2: good(90000)}}
		v := newValidator(cfg, rec)
		segs := []hls.Segment{{URI: s0}, {URI: s1, Discontinuity: true}, {URI: s2}}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &contract.Channel{URL: chURL}, "", segs, 2*time.Second, &ev, &warns)
		assertFetched(t, rec.segments(), []string{s1, s2})
		if !classify.HasLevel(ev, contract.LevelAdvance, true) || countWarnings(warns, contract.PlayTimestampDiscont) != 1 {
			t.Fatalf("avance posterior al salto: ev=%+v warns=%+v", ev, warns)
		}
	})

	t.Run("indice posterior e indice cero", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			mark     int
			wantWarn int
		}{
			{"salto en indice 3", 3, 0},
			{"salto en indice 0", 0, 0},
		} {
			t.Run(tc.name, func(t *testing.T) {
				uris := []string{seg("a"), seg("b"), seg("c"), seg("d")}
				bodies := mapFetcher{}
				for _, u := range uris {
					bodies[u] = []byte("sin timestamps")
				}
				bodies[uris[0]] = good(0)
				bodies[uris[1]] = good(90000)
				rec := &recordingFetcher{inner: bodies}
				segs := make([]hls.Segment, len(uris))
				for i, u := range uris {
					segs[i] = hls.Segment{URI: u}
				}
				if tc.mark < len(segs) {
					segs[tc.mark].Discontinuity = true
				}
				v := newValidator(cfg, rec)
				var ev []contract.Evidence
				var warns []contract.Warning
				v.l5Segments(context.Background(), &contract.Channel{URL: chURL}, "", segs, 2*time.Second, &ev, &warns)
				assertFetched(t, rec.segments(), []string{uris[0], uris[1]})
				if got := countWarnings(warns, contract.PlayTimestampDiscont); got != tc.wantWarn {
					t.Fatalf("advertencias=%d, se esperaban %d: %+v", got, tc.wantWarn, warns)
				}
			})
		}
	})

	t.Run("sin discontinuidad", func(t *testing.T) {
		s0, s1 := seg("s0"), seg("s1")
		rec := &recordingFetcher{inner: mapFetcher{s0: good(0), s1: good(90000)}}
		segs := []hls.Segment{{URI: s0}, {URI: s1}}
		var ev []contract.Evidence
		var warns []contract.Warning
		newValidator(cfg, rec).l5Segments(context.Background(), &contract.Channel{URL: chURL}, "", segs, 2*time.Second, &ev, &warns)
		assertFetched(t, rec.segments(), []string{s0, s1})
		if hasWarning(warns, contract.PlayTimestampDiscont) {
			t.Fatalf("sin salto no hay advertencia: %+v", warns)
		}
	})
}

// N2 en revalidación: se registran los segmentos pedidos en la segunda ventana.
func TestRevalidateDiscontinuityUsesMeasuredRun(t *testing.T) {
	const manifestURL = "http://n2.example/m.m3u8"
	cfg := config.Default()
	seg := func(s string) string { return "http://n2.example/" + s + ".ts" }
	good := func(base int64) []byte { return tsBody(base, base+45000) }

	for _, tc := range []struct {
		name     string
		manifest string
		wantURLs []string
		wantWarn int
	}{
		{
			name: "avance anterior al salto",
			manifest: "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\ns0.ts\n#EXTINF:1.0,\ns1.ts\n" +
				"#EXT-X-DISCONTINUITY\n#EXTINF:1.0,\ns2.ts\n#EXT-X-ENDLIST\n",
			wantURLs: []string{seg("s0"), seg("s1")},
			wantWarn: 0,
		},
		{
			name: "avance posterior al salto",
			manifest: "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\ns0.ts\n" +
				"#EXT-X-DISCONTINUITY\n#EXTINF:1.0,\ns1.ts\n#EXTINF:1.0,\ns2.ts\n#EXT-X-ENDLIST\n",
			wantURLs: []string{seg("s1"), seg("s2")},
			wantWarn: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bodies := mapFetcher{
				manifestURL: []byte(tc.manifest),
				seg("s0"):   good(0),
				seg("s1"):   good(90000),
				seg("s2"):   good(180000),
			}
			rec := &recordingFetcher{inner: bodies}
			v := newValidator(cfg, rec)
			var ev []contract.Evidence
			var warns []contract.Warning
			v.revalidateManifest(context.Background(), &contract.Channel{URL: manifestURL},
				revPlan{kind: contract.KindHLSMedia, final: manifestURL}, &ev, &warns)
			assertFetched(t, rec.segments(), tc.wantURLs)
			if !classify.HasLevel(ev, contract.LevelAdvance, true) {
				t.Fatalf("la revalidación debía alcanzar L5: %+v", ev)
			}
			if got := countWarnings(warns, contract.PlayTimestampDiscont); got != tc.wantWarn {
				t.Fatalf("advertencias=%d, se esperaban %d: %+v", got, tc.wantWarn, warns)
			}
		})
	}
}

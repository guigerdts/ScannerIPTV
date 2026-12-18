package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/adapters/hls"
	"scanneriptv/internal/apperr"
	"scanneriptv/internal/classify"
	"scanneriptv/internal/config"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/transport"
)

// stubFetcher entrega un cuerpo fijo o un error, sin red.
type stubFetcher struct {
	body []byte
	err  error
}

func (f stubFetcher) Get(context.Context, contract.FetchRequest) (*contract.FetchResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &contract.FetchResponse{
		Status:   200,
		Header:   http.Header{"Content-Type": {"video/mp2t"}},
		Body:     io.NopCloser(bytes.NewReader(f.body)),
		FinalURL: "http://example.test/x",
	}, nil
}

// tsPTS construye un paquete TS con un PES que lleva solo PTS.
func tsPTS(pid int, pts int64) []byte {
	p := make([]byte, 188)
	p[0] = 0x47
	p[1] = byte(pid>>8)&0x1f | 0x40
	p[2] = byte(pid)
	p[3] = 0x10
	p[4], p[5], p[6] = 0, 0, 1
	p[7] = 0xE0
	p[10] = 0x80
	p[11] = 0x80
	p[12] = 0x05
	p[13] = byte(0x21 | ((pts>>30)&0x7)<<1)
	p[14] = byte(pts >> 22)
	p[15] = byte((pts>>14)&0xFE) | 1
	p[16] = byte(pts >> 7)
	p[17] = byte((pts<<1)&0xFE) | 1
	return p
}

func testTransport(cfg config.Config) *transport.Fetcher {
	return transport.New(transport.Settings{
		AllowLoopback: cfg.Transport.AllowLoopback,
		DNS:           cfg.Transport.DNSTimeout.Std(),
		Connect:       cfg.Transport.ConnectTimeout.Std(),
		TLS:           cfg.Transport.TLSTimeout.Std(),
		Read:          cfg.Transport.ReadTimeout.Std(),
		MaxRedirects:  cfg.Transport.MaxRedirects,
		KeepAlive:     true,
	})
}

// Regresión CRÍTICO-2: un stream en vivo nunca termina. La lectura de sniff debe
// devolver bytes acotados sin esperar al final del cuerpo.
func TestGetSniffBoundedInfiniteStreamDoesNotBlock(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		fl, _ := w.(http.Flusher)
		chunk := bytes.Repeat([]byte{0x47}, 1024)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Millisecond):
			}
		}
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})

	done := make(chan struct{})
	var data []byte
	var cerr *contract.Error
	go func() {
		data, _, _, _, _, cerr = v.getSniff(context.Background(), srv.URL, &contract.Channel{URL: srv.URL}, sniffBytes)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("getSniff se bloqueó con un stream infinito")
	}
	if cerr != nil {
		t.Fatalf("getSniff: %v", cerr)
	}
	if int64(len(data)) != sniffBytes {
		t.Fatalf("bytes acotados: %d, se esperaban %d", len(data), sniffBytes)
	}
}

// Regresión ALTO-1: la evidencia de avance de la primera ventana no puede mantener
// functional si la segunda ventana no alcanza L5.
func TestRevalidateDropsStaleAdvanceEvidence(t *testing.T) {
	cfg := config.Default()
	v := newValidator(cfg, stubFetcher{body: []byte("texto sin timestamps")})
	ev := []contract.Evidence{{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK}}
	warns := []contract.Warning{}
	ch := contract.Channel{URL: "http://example.test/s.ts"}

	st := v.revalidate(context.Background(), &ch, &ev, &warns, contract.StateFunctional)
	if st != contract.StateIndeterminate {
		t.Fatalf("estado: %s, se esperaba indeterminate", st)
	}
	if classify.HasLevel(ev, contract.LevelAdvance, true) {
		t.Error("la evidencia de avance obsoleta debía eliminarse")
	}
}

// Regresión ALTO-2: un fallo de recurso en la segunda ventana es unstable.
func TestRevalidateNetworkFailureIsUnstable(t *testing.T) {
	cfg := config.Default()
	v := newValidator(cfg, stubFetcher{err: apperr.New(contract.ClassConnect, "fetch", "net.connect", true, "sin conexión")})
	ev := []contract.Evidence{{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK}}
	warns := []contract.Warning{}
	ch := contract.Channel{URL: "http://example.test/s.ts"}

	st := v.revalidate(context.Background(), &ch, &ev, &warns, contract.StateFunctional)
	if st != contract.StateUnstable {
		t.Fatalf("estado: %s, se esperaba unstable", st)
	}
	if !classify.HasLevel(ev, contract.LevelAdvance, false) {
		t.Error("faltó la evidencia de fallo de estabilidad")
	}
}

// Regresión ALTO-2: media observada sin L5 suficiente es unstable, no indeterminate.
func TestRevalidatePartialMediaIsUnstable(t *testing.T) {
	var b strings.Builder
	b.Write(tsPTS(0x100, 0))
	b.Write(tsPTS(0x100, 3600)) // 40 ms de avance, menos que 1 s
	cfg := config.Default()
	v := newValidator(cfg, stubFetcher{body: []byte(b.String())})
	ev := []contract.Evidence{{Level: contract.LevelAdvance, OK: true, Code: classify.CodeAdvanceOK}}
	warns := []contract.Warning{}
	ch := contract.Channel{URL: "http://example.test/s.ts"}

	st := v.revalidate(context.Background(), &ch, &ev, &warns, contract.StateFunctional)
	if st != contract.StateUnstable {
		t.Fatalf("estado: %s, se esperaba unstable", st)
	}
}

// tsBody arma un cuerpo MPEG-TS mínimo con los PTS indicados para un mismo PID.
func tsBody(pts ...int64) []byte {
	var b bytes.Buffer
	for _, p := range pts {
		b.Write(tsPTS(0x100, p))
	}
	return b.Bytes()
}

// hasEvidenceCode informa si la evidencia contiene el código indicado.
func hasEvidenceCode(ev []contract.Evidence, code string) bool {
	for _, e := range ev {
		if e.Code == code {
			return true
		}
	}
	return false
}

// countWarnings cuenta las advertencias con el código indicado.
func countWarnings(warns []contract.Warning, code contract.WarningCode) int {
	n := 0
	for _, w := range warns {
		if w.Code == code {
			n++
		}
	}
	return n
}

// Regresión CRÍTICO-1 / DEF-01: una discontinuidad declarada por el manifiesto no
// es un gap no explicado, pero exige al menos dos segmentos distintos y ordenados:
// un solo segmento posterior no demuestra avance. El salto nunca entra al buffer
// medido y, si L5 se concede con discontinuidad declarada, se emite la advertencia
// play.timestamp_discontinuity (doc 02 §1.1).
func TestL5SegmentsDeclaredDiscontinuity(t *testing.T) {
	cfg := config.Default()
	ch := contract.Channel{URL: "http://example.test/index.m3u8"}
	u0, u1, u2, u3 := "http://example.test/s0.ts", "http://example.test/s1.ts", "http://example.test/s2.ts", "http://example.test/s3.ts"

	t.Run("un solo segmento posterior valido se rechaza", func(t *testing.T) {
		fetch := mapFetcher{u0: tsBody(0, 45000), u1: tsBody(90000, 135000)}
		v := newValidator(cfg, fetch)
		segs := []hls.Segment{
			{URI: u0},
			{URI: u1, Discontinuity: true},
		}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
		if classify.HasLevel(ev, contract.LevelAdvance, true) {
			t.Fatalf("un solo segmento posterior no debe conceder L5: %+v", ev)
		}
		if !hasEvidenceCode(ev, classify.CodeAdvanceInsuffic) {
			t.Fatalf("faltó %s: %+v", classify.CodeAdvanceInsuffic, ev)
		}
	})

	t.Run("discontinuidad antes del segundo con dos posteriores contiguos", func(t *testing.T) {
		// s0 no se entrega: el tramo elegido es el posterior [s1,s2].
		fetch := mapFetcher{u1: tsBody(0, 45000), u2: tsBody(90000, 135000)}
		v := newValidator(cfg, fetch)
		segs := []hls.Segment{
			{URI: u0},
			{URI: u1, Discontinuity: true},
			{URI: u2},
		}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
		if !classify.HasLevel(ev, contract.LevelAdvance, true) {
			t.Fatalf("dos segmentos posteriores contiguos deben conceder L5: %+v", ev)
		}
		if countWarnings(warns, contract.PlayTimestampDiscont) != 1 {
			t.Fatalf("se esperaba una advertencia de discontinuidad: %+v", warns)
		}
	})

	t.Run("discontinuidad antes del tercero conserva el tramo previo", func(t *testing.T) {
		fetch := mapFetcher{u0: tsBody(0, 45000), u1: tsBody(90000, 135000), u2: tsBody(18000000, 18045000)}
		v := newValidator(cfg, fetch)
		segs := []hls.Segment{
			{URI: u0},
			{URI: u1},
			{URI: u2, Discontinuity: true},
		}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
		if !classify.HasLevel(ev, contract.LevelAdvance, true) {
			t.Fatalf("el tramo continuo previo debe conceder L5: %+v", ev)
		}
		if hasEvidenceCode(ev, "advance.discontinuity") {
			t.Fatalf("el salto declarado no es gap inexplicado: %+v", ev)
		}
		// N2: el tramo medido es el previo [s0,s1]; el salto en s2 no puede
		// generar la advertencia porque el avance no provino del tramo posterior.
		if hasWarning(warns, contract.PlayTimestampDiscont) {
			t.Fatalf("avance anterior al salto no debe emitir advertencia: %+v", warns)
		}
	})

	t.Run("discontinuidad en posicion posterior", func(t *testing.T) {
		// Se necesitan sólo s0 y s1; s2 y s3 no se entregan y no deben cruzarse.
		fetch := mapFetcher{u0: tsBody(0, 45000), u1: tsBody(90000, 135000)}
		v := newValidator(cfg, fetch)
		segs := []hls.Segment{
			{URI: u0},
			{URI: u1},
			{URI: u2},
			{URI: u3, Discontinuity: true},
		}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
		if !classify.HasLevel(ev, contract.LevelAdvance, true) {
			t.Fatalf("la discontinuidad posterior no debe impedir L5: %+v", ev)
		}
		// N2: se midió [s0,s1], antes del salto declarado en s3.
		if hasWarning(warns, contract.PlayTimestampDiscont) {
			t.Fatalf("discontinuidad posterior al tramo medido no emite advertencia: %+v", warns)
		}
	})

	t.Run("posteriores sin avance suficiente se rechazan", func(t *testing.T) {
		// 0.3 s totales entre ambos segmentos: por debajo de advance_min_media (1 s).
		fetch := mapFetcher{u1: tsBody(0, 9000), u2: tsBody(18000, 27000)}
		v := newValidator(cfg, fetch)
		segs := []hls.Segment{
			{URI: u0},
			{URI: u1, Discontinuity: true},
			{URI: u2},
		}
		var ev []contract.Evidence
		var warns []contract.Warning
		v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
		if classify.HasLevel(ev, contract.LevelAdvance, true) {
			t.Fatalf("avance insuficiente no debe conceder L5: %+v", ev)
		}
		if !hasEvidenceCode(ev, classify.CodeAdvanceInsuffic) {
			t.Fatalf("faltó %s: %+v", classify.CodeAdvanceInsuffic, ev)
		}
	})

	t.Run("fallo de descarga de cualquier segmento necesario no concede", func(t *testing.T) {
		for _, missing := range []string{u1, u2} {
			fetch := mapFetcher{u1: tsBody(0, 45000), u2: tsBody(90000, 135000)}
			delete(fetch, missing)
			v := newValidator(cfg, fetch)
			segs := []hls.Segment{
				{URI: u0},
				{URI: u1, Discontinuity: true},
				{URI: u2},
			}
			var ev []contract.Evidence
			var warns []contract.Warning
			v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
			if classify.HasLevel(ev, contract.LevelAdvance, true) {
				t.Fatalf("fallo de %s no debe conceder L5: %+v", missing, ev)
			}
			if !hasEvidenceCode(ev, "advance.fetch_failed") {
				t.Fatalf("fallo de %s: falta advance.fetch_failed en %+v", missing, ev)
			}
		}
	})
}

// La marca Discontinuity en segs[0] se refiere a contenido previo fuera de la
// playlist: no es una discontinuidad interna y no debe generar la advertencia.
func TestHasDeclaredDiscontinuityIgnoresFirstSegment(t *testing.T) {
	for _, tc := range []struct {
		name string
		segs []hls.Segment
		want bool
	}{
		{"solo indice 0", []hls.Segment{{Discontinuity: true}, {}}, false},
		{"indice 1", []hls.Segment{{}, {Discontinuity: true}}, true},
		{"indice posterior", []hls.Segment{{}, {}, {Discontinuity: true}}, true},
		{"sin marcas", []hls.Segment{{}, {}}, false},
	} {
		if got := hasDeclaredDiscontinuity(tc.segs); got != tc.want {
			t.Fatalf("%s: hasDeclaredDiscontinuity=%v, se esperaba %v", tc.name, got, tc.want)
		}
	}
}

// Discontinuity solo en segs[0]: L5 se concede con el tramo continuo [s0,s1] pero
// no se emite play.timestamp_discontinuity.
func TestL5SegmentsFirstSegmentDiscontinuityNoWarning(t *testing.T) {
	cfg := config.Default()
	ch := contract.Channel{URL: "http://example.test/index.m3u8"}
	u0, u1 := "http://example.test/s0.ts", "http://example.test/s1.ts"
	v := newValidator(cfg, mapFetcher{u0: tsBody(0, 45000), u1: tsBody(90000, 135000)})
	segs := []hls.Segment{
		{URI: u0, Discontinuity: true},
		{URI: u1},
	}
	var ev []contract.Evidence
	var warns []contract.Warning
	v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
	if !classify.HasLevel(ev, contract.LevelAdvance, true) {
		t.Fatalf("el tramo continuo [s0,s1] debe conceder L5: %+v", ev)
	}
	if hasWarning(warns, contract.PlayTimestampDiscont) {
		t.Fatalf("segs[0].Discontinuity no debe generar advertencia: %+v", warns)
	}
}

// Discontinuity en segs[1] o posterior: L5 concedido con el tramo continuo elegido
// genera la advertencia.
func TestL5SegmentsInternalDiscontinuityGeneratesWarning(t *testing.T) {
	cfg := config.Default()
	ch := contract.Channel{URL: "http://example.test/index.m3u8"}
	u0, u1, u2, u3 := "http://example.test/s0.ts", "http://example.test/s1.ts", "http://example.test/s2.ts", "http://example.test/s3.ts"
	for _, tc := range []struct {
		name     string
		segs     []hls.Segment
		bodies   map[string][]byte
		wantWarn int
	}{
		{
			"indice 1 con tramo posterior",
			[]hls.Segment{{URI: u0}, {URI: u1, Discontinuity: true}, {URI: u2}},
			map[string][]byte{u1: tsBody(0, 45000), u2: tsBody(90000, 135000)},
			1,
		},
		{
			// El tramo medido es [u0,u1], anterior al salto en u3 (N2).
			"indice posterior sin avance despues del salto",
			[]hls.Segment{{URI: u0}, {URI: u1}, {URI: u2}, {URI: u3, Discontinuity: true}},
			map[string][]byte{u0: tsBody(0, 45000), u1: tsBody(90000, 135000)},
			0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newValidator(cfg, mapFetcher(tc.bodies))
			var ev []contract.Evidence
			var warns []contract.Warning
			v.l5Segments(context.Background(), &ch, "", tc.segs, 2*time.Second, &ev, &warns)
			if !classify.HasLevel(ev, contract.LevelAdvance, true) {
				t.Fatalf("L5 debía concederse: %+v", ev)
			}
			if got := countWarnings(warns, contract.PlayTimestampDiscont); got != tc.wantWarn {
				t.Fatalf("play.timestamp_discontinuity=%d, se esperaba %d: %+v", got, tc.wantWarn, warns)
			}
		})
	}
}

// El umbral L5 no se rebaja: un salto de timestamps NO declarado entre dos
// segmentos sigue siendo un gap inexplicado y no concede L5.
func TestL5SegmentsUndeclaredDiscontinuityRejected(t *testing.T) {
	cfg := config.Default()
	ch := contract.Channel{URL: "http://example.test/index.m3u8"}
	u0, u1 := "http://example.test/s0.ts", "http://example.test/s1.ts"
	fetch := mapFetcher{
		u0: tsBody(0, 45000),
		u1: tsBody(18000000, 18045000), // salto de 200 s no declarado
	}
	v := newValidator(cfg, fetch)
	segs := []hls.Segment{{URI: u0}, {URI: u1}}
	var ev []contract.Evidence
	var warns []contract.Warning
	v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)
	if classify.HasLevel(ev, contract.LevelAdvance, true) {
		t.Fatalf("un salto no declarado no debe conceder L5: %+v", ev)
	}
	if !hasEvidenceCode(ev, "advance.discontinuity") {
		t.Fatalf("faltó advance.discontinuity: %+v", ev)
	}
	if hasWarning(warns, contract.PlayTimestampDiscont) {
		t.Fatalf("sin declaración no corresponde la advertencia: %+v", warns)
	}
}

// DEF-02: fetchManifestSegments reconoce la discontinuidad en cualquier posición,
// elige un tramo contiguo de al menos dos segmentos y nunca concatena el salto.
func TestFetchManifestSegmentsDiscontinuityRuns(t *testing.T) {
	cfg := config.Default()
	ch := contract.Channel{URL: "http://manifest.test/index.m3u8"}
	u0, u1, u2, u3 := "http://manifest.test/s0.ts", "http://manifest.test/s1.ts", "http://manifest.test/s2.ts", "http://manifest.test/s3.ts"

	t.Run("discontinuidad antes del segundo elige el tramo posterior", func(t *testing.T) {
		v := newValidator(cfg, mapFetcher{u1: []byte("uno"), u2: []byte("dos")})
		segs := []hls.Segment{
			{URI: u0, Duration: time.Second},
			{URI: u1, Duration: time.Second, Discontinuity: true},
			{URI: u2, Duration: time.Second},
		}
		var ev []contract.Evidence
		buf, ok := v.fetchManifestSegments(context.Background(), &ch, "", segs, time.Second, &ev)
		if !ok {
			t.Fatalf("ok=%v evidencia=%+v", ok, ev)
		}
		if string(buf) != "unodos" || len(ev) != 0 {
			t.Fatalf("buffer=%q evidencia=%+v", buf, ev)
		}
	})

	t.Run("discontinuidad antes del tercero elige el tramo previo", func(t *testing.T) {
		v := newValidator(cfg, mapFetcher{u0: []byte("cero"), u1: []byte("uno")})
		segs := []hls.Segment{
			{URI: u0, Duration: time.Second},
			{URI: u1, Duration: time.Second},
			{URI: u2, Duration: time.Second, Discontinuity: true},
		}
		var ev []contract.Evidence
		buf, ok := v.fetchManifestSegments(context.Background(), &ch, "", segs, time.Second, &ev)
		if !ok {
			t.Fatalf("ok=%v evidencia=%+v", ok, ev)
		}
		if string(buf) != "cerouno" || len(ev) != 0 {
			t.Fatalf("buffer=%q evidencia=%+v", buf, ev)
		}
	})

	t.Run("discontinuidad posterior corta la acumulacion", func(t *testing.T) {
		v := newValidator(cfg, mapFetcher{u0: []byte("a"), u1: []byte("b"), u2: []byte("c")})
		segs := []hls.Segment{
			{URI: u0, Duration: time.Second},
			{URI: u1, Duration: time.Second},
			{URI: u2, Duration: time.Second},
			{URI: u3, Duration: time.Second, Discontinuity: true},
		}
		var ev []contract.Evidence
		buf, ok := v.fetchManifestSegments(context.Background(), &ch, "", segs, 4*time.Second, &ev)
		if !ok {
			t.Fatalf("ok=%v evidencia=%+v", ok, ev)
		}
		if string(buf) != "abc" || len(ev) != 0 {
			t.Fatalf("buffer=%q evidencia=%+v", buf, ev)
		}
	})

	t.Run("sin tramo de dos segmentos no hay ventana", func(t *testing.T) {
		v := newValidator(cfg, mapFetcher{})
		segs := []hls.Segment{
			{URI: u0, Duration: time.Second},
			{URI: u1, Duration: time.Second, Discontinuity: true},
		}
		var ev []contract.Evidence
		buf, ok := v.fetchManifestSegments(context.Background(), &ch, "", segs, time.Second, &ev)
		if ok || buf != nil {
			t.Fatalf("no debe medir un solo segmento: ok=%v buf=%q", ok, buf)
		}
		if len(ev) != 1 || ev[0].Code != classify.CodeStabilityFailed || ev[0].Detail != "resources.insufficient" {
			t.Fatalf("evidencia inesperada: %+v", ev)
		}
	})

	t.Run("fallo de segmento necesario deja evidencia", func(t *testing.T) {
		v := newValidator(cfg, mapFetcher{u1: []byte("uno")})
		segs := []hls.Segment{
			{URI: u0, Duration: time.Second},
			{URI: u1, Duration: time.Second, Discontinuity: true},
			{URI: u2, Duration: time.Second},
		}
		var ev []contract.Evidence
		buf, ok := v.fetchManifestSegments(context.Background(), &ch, "", segs, time.Second, &ev)
		if ok || buf != nil {
			t.Fatalf("el fallo de s2 no debe devolver ventana: ok=%v", ok)
		}
		if len(ev) != 1 || ev[0].Code != classify.CodeStabilityFailed || ev[0].Detail != "http.404" {
			t.Fatalf("evidencia inesperada: %+v", ev)
		}
	})
}

// DEF-02: durante la revalidación de un manifiesto con discontinuidad declarada no
// se cruza el salto, no se emite un falso unstable y la advertencia de reproducción
// queda una sola vez (generada o conservada de la primera ventana).
func TestRevalidateManifestDiscontinuityDuringRevalidation(t *testing.T) {
	const manifestURL = "http://manifest.test/index.m3u8"
	const mediaURL = "http://manifest.test/media.m3u8"
	const masterURL = "http://manifest.test/master.m3u8"
	media := "#EXTM3U\n" +
		"#EXT-X-VERSION:3\n" +
		"#EXT-X-TARGETDURATION:2\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:2.0,\n" +
		"seg0.ts\n" +
		"#EXTINF:2.0,\n" +
		"seg1.ts\n" +
		"#EXT-X-DISCONTINUITY\n" +
		"#EXTINF:2.0,\n" +
		"seg2.ts\n" +
		"#EXT-X-ENDLIST\n"
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\nmedia.m3u8\n"

	baseFetch := func() mapFetcher {
		return mapFetcher{
			manifestURL:                    []byte(media),
			mediaURL:                       []byte(media),
			masterURL:                      []byte(master),
			"http://manifest.test/seg0.ts": tsBody(0, 45000),
			"http://manifest.test/seg1.ts": tsBody(90000, 135000),
			// PTS muy posteriores: si el salto entrara al buffer habría gap.
			"http://manifest.test/seg2.ts": tsBody(18000000, 18045000),
		}
	}

	cases := []struct {
		name     string
		kind     contract.Kind
		final    string
		previous bool
		wantWarn int
	}{
		// El salto está en segs[2]; la revalidación mide [seg0,seg1], antes del
		// salto, así que no debe añadir la advertencia (N2).
		{"media sin advertencia previa", contract.KindHLSMedia, manifestURL, false, 0},
		{"media conservando advertencia previa", contract.KindHLSMedia, manifestURL, true, 1},
		{"master propaga la advertencia", contract.KindHLSMaster, masterURL, false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v := newValidator(config.Default(), baseFetch())
			var ev []contract.Evidence
			var warns []contract.Warning
			if tc.previous {
				warns = append(warns, contract.Warning{Code: contract.PlayTimestampDiscont, Class: contract.WarningPlayback, Level: contract.LevelAdvance})
			}
			ch := contract.Channel{URL: tc.final}
			v.revalidateManifest(context.Background(), &ch, revPlan{kind: tc.kind, final: tc.final}, &ev, &warns)

			if !classify.HasLevel(ev, contract.LevelAdvance, true) {
				t.Fatalf("la revalidación debía alcanzar L5: %+v", ev)
			}
			for _, e := range ev {
				if e.Code == classify.CodeStabilityFailed {
					t.Fatalf("falso unstable en revalidación con discontinuidad declarada: %+v", ev)
				}
			}
			if got := countWarnings(warns, contract.PlayTimestampDiscont); got != tc.wantWarn {
				t.Fatalf("advertencias play.timestamp_discontinuity: %d, se esperaba %d: %+v", got, tc.wantWarn, warns)
			}
			st, _ := classify.New(classify.Options{}).Classify(ev, warns, nil)
			wantState := contract.StateFunctional
			if tc.wantWarn > 0 {
				wantState = contract.StateFunctionalWithWarnings
			}
			if st != wantState {
				t.Fatalf("estado=%s, se esperaba %s", st, wantState)
			}
		})
	}
}

// Revalidación: Discontinuity solo en segs[0] no genera advertencia; una
// discontinuidad interna sí la genera cuando la revalidación alcanza L5.
func TestRevalidateManifestDiscontinuityIndexZeroAndInternal(t *testing.T) {
	const manifestURL = "http://manifest.test/index.m3u8"
	const mediaURL = "http://manifest.test/media.m3u8"
	const masterURL = "http://manifest.test/master.m3u8"

	leading := "#EXTM3U\n" +
		"#EXT-X-VERSION:3\n" +
		"#EXT-X-TARGETDURATION:2\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXT-X-DISCONTINUITY\n" +
		"#EXTINF:2.0,\n" +
		"seg0.ts\n" +
		"#EXTINF:2.0,\n" +
		"seg1.ts\n" +
		"#EXT-X-ENDLIST\n"
	internal := "#EXTM3U\n" +
		"#EXT-X-VERSION:3\n" +
		"#EXT-X-TARGETDURATION:2\n" +
		"#EXT-X-MEDIA-SEQUENCE:0\n" +
		"#EXTINF:2.0,\n" +
		"seg0.ts\n" +
		"#EXT-X-DISCONTINUITY\n" +
		"#EXTINF:2.0,\n" +
		"seg1.ts\n" +
		"#EXTINF:2.0,\n" +
		"seg2.ts\n" +
		"#EXT-X-ENDLIST\n"
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=100000\nmedia.m3u8\n"

	base := func(media string) mapFetcher {
		return mapFetcher{
			manifestURL:                    []byte(media),
			mediaURL:                       []byte(media),
			masterURL:                      []byte(master),
			"http://manifest.test/seg0.ts": tsBody(0, 45000),
			"http://manifest.test/seg1.ts": tsBody(90000, 135000),
			"http://manifest.test/seg2.ts": tsBody(180000, 225000),
		}
	}

	for _, tc := range []struct {
		name     string
		kind     contract.Kind
		final    string
		media    string
		wantWarn int
		wantSt   contract.State
	}{
		{"media indice 0 sin advertencia", contract.KindHLSMedia, manifestURL, leading, 0, contract.StateFunctional},
		{"master indice 0 sin advertencia", contract.KindHLSMaster, masterURL, leading, 0, contract.StateFunctional},
		{"media indice 1 genera advertencia", contract.KindHLSMedia, manifestURL, internal, 1, contract.StateFunctionalWithWarnings},
		{"master indice 1 genera advertencia", contract.KindHLSMaster, masterURL, internal, 1, contract.StateFunctionalWithWarnings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newValidator(config.Default(), base(tc.media))
			var ev []contract.Evidence
			var warns []contract.Warning
			ch := contract.Channel{URL: tc.final}
			v.revalidateManifest(context.Background(), &ch, revPlan{kind: tc.kind, final: tc.final}, &ev, &warns)
			if !classify.HasLevel(ev, contract.LevelAdvance, true) {
				t.Fatalf("la revalidación debía alcanzar L5: %+v", ev)
			}
			for _, e := range ev {
				if e.Code == classify.CodeStabilityFailed {
					t.Fatalf("no debe haber stability.failed: %+v", ev)
				}
			}
			if got := countWarnings(warns, contract.PlayTimestampDiscont); got != tc.wantWarn {
				t.Fatalf("play.timestamp_discontinuity=%d, se esperaba %d: %+v", got, tc.wantWarn, warns)
			}
			st, _ := classify.New(classify.Options{}).Classify(ev, warns, nil)
			if st != tc.wantSt {
				t.Fatalf("estado=%s, se esperaba %s", st, tc.wantSt)
			}
		})
	}
}

func hasWarning(warns []contract.Warning, code contract.WarningCode) bool {
	for _, w := range warns {
		if w.Code == code {
			return true
		}
	}
	return false
}

// spyProber registra las entradas de L4 y responde pistas fijas.
type spyProber struct {
	got     []string
	existed []bool
	sizes   []string
	ok      bool
}

func (s *spyProber) Kind() contract.Kind { return contract.KindDirectStream }

func (s *spyProber) Probe(_ context.Context, req contract.ProbeRequest, _ contract.Budget) (contract.ProbeResult, error) {
	s.got = append(s.got, req.File)
	_, err := os.Stat(req.File)
	s.existed = append(s.existed, err == nil)
	if b, rerr := os.ReadFile(req.File); rerr == nil {
		s.sizes = append(s.sizes, string(b))
	} else {
		s.sizes = append(s.sizes, "")
	}
	if !s.ok {
		return contract.ProbeResult{}, apperr.New(contract.ClassFormat, "probe", "probe.failed", false, "sin pistas")
	}
	return contract.ProbeResult{Level: contract.LevelProbe, Tracks: []contract.Track{{Type: "video", Codec: "h264"}}}, nil
}

// G-6: inspectDirect debe registrar una sola decisión L3 coherente. Antes, un archivo
// local corto emitía resources.read OK y además resources.short_read falso.
func TestInspectDirectSingleL3DecisionLocalShort(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "corto.ts")
	if err := os.WriteFile(path, []byte("corto"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	spy := &spyProber{ok: true}
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = spy

	var ev []contract.Evidence
	add := func(l contract.Level, ok bool, code, detail string) {
		ev = append(ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}
	ch := contract.Channel{URL: path}
	if err := v.inspectDirect(context.Background(), &ch, &ev, new([]contract.Warning), add,
		path, []byte("corto"), func() {}); err != nil {
		t.Fatalf("inspectDirect: %v", err)
	}
	n := 0
	for _, e := range ev {
		if e.Level != contract.LevelResources {
			continue
		}
		n++
		if e.Code != "resources.short_read" || e.OK {
			t.Fatalf("decisión L3 incoherente: %+v", e)
		}
	}
	if n != 1 {
		t.Fatalf("evidencia L3: %d entradas, %+v", n, ev)
	}
	if len(spy.got) != 0 {
		t.Fatalf("un archivo local corto no debe invocar L4: %v", spy.got)
	}
}

// El umbral de muestra mínima de L3 sale de la configuración, no de un literal.
func TestInspectDirectUsesConfiguredMinSampleBytes(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "muestra.ts")
	data := make([]byte, 3000)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.Limits.DirectMinSampleBytes = 4096
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = &spyProber{ok: true}

	var ev []contract.Evidence
	add := func(l contract.Level, ok bool, code, detail string) {
		ev = append(ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}
	ch := contract.Channel{URL: path}
	if err := v.inspectDirect(context.Background(), &ch, &ev, new([]contract.Warning), add,
		path, data, func() {}); err != nil {
		t.Fatalf("inspectDirect: %v", err)
	}
	found := false
	for _, e := range ev {
		if e.Level == contract.LevelResources && e.Code == "resources.short_read" && !e.OK {
			found = true
		}
	}
	if !found {
		t.Fatalf("3000 bytes con umbral configurado 4096 debe ser short_read: %+v", ev)
	}
}

// G-6 (remoto): también una sola decisión L3 (short_read) sin resources.read OK; el
// prefijo ya leído se conserva como evidencia de sondeo L4.
func TestInspectDirectSingleL3DecisionRemoteShort(t *testing.T) {
	var b strings.Builder
	b.Write(tsPTS(0x100, 0))
	b.Write(tsPTS(0x100, 90000))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	spy := &spyProber{ok: true}
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = spy

	var ev []contract.Evidence
	add := func(l contract.Level, ok bool, code, detail string) {
		ev = append(ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}
	ch := contract.Channel{URL: srv.URL + "/live.ts"}
	if err := v.inspectDirect(context.Background(), &ch, &ev, new([]contract.Warning), add,
		srv.URL+"/live.ts", []byte(b.String()), func() {}); err != nil {
		t.Fatalf("inspectDirect: %v", err)
	}
	n := 0
	for _, e := range ev {
		if e.Level != contract.LevelResources {
			continue
		}
		n++
		if e.Code != "resources.short_read" || e.OK {
			t.Fatalf("decisión L3 incoherente: %+v", e)
		}
	}
	if n != 1 {
		t.Fatalf("evidencia L3: %d entradas, %+v", n, ev)
	}
	if len(spy.got) != 1 {
		t.Fatalf("el prefijo remoto corto debe conservarse para L4: %v", spy.got)
	}
}

// G-7: el temporal de L4 respeta TMPDIR y se elimina siempre al terminar.
func TestL4BytesTempRespectsTMPDIRAndCleans(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	cfg := config.Default()
	spy := &spyProber{ok: true}
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = spy

	var ev []contract.Evidence
	var decodeLow *contract.Warning
	v.l4Bytes(context.Background(), []byte("datos"), &ev, new([]contract.Warning), &decodeLow)
	if len(spy.got) != 1 {
		t.Fatalf("invocaciones L4: %d", len(spy.got))
	}
	if filepath.Dir(spy.got[0]) != tmp {
		t.Fatalf("temporal fuera de TMPDIR: %q (TMPDIR=%q)", spy.got[0], tmp)
	}
	left, err := filepath.Glob(filepath.Join(tmp, "iptvscan-l4-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("temporal L4 residual: %v", left)
	}
}

// Barrera SSRF verificada desde el validador: L4 recibe siempre un archivo local y
// nunca una URL, ni para streams directos (doc 02 §4, refinamiento de Fase 2).
func TestL4ReceivesLocalFileOnly(t *testing.T) {
	var b strings.Builder
	b.Write(tsPTS(0x100, 0))
	b.Write(tsPTS(0x100, 90000))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte(b.String()))
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	spy := &spyProber{ok: true}
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = spy

	ch := contract.Channel{URL: srv.URL + "/live.ts"}
	var ev []contract.Evidence
	if err := v.inspectDirect(context.Background(), &ch, &ev, new([]contract.Warning),
		func(contract.Level, bool, string, string) {}, srv.URL+"/live.ts", []byte(b.String()), func() {}); err != nil {
		t.Fatalf("inspectDirect: %v", err)
	}
	if len(spy.got) != 1 {
		t.Fatalf("invocaciones de L4: %d", len(spy.got))
	}
	got := spy.got[0]
	if strings.Contains(got, "://") {
		t.Fatalf("L4 recibió una URL: %q", got)
	}
	if !spy.existed[0] {
		t.Error("L4 debe recibir un archivo local existente en el momento de la invocación")
	}
}

// Un stream directo en vivo es infinito: la muestra de L4 se corta a 256 KiB y eso
// NO es un límite excedido. Si se usara ReadLimited, todo canal en vivo terminaría
// en `indeterminate` con `probe.no_input`.
func TestL4ToleratesLongLiveStream(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 1600; i++ {
		b.Write(tsPTS(0x100, int64(i)*90000))
	}
	payload := b.String()
	if len(payload) <= int(probePrefixBytes) {
		t.Fatalf("el payload de prueba debe superar la muestra: %d", len(payload))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp2t")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Transport.AllowLoopback = true
	spy := &spyProber{ok: true}
	v := newValidator(cfg, routerFetcher{remote: testTransport(cfg)})
	v.prober = spy

	ch := contract.Channel{URL: srv.URL + "/live.ts"}
	var ev []contract.Evidence
	var warns []contract.Warning
	add := func(contract.Level, bool, string, string) {}
	if err := v.inspectDirect(context.Background(), &ch, &ev, &warns, add,
		srv.URL+"/live.ts", []byte(payload[:2048]), func() {}); err != nil {
		t.Fatalf("inspectDirect: %v", err)
	}
	if len(spy.got) != 1 {
		t.Fatalf("invocaciones de L4: %d", len(spy.got))
	}
	for _, e := range ev {
		if e.Code == "probe.no_input" {
			t.Fatalf("la muestra truncada se trató como fallo: %#v", ev)
		}
	}
	if got := len(spy.sizes[0]); int64(got) != probePrefixBytes {
		t.Errorf("muestra entregada a L4: %d bytes, se esperaban %d", got, probePrefixBytes)
	}
}

// mapFetcher entrega cuerpos por URL. Permite ejercitar un manifiesto DASH sin red.
type mapFetcher map[string][]byte

func (m mapFetcher) Get(_ context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	body, ok := m[req.URL]
	if !ok {
		return nil, apperr.New(contract.ClassHTTPStatus, "fetch", "http.404", false, "sin recurso")
	}
	return &contract.FetchResponse{
		Status:   200,
		Header:   http.Header{"Content-Type": {"application/octet-stream"}},
		Body:     io.NopCloser(bytes.NewReader(body)),
		FinalURL: req.URL,
	}, nil
}

// Regresión: inspectDASH reutilizaba la variable `err` (tipo error, no *contract.Error)
// y un *contract.Error nulo en una interfaz error NO es nil. Resultado: todo canal DASH
// quedaba indeterminate aunque el segmento se descargara bien. Este test falla si el
// patrón typed-nil vuelve a introducirse.
func TestInspectDASHRecordsSegmentResourceEvidence(t *testing.T) {
	const manifest = `<?xml version="1.0"?>
<MPD><Period><AdaptationSet><Representation id="v" bandwidth="100">
<SegmentTemplate timescale="1000" initialization="init.m4s" media="seg-$Number$.m4s" startNumber="1">
<SegmentTimeline><S t="0" d="2000" r="1"/></SegmentTimeline>
</SegmentTemplate></Representation></AdaptationSet></Period></MPD>`

	base := "http://stub.test/manifest.mpd"
	fetch := mapFetcher{
		"http://stub.test/init.m4s":  []byte("init"),
		"http://stub.test/seg-1.m4s": []byte("seg-one"),
		"http://stub.test/seg-2.m4s": []byte("seg-two"),
	}
	cfg := config.Default()
	v := newValidator(cfg, fetch)

	var ev []contract.Evidence
	var warns []contract.Warning
	add := func(l contract.Level, ok bool, code, detail string) {
		ev = append(ev, contract.Evidence{Level: l, OK: ok, Code: code, Detail: detail})
	}
	if cerr := v.inspectDASH(context.Background(), &contract.Channel{URL: base}, &ev, &warns, add, base, []byte(manifest), func() {}); cerr != nil {
		t.Fatalf("inspectDASH devolvió error de canal: %v", cerr)
	}

	found := false
	for _, e := range ev {
		if e.Code == "resources.segment" {
			found = true
			if !e.OK {
				t.Fatalf("resources.segment debe ser OK con el segmento accesible: %+v", ev)
			}
		}
	}
	if !found {
		t.Fatalf("no se registró la evidencia resources.segment: %+v", ev)
	}
}

// Regresión GGA: inspect corría la detección sobre `head(data)` con un tope literal
// de 4096 y dejaba sin efecto `limits.sniff_bytes`. Un master HLS cuyo primer
// `#EXT-X-STREAM-INF` cae después del byte 4096 se clasificaba como lista plana
// (`structure.nested_playlist`) y el canal quedaba format_error.
func TestInspectHonorsConfiguredSniffForHLSMaster(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; b.Len() < 6000; i++ {
		b.WriteString("#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"aud\",NAME=\"pista")
		b.WriteString(strconv.Itoa(i))
		b.WriteString("\",URI=\"a")
		b.WriteString(strconv.Itoa(i))
		b.WriteString(".m3u8\"\n")
	}
	if b.Len() <= 4096 {
		t.Fatalf("el fixture debe superar el tope literal de 4096: %d", b.Len())
	}
	b.WriteString("#EXT-X-STREAM-INF:BANDWIDTH=800000,AUDIO=\"aud\"\nv.m3u8\n")

	base := "http://stub.test/master.m3u"
	cfg := config.Default()
	v := newValidator(cfg, mapFetcher{base: []byte(b.String())})

	var ev []contract.Evidence
	var warns []contract.Warning
	cerr, _, _ := v.inspect(context.Background(), &contract.Channel{URL: base}, &ev, &warns, func() {})

	for _, e := range ev {
		if e.Code == "structure.nested_playlist" {
			t.Fatalf("master HLS tratado como lista plana: %+v", ev)
		}
	}
	master := false
	for _, e := range ev {
		if e.Code == "structure.hls_master" {
			master = true
		}
	}
	if !master {
		t.Fatalf("no se detectó el master con el techo configurado: err=%v ev=%+v", cerr, ev)
	}
}

// G-1: localGet ya no inventa un tope de 32 MiB; sin límite explícito falla cerrado.
func TestLocalGetRejectsMissingLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(path, []byte("datos"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Regresión GGA: el tope se valida antes de abrir; si se abriera primero, el
	// retorno temprano filtraría un descriptor por llamada.
	before := openFDs(t)
	for i := 0; i < 256; i++ {
		if _, err := localGet(contract.FetchRequest{URL: path, MaxBytes: 0}); err == nil {
			t.Fatal("localGet sin MaxBytes debe fallar")
		}
	}
	if after := openFDs(t); after > before {
		t.Fatalf("fuga de descriptores: %d → %d", before, after)
	}
	_, err := localGet(contract.FetchRequest{URL: path, MaxBytes: 0})
	if err == nil {
		t.Fatal("localGet sin MaxBytes debe fallar")
	}
	ce := apperr.AsError(err)
	if ce == nil || ce.Code != "limit.missing" {
		t.Fatalf("error = %#v", err)
	}
	resp, err := localGet(contract.FetchRequest{URL: path, MaxBytes: 3})
	if err != nil {
		t.Fatalf("con tope explícito: %v", err)
	}
	data, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(data) != "dat" {
		t.Fatalf("lectura acotada = %q", data)
	}
}

func openFDs(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Skipf("sin /proc/self/fd: %v", err)
	}
	return len(entries)
}

// runValidate ejecuta el flujo real de validación con el prober simulado y
// reintentos cortos para pruebas deterministas sin ffprobe.
func runValidate(t *testing.T, fetch contract.Fetcher, url string) contract.Verdict {
	t.Helper()
	cfg := config.Default()
	cfg.Retry.Base = config.Duration(time.Millisecond)
	cfg.Retry.Cap = config.Duration(time.Millisecond)
	v := newValidator(cfg, fetch)
	v.prober = &spyProber{ok: true}
	return v.validate(context.Background(), contract.Channel{URL: url}, func() {})
}

// failOnceFetcher falla una vez con un error reintentable en target y luego sirve
// los cuerpos de mapFetcher. Permite observar play.segment_retry_recovered.
type failOnceFetcher struct {
	bodies mapFetcher
	target string
	failed bool
}

func (f *failOnceFetcher) Get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	if req.URL == f.target && !f.failed {
		f.failed = true
		return nil, apperr.New(contract.ClassConnect, "fetch", "net.connect", true, "fallo transitorio")
	}
	return f.bodies.Get(ctx, req)
}

func TestPlayVariantDegraded(t *testing.T) {
	const base = "https://hls.example/"
	masterURL := base + "master.m3u8"
	goodMediaURL := base + "good.m3u8"
	badMediaURL := base + "bad.m3u8"
	seg0 := base + "seg0.ts"
	seg1 := base + "seg1.ts"
	body0 := tsBody(0, 45000)
	body1 := tsBody(90000, 135000)
	bandwidth := len(body0) * 8 // coincide con el bitrate medido del primer segmento
	master := fmt.Sprintf("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=%d\ngood.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=%d\nbad.m3u8\n", bandwidth, bandwidth/2)
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"
	bodies := func(withBad bool) mapFetcher {
		m := mapFetcher{
			masterURL:    []byte(master),
			goodMediaURL: []byte(playlist),
			seg0:         body0,
			seg1:         body1,
		}
		if withBad {
			m[badMediaURL] = []byte(playlist)
		}
		return m
	}

	t.Run("otra variante con 404 en media playlist", func(t *testing.T) {
		verdict := runValidate(t, bodies(false), masterURL)
		if verdict.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if got := countWarnings(verdict.Warnings, contract.PlayVariantDegraded); got != 1 {
			t.Fatalf("play.variant_degraded=%d, se esperaba 1: %+v", got, verdict.Warnings)
		}
		for _, w := range verdict.Warnings {
			if w.Code == contract.PlayVariantDegraded && w.Level != contract.LevelAdvance {
				t.Fatalf("nivel de la advertencia=%v, se esperaba L5", w.Level)
			}
		}
	})

	t.Run("ambas variantes sanas", func(t *testing.T) {
		verdict := runValidate(t, bodies(true), masterURL)
		if verdict.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if hasWarning(verdict.Warnings, contract.PlayVariantDegraded) {
			t.Fatalf("no debía emitirse play.variant_degraded: %+v", verdict.Warnings)
		}
	})
}

func TestPlaySegmentRetryRecovered(t *testing.T) {
	const base = "https://hls.example/"
	manifestURL := base + "index.m3u8"
	seg0 := base + "seg0.ts"
	seg1 := base + "seg1.ts"
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"
	bodies := func() mapFetcher {
		return mapFetcher{
			manifestURL: []byte(playlist),
			seg0:        tsBody(0, 45000),
			seg1:        tsBody(90000, 135000),
		}
	}

	t.Run("primer segmento falla una vez y luego responde", func(t *testing.T) {
		fetch := &failOnceFetcher{bodies: bodies(), target: seg0}
		verdict := runValidate(t, fetch, manifestURL)
		if verdict.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if got := countWarnings(verdict.Warnings, contract.PlaySegmentRetryRecover); got != 1 {
			t.Fatalf("play.segment_retry_recovered=%d, se esperaba 1: %+v", got, verdict.Warnings)
		}
		for _, w := range verdict.Warnings {
			if w.Code == contract.PlaySegmentRetryRecover && w.Level != contract.LevelResources {
				t.Fatalf("nivel de la advertencia=%v, se esperaba L3", w.Level)
			}
		}
	})

	t.Run("sin fallo transitorio", func(t *testing.T) {
		verdict := runValidate(t, bodies(), manifestURL)
		if verdict.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if hasWarning(verdict.Warnings, contract.PlaySegmentRetryRecover) {
			t.Fatalf("no debía emitirse play.segment_retry_recovered: %+v", verdict.Warnings)
		}
	})
}

func TestPlayLiveEdgeShort(t *testing.T) {
	const base = "https://hls.example/"
	manifestURL := base + "live.m3u8"
	seg0 := base + "seg0.ts"
	seg1 := base + "seg1.ts"
	seg2 := base + "seg2.ts"
	two := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n"
	three := two + "#EXTINF:1.0,\nseg2.ts\n"
	bodies := func(playlist string) mapFetcher {
		return mapFetcher{
			manifestURL: []byte(playlist),
			seg0:        tsBody(0, 45000),
			seg1:        tsBody(90000, 135000),
			seg2:        tsBody(180000, 225000),
		}
	}

	t.Run("playlist viva con 2 segmentos de target 1s", func(t *testing.T) {
		verdict := runValidate(t, bodies(two), manifestURL)
		if verdict.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if got := countWarnings(verdict.Warnings, contract.PlayLiveEdgeShort); got != 1 {
			t.Fatalf("play.live_edge_short=%d, se esperaba 1: %+v", got, verdict.Warnings)
		}
		for _, w := range verdict.Warnings {
			if w.Code == contract.PlayLiveEdgeShort && w.Level != contract.LevelStructure {
				t.Fatalf("nivel de la advertencia=%v, se esperaba L2", w.Level)
			}
		}
	})

	t.Run("playlist viva con 3 segmentos alcanza 3x target", func(t *testing.T) {
		verdict := runValidate(t, bodies(three), manifestURL)
		if verdict.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if hasWarning(verdict.Warnings, contract.PlayLiveEdgeShort) {
			t.Fatalf("no debía emitirse play.live_edge_short: %+v", verdict.Warnings)
		}
	})
}

func TestPlayBitrateDeviation(t *testing.T) {
	const base = "https://hls.example/"
	masterURL := base + "master.m3u8"
	mediaURL := base + "media.m3u8"
	seg0 := base + "seg0.ts"
	seg1 := base + "seg1.ts"
	body0 := tsBody(0, 45000)
	body1 := tsBody(90000, 135000)
	playlist := "#EXTM3U\n#EXT-X-TARGETDURATION:1\n#EXTINF:1.0,\nseg0.ts\n#EXTINF:1.0,\nseg1.ts\n#EXT-X-ENDLIST\n"
	actualBps := len(body0) * 8 // primer segmento de 1 s.
	master := func(bandwidth int) string {
		return fmt.Sprintf("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=%d\nmedia.m3u8\n", bandwidth)
	}
	bodies := func(bandwidth int) mapFetcher {
		return mapFetcher{
			masterURL: []byte(master(bandwidth)),
			mediaURL:  []byte(playlist),
			seg0:      body0,
			seg1:      body1,
		}
	}

	t.Run("BANDWIDTH declara 10x el bitrate medido", func(t *testing.T) {
		verdict := runValidate(t, bodies(actualBps*10), masterURL)
		if verdict.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if got := countWarnings(verdict.Warnings, contract.PlayBitrateDeviation); got != 1 {
			t.Fatalf("play.bitrate_deviation=%d, se esperaba 1: %+v", got, verdict.Warnings)
		}
		for _, w := range verdict.Warnings {
			if w.Code == contract.PlayBitrateDeviation && w.Level != contract.LevelProbe {
				t.Fatalf("nivel de la advertencia=%v, se esperaba L4", w.Level)
			}
		}
	})

	t.Run("BANDWIDTH coincide con el bitrate medido", func(t *testing.T) {
		verdict := runValidate(t, bodies(actualBps), masterURL)
		if verdict.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if hasWarning(verdict.Warnings, contract.PlayBitrateDeviation) {
			t.Fatalf("no debía emitirse play.bitrate_deviation: %+v", verdict.Warnings)
		}
	})
}

// ─── fixtures fMP4 mínimos para DASH ──────────────────────────────────────────

// appBox arma una caja ISO BMFF con longitud de 32 bits.
func appBox(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(len(out)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func appTFDT(base uint32) []byte {
	p := make([]byte, 8)
	binary.BigEndian.PutUint32(p[0:4], 0) // versión 0
	binary.BigEndian.PutUint32(p[4:8], base)
	return appBox("tfdt", p)
}

func appTFHD(track uint32) []byte {
	p := make([]byte, 8)
	binary.BigEndian.PutUint32(p[0:4], 0)
	binary.BigEndian.PutUint32(p[4:8], track)
	return appBox("tfhd", p)
}

// appFMP4Init reproduce moov → trak → mdia → mdhd con timescale 90000.
func appFMP4Init() []byte {
	tkhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(tkhdPayload[12:16], 1)
	mdhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(mdhdPayload[12:16], 90000)
	trak := appBox("trak", append(appBox("tkhd", tkhdPayload), appBox("mdia", appBox("mdhd", mdhdPayload))...))
	return appBox("moov", trak)
}

func appFMP4Segment(base uint32) []byte {
	traf := appBox("traf", append(appTFHD(1), appTFDT(base)...))
	return appBox("moof", traf)
}

func TestPlayBitrateDeviationDASH(t *testing.T) {
	const base = "https://dash.example/"
	manifestURL := base + "manifest.mpd"
	initURL := base + "init.m4s"
	seg1URL := base + "seg-1.m4s"
	seg2URL := base + "seg-2.m4s"
	init := appFMP4Init()
	seg1 := appFMP4Segment(0)
	seg2 := appFMP4Segment(180000) // 2 s con timescale 90000
	actualBps := len(seg1) * 8 / 2
	manifest := func(bandwidth int) string {
		return fmt.Sprintf(`<?xml version="1.0"?>
<MPD><Period><AdaptationSet mimeType="video/mp4"><Representation id="v" bandwidth="%d">
<SegmentTemplate timescale="1000" initialization="init.m4s" media="seg-$Number$.m4s" startNumber="1">
<SegmentTimeline><S t="0" d="2000" r="1"/></SegmentTimeline>
</SegmentTemplate></Representation></AdaptationSet></Period></MPD>`, bandwidth)
	}
	bodies := func(bandwidth int) mapFetcher {
		return mapFetcher{
			manifestURL: []byte(manifest(bandwidth)),
			initURL:     init,
			seg1URL:     seg1,
			seg2URL:     seg2,
		}
	}

	t.Run("@bandwidth declara 10x el bitrate medido", func(t *testing.T) {
		verdict := runValidate(t, bodies(actualBps*10), manifestURL)
		if verdict.State != contract.StateFunctionalWithWarnings {
			t.Fatalf("estado=%s, se esperaba functional_with_warnings; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if got := countWarnings(verdict.Warnings, contract.PlayBitrateDeviation); got != 1 {
			t.Fatalf("play.bitrate_deviation=%d, se esperaba 1: %+v", got, verdict.Warnings)
		}
	})

	t.Run("@bandwidth coincide con el bitrate medido", func(t *testing.T) {
		verdict := runValidate(t, bodies(actualBps), manifestURL)
		if verdict.State != contract.StateFunctional {
			t.Fatalf("estado=%s, se esperaba functional; ev=%+v warns=%+v",
				verdict.State, verdict.Evidence, verdict.Warnings)
		}
		if hasWarning(verdict.Warnings, contract.PlayBitrateDeviation) {
			t.Fatalf("no debía emitirse play.bitrate_deviation: %+v", verdict.Warnings)
		}
	})
}

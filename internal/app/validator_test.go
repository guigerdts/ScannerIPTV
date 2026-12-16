package app

import (
	"bytes"
	"context"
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
		data, _, _, _, cerr = v.getSniff(context.Background(), srv.URL, &contract.Channel{URL: srv.URL}, sniffBytes)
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

// Regresión CRÍTICO-1: un salto de timestamps declarado por el manifiesto no es un
// gap no explicado. Se mide el segmento posterior al salto y se emite la advertencia
// play.timestamp_discontinuity (doc 02 §1.1).
func TestL5SegmentsDeclaredDiscontinuity(t *testing.T) {
	var b strings.Builder
	b.Write(tsPTS(0x100, 0))
	b.Write(tsPTS(0x100, 90000)) // 1 s de avance dentro del segmento posterior
	cfg := config.Default()
	v := newValidator(cfg, stubFetcher{body: []byte(b.String())})

	segs := []hls.Segment{
		{URI: "http://example.test/seg0.ts"},
		{URI: "http://example.test/seg1.ts", Discontinuity: true},
	}
	var ev []contract.Evidence
	var warns []contract.Warning
	ch := contract.Channel{URL: "http://example.test/index.m3u8"}
	v.l5Segments(context.Background(), &ch, "", segs, 2*time.Second, &ev, &warns)

	if !classify.HasLevel(ev, contract.LevelAdvance, true) {
		t.Fatalf("se esperaba evidencia de avance correcta, evidencia: %+v", ev)
	}
	if !hasWarning(warns, contract.PlayTimestampDiscont) {
		t.Fatalf("faltó play.timestamp_discontinuity en %+v", warns)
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
	v.l4Bytes(context.Background(), []byte("datos"), &ev)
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

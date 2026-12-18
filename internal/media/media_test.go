package media

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// fakeFetcher entrega un cuerpo fijo sin red.
type fakeFetcher struct {
	body []byte
	err  error
}

func (f fakeFetcher) Get(context.Context, contract.FetchRequest) (*contract.FetchResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &contract.FetchResponse{
		Status:   200,
		Header:   map[string][]string{"Content-Type": {"video/mp2t"}},
		Body:     io.NopCloser(strings.NewReader(string(f.body))),
		FinalURL: "http://example.test/x",
	}, nil
}

// tsPacket construye un paquete TS con un PES que lleva solo PTS.
func tsPacket(pid int, pts int64) []byte {
	p := make([]byte, tsPacketSize)
	p[0] = 0x47
	p[1] = byte(pid>>8)&0x1f | 0x40
	p[2] = byte(pid)
	p[3] = 0x10 // solo payload
	p[4], p[5], p[6] = 0, 0, 1
	p[7] = 0xE0
	p[8], p[9] = 0, 0
	p[10] = 0x80 // flags1: datos válidos
	p[11] = 0x80 // flags2: PTS presente, sin DTS
	p[12] = 0x05
	p[13] = byte(0x21 | ((pts>>30)&0x7)<<1)
	p[14] = byte(pts >> 22)
	p[15] = byte((pts>>14)&0xFE) | 1
	p[16] = byte(pts >> 7)
	p[17] = byte((pts<<1)&0xFE) | 1
	return p
}

func TestMeasureTSAdvances(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 30; i++ {
		b.Write(tsPacket(0x100, int64(i)*3600))
	}
	ar := NewAdvanceReader(Settings{
		Fetcher:      fakeFetcher{body: []byte(b.String())},
		MaxUnits:     10,
		MaxMediaSpan: time.Second,
	})
	adv, _, err := ar.Measure(context.Background(), contract.Channel{URL: "http://example.test/s.ts"}, contract.Budget{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if adv.Units < 10 {
		t.Errorf("unidades: %d", adv.Units)
	}
	if span := adv.MediaEnd - adv.MediaStart; span < time.Second {
		t.Errorf("span: %v", span)
	}
	if adv.Gaps != 0 {
		t.Errorf("gaps: %d", adv.Gaps)
	}
	if !adv.Continuous {
		t.Error("TS es continuo")
	}
	if !adv.Satisfies(10, time.Second, 0) {
		t.Error("debía satisfacer L5")
	}
}

func TestMeasureTSDetectsGap(t *testing.T) {
	var b strings.Builder
	pts := []int64{0, 3600, 7200, 900000}
	for _, p := range pts {
		b.Write(tsPacket(0x100, p))
	}
	ar := NewAdvanceReader(Settings{Fetcher: fakeFetcher{body: []byte(b.String())}})
	adv, _, err := ar.Measure(context.Background(), contract.Channel{URL: "http://example.test/s.ts"}, contract.Budget{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if adv.Gaps == 0 {
		t.Error("salto de 10s debía contar como discontinuidad")
	}
	// Una discontinuidad no explicada, por sí sola, impide el éxito de L5
	// (doc 02 §1.1). Solo una discontinuidad declarada por el manifiesto se mide
	// aparte y se reporta como advertencia de reproducción.
	if adv.Satisfies(1, time.Second, 0) {
		t.Errorf("una discontinuidad no explicada no debe satisfacer L5: %#v", adv)
	}
}

func TestMeasureUnknownContainerYieldsNoAdvance(t *testing.T) {
	ar := NewAdvanceReader(Settings{Fetcher: fakeFetcher{body: []byte("texto plano sin timestamps")}})
	adv, _, err := ar.Measure(context.Background(), contract.Channel{URL: "http://example.test/x"}, contract.Budget{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if adv.Units != 0 || adv.Satisfies(1, time.Second, 0) {
		t.Errorf("no debe inventar avance: %#v", adv)
	}
}

func box(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	binary.BigEndian.PutUint32(out[0:4], uint32(8+len(payload)))
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func fullBox(payload []byte) []byte {
	return append([]byte{0, 0, 0, 0}, payload...)
}

func tfdtBox(base uint32) []byte {
	p := make([]byte, 8)
	binary.BigEndian.PutUint32(p[0:4], 0) // version 0
	binary.BigEndian.PutUint32(p[4:8], base)
	return box("tfdt", p)
}

func tfhdBox(track uint32) []byte {
	p := make([]byte, 8)
	binary.BigEndian.PutUint32(p[0:4], 0)
	binary.BigEndian.PutUint32(p[4:8], track)
	return box("tfhd", p)
}

// buildFMP4 reproduce la estructura real de ISO BMFF: el mdhd (timescale) vive dentro
// de trak → mdia, nunca como hijo directo de trak. Un fixture con el mdhd colgando de
// trak ocultaba el defecto que hacía que todo fMP4/DASH quedara indeterminado.
func buildFMP4() []byte {
	tkhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(tkhdPayload[12:16], 1)
	tkhd := box("tkhd", tkhdPayload)
	mdhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(mdhdPayload[12:16], 90000)
	mdhd := box("mdhd", mdhdPayload)
	mdia := box("mdia", mdhd)
	trak := box("trak", append(tkhd, mdia...))
	moov := box("moov", trak)

	var out []byte
	out = append(out, moov...)
	for i := 0; i < 5; i++ {
		traf := box("traf", append(tfhdBox(1), tfdtBox(uint32(i*90000))...))
		out = append(out, box("moof", traf)...)
	}
	return out
}

func TestMeasureFMP4Advances(t *testing.T) {
	ar := NewAdvanceReader(Settings{Fetcher: fakeFetcher{body: buildFMP4()}, MaxUnits: 3, MaxMediaSpan: time.Second})
	adv, _, err := ar.Measure(context.Background(), contract.Channel{URL: "http://example.test/s.mp4"}, contract.Budget{MaxBytes: 1 << 20})
	if err != nil {
		t.Fatalf("Measure: %v", err)
	}
	if adv.Units != 5 {
		t.Errorf("unidades: %d", adv.Units)
	}
	if span := adv.MediaEnd - adv.MediaStart; span != 4*time.Second {
		t.Errorf("span: %v", span)
	}
	if adv.Gaps != 0 {
		t.Errorf("gaps: %d", adv.Gaps)
	}
}

// TestParseMoovTimescalesRequiresMDIA fija explícitamente que el timescale se descubre
// en trak → mdia → mdhd. Si un refactor volviera a buscar el mdhd solo como hijo directo
// de trak, este test falla aunque el fixture antiguo ya no exista.
func TestParseMoovTimescalesRequiresMDIA(t *testing.T) {
	mdhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(mdhdPayload[12:16], 48000)
	tkhdPayload := make([]byte, 16)
	binary.BigEndian.PutUint32(tkhdPayload[12:16], 7)
	trak := box("trak", append(box("tkhd", tkhdPayload), box("mdia", box("mdhd", mdhdPayload))...))
	moov := box("moov", trak)

	got := map[uint32]uint32{}
	parseMoovTimescales(moov[8:], got) // parseMoovTimescales recibe el cuerpo del moov
	if got[7] != 48000 {
		t.Fatalf("timescale del track 7 = %d, se esperaba 48000 (mdhd dentro de mdia): %v", got[7], got)
	}

	// Un mdhd colgando directamente de trak no es una estructura válida: no debe
	// registrarse ningún timescale.
	bad := box("moov", box("trak", append(box("tkhd", tkhdPayload), box("mdhd", mdhdPayload)...)))
	gotBad := map[uint32]uint32{}
	parseMoovTimescales(bad[8:], gotBad)
	if _, ok := gotBad[7]; ok {
		t.Fatalf("un mdhd fuera de mdia no debe asociarse al track: %v", gotBad)
	}
}

func TestProbeRealMediaIfAvailable(t *testing.T) {
	if testing.Short() {
		t.Skip("integración de ffprobe")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe no disponible en el entorno")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg no disponible para generar la muestra")
	}
	dir := t.TempDir()
	media := filepath.Join(dir, "sample.ts")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=64x64:rate=10:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1", "-c:v", "mpeg2video", "-c:a", "mp2", "-f", "mpegts", media)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("no se pudo generar la muestra: %v %s", err, out)
	}
	if _, err := os.Stat(media); err != nil {
		t.Fatalf("muestra ausente: %v", err)
	}

	p := NewProber(Settings{Binary: ffprobe, MaxProcs: 1, Timeout: 10 * time.Second})
	res, err := p.Probe(context.Background(), contract.ProbeRequest{File: media}, contract.Budget{MaxDuration: 10 * time.Second})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(res.Tracks) < 2 {
		t.Fatalf("pistas: %#v", res.Tracks)
	}
	var video, audio bool
	for _, tr := range res.Tracks {
		switch tr.Type {
		case "video":
			video = true
		case "audio":
			audio = true
		}
	}
	if !video || !audio {
		t.Errorf("pistas esperadas video+audio: %#v", res.Tracks)
	}
	if res.Level != contract.LevelProbe {
		t.Errorf("nivel: %s", res.Level)
	}
}

func TestProbeMissingBinaryFailsTyped(t *testing.T) {
	p := NewProber(Settings{Binary: "/no/existe/ffprobe", MaxProcs: 1})
	_, err := p.Probe(context.Background(), contract.ProbeRequest{File: filepath.Join(t.TempDir(), "ausente.ts")}, contract.Budget{MaxDuration: time.Second})
	if err == nil {
		t.Fatal("debía fallar")
	}
	var ce *contract.Error
	if !errors.As(err, &ce) {
		t.Fatalf("sin error tipado: %T", err)
	}
}

// Barrera SSRF: ffprobe nunca recibe una URL. Cualquier entrada con esquema se rechaza
// antes de crear el proceso, así que el binario no puede conectarse a un destino
// interno, seguir redirecciones ni pedir recursos secundarios de un manifiesto.
func TestProbeRejectsManifestContent(t *testing.T) {
	// Un cuerpo descargado que es un manifiesto no debe llegar a ffprobe: si lo
	// interpretara como HLS/DASH podría pedir recursos secundarios remotos.
	p := NewProber(Settings{Binary: "ffprobe-que-no-existe", MaxProcs: 1})
	cases := map[string]string{
		"hls":       "#EXTM3U\n#EXT-X-KEY:URI=\"http://10.0.0.1/k\"\n#EXTINF:2,\nseg.ts\n",
		"hls_media": "#EXT-X-TARGETDURATION:2\n#EXTINF:2,\nseg.ts\n",
		"mpd":       "<?xml version=\"1.0\"?><MPD><BaseURL>http://10.0.0.1/</BaseURL></MPD>",
		"bom":       "\ufeff#EXTM3U\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "seg.bin")
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := p.Probe(context.Background(), contract.ProbeRequest{File: path}, contract.Budget{MaxDuration: time.Second})
			ce := apperr.AsError(err)
			if ce == nil || ce.Code != "probe.remote_input_rejected" {
				t.Fatalf("se esperaba probe.remote_input_rejected, fue %v", err)
			}
		})
	}
}

func TestFileLooksLikeManifestDistinguishesMedia(t *testing.T) {
	ts := filepath.Join(t.TempDir(), "segment.ts")
	if err := os.WriteFile(ts, []byte{0x47, 0x40, 0x00, 0x10}, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := fileLooksLikeManifest(ts); err != nil || got {
		t.Fatalf("un segmento TS no es manifiesto: got=%v err=%v", got, err)
	}
}

func TestProberDefaultOutputBytes(t *testing.T) {
	if got := (Settings{}).withDefaults().OutputBytes; got != 256<<10 {
		t.Fatalf("default probe output: %d", got)
	}
	if got := (Settings{OutputBytes: 1234}).withDefaults().OutputBytes; got != 1234 {
		t.Fatalf("probe output configurado ignorado: %d", got)
	}
}

func TestProbeRejectsRemoteInput(t *testing.T) {
	p := NewProber(Settings{Binary: "ffprobe-que-no-existe", MaxProcs: 1})
	for _, in := range []string{
		"http://169.254.169.254/latest/meta-data",
		"https://example.test/master.m3u8",
		"ftp://example.test/x",
		"file:///etc/passwd",
	} {
		_, err := p.Probe(context.Background(), contract.ProbeRequest{File: in}, contract.Budget{MaxDuration: time.Second})
		ce := apperr.AsError(err)
		if ce == nil {
			t.Fatalf("%s: se esperaba error tipado", in)
		}
		if ce.Code != "probe.remote_input_rejected" {
			t.Errorf("%s: código %q, se esperaba probe.remote_input_rejected", in, ce.Code)
		}
		if ce.Class != contract.ClassInternal {
			t.Errorf("%s: clase %s", in, ce.Class)
		}
	}
}

// Una entrada vacía o inexistente no es una URL: se informa como falta de entrada.
func TestProbeRejectsMissingInput(t *testing.T) {
	p := NewProber(Settings{Binary: "ffprobe-que-no-existe", MaxProcs: 1})
	for _, in := range []string{"", "   ", filepath.Join(t.TempDir(), "nada.ts")} {
		_, err := p.Probe(context.Background(), contract.ProbeRequest{File: in}, contract.Budget{MaxDuration: time.Second})
		ce := apperr.AsError(err)
		if ce == nil || ce.Code != "probe.no_input" {
			t.Fatalf("%q: se esperaba probe.no_input, llegó %#v", in, ce)
		}
	}
}

// ─── DEF-03: writers acotados, métrica por pista y formas JSON ───────────────

// fakeProbe escribe un script ejecutable que simula a ffprobe en pruebas
// deterministas: sin red ni ffprobe real. Recibe el JSON de stdout y el tamaño
// de stderr (relleno 'x').
func fakeProbe(t *testing.T, stdout string, stderrBytes int, exitCode int) string {
	t.Helper()
	dir := t.TempDir()
	outPath := filepath.Join(dir, "stdout.json")
	if err := os.WriteFile(outPath, []byte(stdout), 0o600); err != nil {
		t.Fatal(err)
	}
	errPath := filepath.Join(dir, "stderr.txt")
	if stderrBytes > 0 {
		if err := os.WriteFile(errPath, []byte(strings.Repeat("x", stderrBytes)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	script := "#!/bin/sh\ncat '" + errPath + "' >&2 2>/dev/null\ncat '" + outPath + "'\n"
	if exitCode != 0 {
		script += "exit " + strconv.Itoa(exitCode) + "\n"
	}
	bin := filepath.Join(dir, "ffprobe-fake")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func probeInputFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "input.bin")
	if err := os.WriteFile(path, []byte("contenido de media local sin firma de manifiesto"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// CA-01/S5: el escritor de stderr acepta la escritura completa aunque supere el
// búfer retenido, no corta la escritura y nunca hace fallar el proceso. El exceso
// de stderr no cambia el resultado respecto de un stderr pequeño.
func TestBoundedWriterAndStderrOver4KiB(t *testing.T) {
	// Unidad: stdout/stderr aceptan escritura completa y marcan truncamiento sin
	// devolver escritura corta.
	stderr := &boundedWriter{remaining: stderrRetainBytes}
	payload := strings.Repeat("e", 4532)
	if n, err := stderr.Write([]byte(payload)); err != nil || n != len(payload) {
		t.Fatalf("stderr.Write=(%d,%v), debía aceptar todo", n, err)
	}
	if !stderr.truncated || stderr.w.Len() != stderrRetainBytes {
		t.Fatalf("stderr retuvo %d bytes, truncated=%v", stderr.w.Len(), stderr.truncated)
	}
	stdout := &boundedWriter{remaining: 10}
	if n, err := stdout.Write([]byte("0123456789abc")); err != nil || n != 13 {
		t.Fatalf("stdout.Write=(%d,%v), debía aceptar todo", n, err)
	}
	if !stdout.truncated || stdout.w.Len() != 10 {
		t.Fatalf("stdout retuvo %d bytes, truncated=%v", stdout.w.Len(), stdout.truncated)
	}

	// Integración con el Prober: mismo JSON con stderr de 4.532 bytes y con stderr
	// mínimo produce el mismo resultado, sin probe.failed ni escritura corta.
	metricJSON := `{"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}],` +
		`"packets_and_frames":[` +
		`{"type":"packet","stream_index":0,"pts_time":"0.000000","flags":"K__"},` +
		`{"type":"packet","stream_index":0,"pts_time":"0.040000","flags":"K__"},` +
		`{"type":"frame","stream_index":0,"pts_time":"0.000000"},` +
		`{"type":"frame","stream_index":0,"pts_time":"0.040000"}]}`
	input := probeInputFile(t)
	for _, stderrSize := range []int{4532, 100} {
		p := NewProber(Settings{Binary: fakeProbe(t, metricJSON, stderrSize, 0), MaxProcs: 1, Timeout: 2 * time.Second})
		res, err := p.Probe(context.Background(), contract.ProbeRequest{File: input}, contract.Budget{MaxDuration: 2 * time.Second})
		if err != nil {
			t.Fatalf("stderr=%d: Probe falló: %v", stderrSize, err)
		}
		if res.OutputTruncated {
			t.Fatalf("stderr=%d: stdout no debía truncarse", stderrSize)
		}
		if !res.DecodeMetricAvailable || len(res.TrackDecode) != 1 {
			t.Fatalf("stderr=%d: métrica ausente: %+v", stderrSize, res)
		}
		tr := res.TrackDecode[0]
		if tr.Units != 2 || tr.Frames != 2 || tr.Errors != 0 {
			t.Fatalf("stderr=%d: métrica=%+v, se esperaba U=2 F=2 E=0", stderrSize, tr)
		}
	}
}

// CA-02/S5: un exceso de stdout marca OutputTruncated, no parsea JSON parcial y
// no produce ClassFormat ni pistas parciales.
func TestProbeStdoutOverOutputBytesTruncates(t *testing.T) {
	validJSON := `{"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}],` +
		`"packets_and_frames":[{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
		`{"type":"frame","stream_index":0,"pts_time":"0.0"}]}`
	p := NewProber(Settings{Binary: fakeProbe(t, validJSON, 0, 0), MaxProcs: 1, Timeout: 2 * time.Second, OutputBytes: 40})
	res, err := p.Probe(context.Background(), contract.ProbeRequest{File: probeInputFile(t)}, contract.Budget{MaxDuration: 2 * time.Second})
	if err != nil {
		t.Fatalf("un exceso de stdout es límite de recursos, no ClassFormat: %v", err)
	}
	if !res.OutputTruncated {
		t.Fatal("OutputTruncated debía ser true")
	}
	if len(res.Tracks) != 0 || len(res.TrackDecode) != 0 || res.DecodeMetricAvailable {
		t.Fatalf("no debía usar JSON ni pistas parciales: %+v", res)
	}
	if res.Level != contract.LevelProbe {
		t.Fatalf("nivel=%s, se esperaba probe", res.Level)
	}
}

// helper: parsea un JSON de ffprobe como lo haría Probe (sin proceso externo).
func parseJSONTracks(t *testing.T, raw string) ([]contract.ProbeTrackDecode, bool) {
	t.Helper()
	var out probeJSON
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatalf("JSON inválido en la prueba: %v", err)
	}
	return parseTrackDecode(out)
}

// CA-07: packets_and_frames tiene preferencia; packets/frames separados solo si
// están ambos; sin forma reconocible la métrica queda no disponible (sin E=0).
func TestParseTrackDecodeJSONForms(t *testing.T) {
	streams := `"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}]`
	one := func(tr []contract.ProbeTrackDecode, ok bool) {
		t.Helper()
		if !ok || len(tr) != 1 {
			t.Fatalf("métrica: %+v ok=%v", tr, ok)
		}
	}
	tr, ok := parseJSONTracks(t, `{`+streams+`,"packets_and_frames":[`+
		`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},{"type":"frame","stream_index":0,"pts_time":"0.0"}]}`)
	one(tr, ok)
	if tr[0].Units != 1 || tr[0].Frames != 1 || tr[0].Errors != 0 {
		t.Fatalf("packets_and_frames: %+v", tr[0])
	}

	tr, ok = parseJSONTracks(t, `{`+streams+`,"packets":[{"stream_index":0,"pts_time":"0.0","flags":"K__"}],`+
		`"frames":[{"stream_index":0,"pts_time":"0.0"}]}`)
	one(tr, ok)
	if tr[0].Units != 1 || tr[0].Frames != 1 || tr[0].Errors != 0 {
		t.Fatalf("packets/frames: %+v", tr[0])
	}

	// Preferencia de packets_and_frames sobre las formas separadas.
	tr, ok = parseJSONTracks(t, `{`+streams+`,"packets_and_frames":[`+
		`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},{"type":"frame","stream_index":0,"pts_time":"0.0"}],`+
		`"packets":[{"stream_index":0,"pts_time":"0.0","flags":"K__"},{"stream_index":0,"pts_time":"0.04","flags":"K__"}]}`)
	one(tr, ok)
	if tr[0].Units != 1 {
		t.Fatalf("debía preferir packets_and_frames: %+v", tr[0])
	}

	// Solo una de las dos formas separadas: no reconocida.
	if tr, ok := parseJSONTracks(t, `{`+streams+`,"packets":[{"stream_index":0,"pts_time":"0.0"}]}`); ok || tr != nil {
		t.Fatalf("packets sin frames no es una forma reconocible: %+v ok=%v", tr, ok)
	}
	// JSON válido con streams y sin métrica: no disponible, sin inventar E=0.
	if tr, ok := parseJSONTracks(t, `{`+streams+`}`); ok || tr != nil {
		t.Fatalf("sin forma de métrica: %+v ok=%v", tr, ok)
	}
	// Elementos desconocidos se ignoran.
	tr, ok = parseJSONTracks(t, `{`+streams+`,"packets_and_frames":[`+
		`{"type":"subtitle","stream_index":0,"pts_time":"0.0"},`+
		`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},`+
		`{"type":"frame","stream_index":0,"pts_time":"0.0"}]}`)
	one(tr, ok)
	if tr[0].Units != 1 || tr[0].Errors != 0 {
		t.Fatalf("elemento desconocido afectó la métrica: %+v", tr[0])
	}
}

// CA-05/S6: emparejamiento uno-a-uno con multiplicidad, ordenación conservando
// duplicados, descarte de frames sobrantes, retiro previo de frames de paquetes D
// y tolerancia de 1 ms.
func TestParseTrackDecodeMultiplicityReorderSurplusAndD(t *testing.T) {
	streams := `"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}]`
	cases := []struct {
		name  string
		items string
		units int
		frame int
		errs  int
	}{
		{
			name: "PTS duplicado con un solo frame da E=1",
			items: `{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"1.0"}`,
			units: 2, frame: 1, errs: 1,
		},
		{
			name: "PTS duplicado con dos frames da E=0",
			items: `{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"1.0"},` +
				`{"type":"frame","stream_index":0,"pts_time":"1.0"}`,
			units: 2, frame: 2, errs: 0,
		},
		{
			name: "PTS reordenados con un frame faltante da E=1",
			items: `{"type":"packet","stream_index":0,"pts_time":"2.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"1.0"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0"}`,
			units: 3, frame: 2, errs: 1,
		},
		{
			name: "PTS reordenados sin faltantes da E=0",
			items: `{"type":"packet","stream_index":0,"pts_time":"2.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"2.0"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0"}`,
			units: 2, frame: 2, errs: 0,
		},
		{
			name: "frames sobrantes se descartan y no compensan dos paquetes sin frame",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.04","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.5"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.6"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.7"}`,
			units: 2, frame: 3, errs: 2,
		},
		{
			name: "tolerancia de 1 ms empareja y 10 ms no",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"1.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0005"},` +
				`{"type":"frame","stream_index":0,"pts_time":"1.010"}`,
			units: 2, frame: 2, errs: 1,
		},
		{
			name: "flag D se excluye de U y su frame se retira; E=1 en el computable",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K_D"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0"}`,
			units: 1, frame: 0, errs: 1,
		},
		{
			name: "D sin frame no altera F_t ni cuenta error",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K_D"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.04","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.04"}`,
			units: 1, frame: 1, errs: 0,
		},
		{
			name: "solo un paquete D y su frame: E=0 sin unidades computables",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K_D"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0"}`,
			units: 0, frame: 0, errs: 0,
		},
		{
			name: "frame usa best_effort_timestamp_time si falta pts_time",
			items: `{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"best_effort_timestamp_time":"0.0"}`,
			units: 1, frame: 1, errs: 0,
		},
		{
			name: "PTS no numérico no cuenta como unidad ni como frame",
			items: `{"type":"packet","stream_index":0,"pts_time":"N/A","flags":"K__"},` +
				`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
				`{"type":"frame","stream_index":0,"pts_time":"N/A"},` +
				`{"type":"frame","stream_index":0,"pts_time":"0.0"}`,
			units: 1, frame: 1, errs: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr, ok := parseJSONTracks(t, `{`+streams+`,"packets_and_frames":[`+tc.items+`]}`)
			if !ok || len(tr) != 1 {
				t.Fatalf("métrica: %+v ok=%v", tr, ok)
			}
			if tr[0].Units != tc.units || tr[0].Frames != tc.frame || tr[0].Errors != tc.errs {
				t.Fatalf("U/F/E=%d/%d/%d, se esperaba %d/%d/%d",
					tr[0].Units, tr[0].Frames, tr[0].Errors, tc.units, tc.frame, tc.errs)
			}
		})
	}
}

// CA-07/CA-08: JSON inválido no truncado conserva probe.bad_json; streams sin
// forma de métrica no produce error y deja DecodeMetricAvailable=false. Un
// falso negativo conocido de -err_detect explode (stderr no vacío, E=0) no se
// compensa leyendo stderr: la métrica queda en E=0 y sin advertencia por ratio.
func TestProbeBadJSONMetricUnavailableAndKnownFalseNegative(t *testing.T) {
	input := probeInputFile(t)
	bad := NewProber(Settings{Binary: fakeProbe(t, `{no es json`, 0, 0), MaxProcs: 1, Timeout: 2 * time.Second})
	if _, err := bad.Probe(context.Background(), contract.ProbeRequest{File: input}, contract.Budget{MaxDuration: 2 * time.Second}); err == nil {
		t.Fatal("JSON inválido debía fallar")
	} else if ce := apperr.AsError(err); ce == nil || ce.Code != "probe.bad_json" {
		t.Fatalf("error=%v, se esperaba probe.bad_json", err)
	}

	noMetric := `{"streams":[{"index":0,"codec_type":"video","codec_name":"h264"}]}`
	nm := NewProber(Settings{Binary: fakeProbe(t, noMetric, 0, 0), MaxProcs: 1, Timeout: 2 * time.Second})
	res, err := nm.Probe(context.Background(), contract.ProbeRequest{File: input}, contract.Budget{MaxDuration: 2 * time.Second})
	if err != nil {
		t.Fatalf("métrica no reconocida no es error: %v", err)
	}
	if res.DecodeMetricAvailable || len(res.Tracks) != 1 || len(res.TrackDecode) != 0 {
		t.Fatalf("resultado=%+v, se esperaba métrica no disponible con pistas intactas", res)
	}

	// Falso negativo documentado (O2): stderr con "Warning MVs not available" y
	// E=0. El contrato no lee stderr ni infiere errores: E=0 no prueba ausencia
	// total de errores, solo ausencia de déficits observados en esta muestra.
	falseNeg := `{"streams":[{"index":0,"codec_type":"video","codec_name":"mpeg2video"}],` +
		`"packets_and_frames":[` +
		`{"type":"packet","stream_index":0,"pts_time":"0.0","flags":"K__"},` +
		`{"type":"frame","stream_index":0,"pts_time":"0.0"}]}`
	fn := NewProber(Settings{Binary: fakeProbe(t, falseNeg, 60, 0), MaxProcs: 1, Timeout: 2 * time.Second})
	res, err = fn.Probe(context.Background(), contract.ProbeRequest{File: input}, contract.Budget{MaxDuration: 2 * time.Second})
	if err != nil {
		t.Fatalf("falso negativo: %v", err)
	}
	if !res.DecodeMetricAvailable || len(res.TrackDecode) != 1 {
		t.Fatalf("métrica ausente: %+v", res)
	}
	if res.TrackDecode[0].Errors != 0 {
		t.Fatalf("stderr no debe convertirse en errores: %+v", res.TrackDecode[0])
	}
}

// Integración local real (se omite si no hay ffmpeg/ffprobe): confirma que la
// invocación ampliada produce la métrica por pista sobre un TS generado en el
// momento y que un clip sano no reporta errores en la muestra observada. No
// sustituye las pruebas deterministas de reglas (CA-04/CA-05) ni prueba ausencia
// total de errores (CA-08).
func TestProbeRealMediaDecodeMetricsIfAvailable(t *testing.T) {
	if testing.Short() {
		t.Skip("integración de ffprobe")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe no disponible en el entorno")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg no disponible para generar la muestra")
	}
	dir := t.TempDir()
	sample := filepath.Join(dir, "sample.ts")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi",
		"-i", "testsrc=size=64x64:rate=10:duration=2", "-f", "lavfi",
		"-i", "sine=frequency=440:sample_rate=48000:duration=2",
		"-c:v", "mpeg2video", "-c:a", "mp2", "-f", "mpegts", sample)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("no se pudo generar la muestra: %v %s", err, out)
	}
	p := NewProber(Settings{Binary: ffprobe, MaxProcs: 1, Timeout: 10 * time.Second, DecodeSamplePackets: 50})
	res, err := p.Probe(context.Background(), contract.ProbeRequest{File: sample}, contract.Budget{MaxDuration: 10 * time.Second})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if !res.DecodeMetricAvailable {
		t.Fatalf("métrica no disponible para la salida real de ffprobe: %+v", res)
	}
	seen := map[string]bool{}
	for _, tr := range res.TrackDecode {
		seen[tr.Type] = true
		if tr.Type == "video" && tr.Errors != 0 {
			t.Fatalf("clip sano con errores de video: %+v", tr)
		}
	}
	if !seen["video"] || !seen["audio"] {
		t.Fatalf("faltan pistas A/V en la métrica: %+v", res.TrackDecode)
	}
}

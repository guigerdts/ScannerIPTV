package media

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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

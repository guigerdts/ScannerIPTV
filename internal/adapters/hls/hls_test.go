package hls

import (
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

const masterBase = "https://origin.example.com/live/master.m3u8"

const masterSrc = `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud",NAME="Español",DEFAULT=YES
#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID="aud2",NAME="Inglés"
#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID="sub",NAME="Español"
#EXT-X-STREAM-INF:BANDWIDTH=1280000,CODECS="avc1.4d401f,mp4a.40.2",RESOLUTION=1280x720
v0/index.m3u8
#EXT-X-STREAM-INF:BANDWIDTH=2560000,CODECS="avc1.640028,mp4a.40.2",RESOLUTION="1920x1080"
https://cdn.example.com/v1/index.m3u8?token=AbC%2F123&exp=99
#EXT-X-STREAM-INF:BANDWIDTH=1280000,CODECS="avc1.4d401f,mp4a.40.2",RESOLUTION=1280x720
v2/index.m3u8
`

func TestParseMaster(t *testing.T) {
	m, err := ParseMaster(masterBase, strings.NewReader(masterSrc))
	if err != nil {
		t.Fatalf("parse master: %v", err)
	}
	if len(m.Variants) != 3 {
		t.Fatalf("variantes: %d", len(m.Variants))
	}
	if m.DeclaredTracks != 3 { // 1 video + 2 audio; SUBTITLES no cuenta
		t.Errorf("DeclaredTracks: %d, se esperaba 3", m.DeclaredTracks)
	}

	v0 := m.Variants[0]
	if v0.URI != "https://origin.example.com/live/v0/index.m3u8" {
		t.Errorf("URI relativa resuelta: %q", v0.URI)
	}
	if v0.Bandwidth != 1280000 {
		t.Errorf("BANDWIDTH: %d", v0.Bandwidth)
	}
	if v0.Codecs != "avc1.4d401f,mp4a.40.2" {
		t.Errorf("CODECS con coma entre comillas: %q", v0.Codecs)
	}
	if v0.Resolution != "1280x720" {
		t.Errorf("RESOLUTION: %q", v0.Resolution)
	}

	const absolute = "https://cdn.example.com/v1/index.m3u8?token=AbC%2F123&exp=99"
	if m.Variants[1].URI != absolute {
		t.Errorf("URI absoluta alterada:\n got %q\nwant %q", m.Variants[1].URI, absolute)
	}
	if m.Variants[1].Resolution != "1920x1080" {
		t.Errorf("RESOLUTION comilla: %q", m.Variants[1].Resolution)
	}

	best, ok := m.SelectVariant()
	if !ok || best.URI != absolute {
		t.Fatalf("SelectVariant: %+v ok=%v", best, ok)
	}
}

func TestParseMasterTieKeepsFirst(t *testing.T) {
	src := "#EXTM3U\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=900,CODECS=\"a\"\nbaixa.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=900,CODECS=\"b\"\nprimera.m3u8\n" +
		"#EXT-X-STREAM-INF:BANDWIDTH=500,CODECS=\"c\"\ntercera.m3u8\n"
	m, err := ParseMaster("", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	best, ok := m.SelectVariant()
	if !ok {
		t.Fatal("sin variante seleccionable")
	}
	if best.URI != "baixa.m3u8" {
		t.Errorf("en empate debe ganar la primera: %q", best.URI)
	}
	if _, ok := (Master{}).SelectVariant(); ok {
		t.Error("un master vacío no debe devolver variante")
	}
}

func TestParseMasterErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		code string
	}{
		{"vacío", "", "hls.not_m3u"},
		{"html", "<!doctype html><html><body>404</body></html>", "hls.not_m3u"},
		{"lista m3u", "#EXTM3U\n#EXTINF:-1,Canal\nhttp://h/1\n", "hls.no_stream_inf"},
		{"media playlist", "#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nseg.ts\n", "hls.no_stream_inf"},
		{"stream-inf sin uri", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\n#EXT-X-ENDLIST\n", "hls.no_variants"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseMaster(masterBase, strings.NewReader(tt.src))
			requireFormatError(t, err, tt.code)
		})
	}
}

const mediaBase = "https://origin.example.com/live/index.m3u8"

const mediaSrc = `#EXTM3U
#EXT-X-VERSION:3
stray-sin-extinf.ts
#EXT-X-TARGETDURATION:10
#EXT-X-MEDIA-SEQUENCE:7
#EXT-X-PROGRAM-DATE-TIME:2026-01-01T00:00:00Z
#EXT-X-DISCONTINUITY
#EXTINF:9.009,
seg/0.ts
#EXTINF:10.0,Título con, coma
https://cdn.example.com/abs/1.ts?token=XyZ
#EXT-X-DISCONTINUITY
#EXT-X-EXTRA-TAG:ignorar
#EXTINF:8.5,
seg/2.ts
#EXT-X-ENDLIST
`

func TestParseMedia(t *testing.T) {
	m, err := ParseMedia(mediaBase, strings.NewReader(mediaSrc))
	if err != nil {
		t.Fatalf("parse media: %v", err)
	}
	if m.TargetDuration != 10*time.Second {
		t.Errorf("TargetDuration: %v", m.TargetDuration)
	}
	if m.MediaSequence != 7 {
		t.Errorf("MediaSequence: %d", m.MediaSequence)
	}
	if m.Live {
		t.Error("#EXT-X-ENDLIST debe dejar Live=false")
	}
	if m.DeclaredTracks != 0 {
		t.Errorf("DeclaredTracks sin #EXT-X-MEDIA: %d", m.DeclaredTracks)
	}
	if len(m.Segments) != 3 {
		t.Fatalf("segmentos: %d (la URI sin #EXTINF no cuenta)", len(m.Segments))
	}

	want := []struct {
		uri           string
		duration      time.Duration
		discontinuity bool
		sequence      int
	}{
		{"https://origin.example.com/live/seg/0.ts", 9*time.Second + 9*time.Millisecond, true, 7},
		{"https://cdn.example.com/abs/1.ts?token=XyZ", 10 * time.Second, false, 8},
		{"https://origin.example.com/live/seg/2.ts", 8500 * time.Millisecond, true, 9},
	}
	for i, w := range want {
		got := m.Segments[i]
		if got.URI != w.uri {
			t.Errorf("segmento %d URI: %q, se esperaba %q", i, got.URI, w.uri)
		}
		if got.Duration != w.duration {
			t.Errorf("segmento %d duración: %v, se esperaba %v", i, got.Duration, w.duration)
		}
		if got.Discontinuity != w.discontinuity {
			t.Errorf("segmento %d discontinuidad: %v", i, got.Discontinuity)
		}
		if got.Sequence != w.sequence {
			t.Errorf("segmento %d secuencia: %d, se esperaba %d", i, got.Sequence, w.sequence)
		}
	}
}

func TestParseMediaLiveCRLFAndBOM(t *testing.T) {
	src := "\ufeff#EXTM3U\r\n#EXT-X-TARGETDURATION:6\r\n#EXT-X-MEDIA-SEQUENCE:42\r\n#EXTINF:6.0,\r\nchunk.ts\r\n"
	m, err := ParseMedia("https://h/live/index.m3u8", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !m.Live {
		t.Error("sin #EXT-X-ENDLIST la playlist es en vivo")
	}
	if len(m.Segments) != 1 {
		t.Fatalf("segmentos: %d", len(m.Segments))
	}
	seg := m.Segments[0]
	if seg.Sequence != 42 {
		t.Errorf("secuencia sembrada: %d", seg.Sequence)
	}
	if seg.URI != "https://h/live/chunk.ts" {
		t.Errorf("URI: %q", seg.URI)
	}
	if seg.Duration != 6*time.Second {
		t.Errorf("duración: %v", seg.Duration)
	}
}

func TestDiscontinuitySequenceIsNotADiscontinuity(t *testing.T) {
	src := "#EXTM3U\n" +
		"#EXT-X-TARGETDURATION:10\n" +
		"#EXT-X-DISCONTINUITY-SEQUENCE:4\n" +
		"#EXTINF:10,\na.ts\n"
	m, err := ParseMedia("", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if m.Segments[0].Discontinuity {
		t.Error("#EXT-X-DISCONTINUITY-SEQUENCE no marca el siguiente segmento")
	}
}

func TestParseMediaDeclaredAudioTracks(t *testing.T) {
	src := "#EXTM3U\n" +
		"#EXT-X-MEDIA:TYPE=\"AUDIO\",GROUP-ID=\"a\",NAME=\"es\"\n" +
		"#EXT-X-TARGETDURATION:10\n" +
		"#EXTINF:10,\nseg.ts\n"
	m, err := ParseMedia("", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if m.DeclaredTracks != 1 {
		t.Errorf("DeclaredTracks: %d", m.DeclaredTracks)
	}
	if m.Segments[0].URI != "seg.ts" {
		t.Errorf("sin base la URI relativa se conserva: %q", m.Segments[0].URI)
	}
}

func TestParseMediaErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		code string
	}{
		{"vacío", "", "hls.not_m3u"},
		{"html", "<html><body>error</body></html>", "hls.not_m3u"},
		{"sin target duration", "#EXTM3U\n#EXTINF:10,\nseg.ts\n", "hls.no_target_duration"},
		{"target no numérico", "#EXTM3U\n#EXT-X-TARGETDURATION:diez\n#EXTINF:10,\nseg.ts\n", "hls.no_target_duration"},
		{"sin segmentos", "#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\n", "hls.no_segments"},
		{"master", "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=1\nv.m3u8\n", "hls.no_target_duration"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseMedia(mediaBase, strings.NewReader(tt.src))
			requireFormatError(t, err, tt.code)
		})
	}
}

func requireFormatError(t *testing.T, err error, wantCode string) {
	t.Helper()
	if err == nil {
		t.Fatalf("se esperaba error %q", wantCode)
	}
	ce := apperr.AsError(err)
	if ce == nil {
		t.Fatalf("error sin contract.Error: %v", err)
	}
	if ce.Class != contract.ClassFormat {
		t.Errorf("clase: %s", ce.Class)
	}
	if ce.Retryable {
		t.Error("un error de formato no es reintentable")
	}
	if ce.Code != wantCode {
		t.Errorf("código: %q, se esperaba %q", ce.Code, wantCode)
	}
}

// Regresión CRÍTICO-3: un cifrado declarado convierte el canal en incompatible.
// METHOD=NONE no es DRM.
func TestParseMasterDetectsDRM(t *testing.T) {
	src := `#EXTM3U
#EXT-X-SESSION-KEY:METHOD=AES-128,URI="skd://key"
#EXT-X-STREAM-INF:BANDWIDTH=800000
v0/index.m3u8
`
	m, err := ParseMaster(masterBase, strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse master: %v", err)
	}
	if !m.DRM {
		t.Error("un #EXT-X-SESSION-KEY cifrado debía marcar DRM")
	}
}

func TestParseMasterIgnoresMethodNoneKey(t *testing.T) {
	src := `#EXTM3U
#EXT-X-SESSION-KEY:METHOD=NONE
#EXT-X-STREAM-INF:BANDWIDTH=800000
v0/index.m3u8
`
	m, err := ParseMaster(masterBase, strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse master: %v", err)
	}
	if m.DRM {
		t.Error("METHOD=NONE no es DRM")
	}
}

func TestParseMediaDetectsDRM(t *testing.T) {
	src := `#EXTM3U
#EXT-X-VERSION:3
#EXT-X-TARGETDURATION:2
#EXT-X-KEY:METHOD=AES-128,URI="key.bin"
#EXTINF:2.0,
seg0.ts
#EXTINF:2.0,
seg1.ts
#EXT-X-ENDLIST
`
	md, err := ParseMedia("https://origin.example.com/live/index.m3u8", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse media: %v", err)
	}
	if !md.DRM {
		t.Error("un #EXT-X-KEY cifrado debía marcar DRM")
	}
}

// L4 sobre bytes locales: sin la inicialización de fMP4 (#EXT-X-MAP) un segmento
// suelto no decodifica. La URI se resuelve contra la playlist.
func TestParseMediaReadsInitMap(t *testing.T) {
	src := `#EXTM3U
#EXT-X-VERSION:7
#EXT-X-TARGETDURATION:2
#EXT-X-MAP:URI="init.mp4"
#EXTINF:2.0,
seg0.m4s
#EXTINF:2.0,
seg1.m4s
#EXT-X-ENDLIST
`
	md, err := ParseMedia("https://cdn.example.com/live/index.m3u8", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse media: %v", err)
	}
	if md.Init != "https://cdn.example.com/live/init.mp4" {
		t.Errorf("Init: %q", md.Init)
	}
}

func TestParseMediaWithoutInitMap(t *testing.T) {
	src := `#EXTM3U
#EXT-X-TARGETDURATION:2
#EXTINF:2.0,
seg0.ts
#EXT-X-ENDLIST
`
	md, err := ParseMedia("https://cdn.example.com/live/index.m3u8", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse media: %v", err)
	}
	if md.Init != "" {
		t.Errorf("un TS clásico no declara inicialización: %q", md.Init)
	}
}

package dash

import (
	"strings"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

const manifestBase = "https://cdn.example.com/manifests/movie.mpd"

const templateMPD = `<?xml version="1.0" encoding="utf-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="static">
  <BaseURL>vod/</BaseURL>
  <Period>
    <AdaptationSet mimeType="video/mp4">
      <Representation id="v720" bandwidth="2500000">
        <BaseURL>720/</BaseURL>
        <SegmentTemplate timescale="1000" startNumber="5"
            initialization="$RepresentationID$/init-$Bandwidth$.mp4"
            media="$RepresentationID$/seg-$Number%05d$-$Time$.m4s">
          <SegmentTimeline>
            <S t="1000" d="2000" r="2"/>
          </SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseTemplateWithTimeline(t *testing.T) {
	m, err := Parse(manifestBase, strings.NewReader(templateMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if m.BaseURL != "https://cdn.example.com/manifests/vod/" {
		t.Errorf("BaseURL del MPD: %q", m.BaseURL)
	}
	if len(m.Representations) != 1 {
		t.Fatalf("representaciones: %d", len(m.Representations))
	}
	rep := m.Representations[0]
	if rep.ID != "v720" || rep.Bandwidth != 2500000 {
		t.Errorf("identidad: id=%q bandwidth=%d", rep.ID, rep.Bandwidth)
	}
	if rep.MimeType != "video/mp4" {
		t.Errorf("mimeType heredado del AdaptationSet: %q", rep.MimeType)
	}
	if rep.Timescale != 1000 {
		t.Errorf("timescale: %d", rep.Timescale)
	}
	if rep.BaseURL != "https://cdn.example.com/manifests/vod/720/" {
		t.Errorf("base de la representación: %q", rep.BaseURL)
	}
	if rep.Initialization != "https://cdn.example.com/manifests/vod/720/v720/init-2500000.mp4" {
		t.Errorf("inicialización: %q", rep.Initialization)
	}

	want := []string{
		"https://cdn.example.com/manifests/vod/720/v720/seg-00005-1000.m4s",
		"https://cdn.example.com/manifests/vod/720/v720/seg-00006-3000.m4s",
		"https://cdn.example.com/manifests/vod/720/v720/seg-00007-5000.m4s",
	}
	if len(rep.SegmentURLs) != len(want) {
		t.Fatalf("segmentos: %d, se esperaban %d (%v)", len(rep.SegmentURLs), len(want), rep.SegmentURLs)
	}
	for i := range want {
		if rep.SegmentURLs[i] != want[i] {
			t.Errorf("segmento %d: %q, se esperaba %q", i, rep.SegmentURLs[i], want[i])
		}
	}

	segments := rep.Segments()
	if len(segments) != len(want)+1 {
		t.Fatalf("Segments(): %d elementos", len(segments))
	}
	if segments[0] != rep.Initialization {
		t.Errorf("Segments() debe empezar por la inicialización: %q", segments[0])
	}
}

const timelineMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet mimeType="video/mp4">
      <Representation id="r" bandwidth="800000">
        <SegmentTemplate media="s-$Number$-$Time$.m4s">
          <SegmentTimeline>
            <S d="1000"/>
            <S d="2000" r="1"/>
            <S t="10000" d="500"/>
            <S d="500" r="-1"/>
          </SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseTimelineContinuation(t *testing.T) {
	m, err := Parse("https://h/manifest.mpd", strings.NewReader(timelineMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	if rep.Timescale != 1 {
		t.Errorf("timescale por defecto: %d", rep.Timescale)
	}
	want := []string{
		"https://h/s-1-0.m4s",     // S sin t: empieza en 0
		"https://h/s-2-1000.m4s",  // continúa desde 1000, d=2000 r=1 => 2 ocurrencias
		"https://h/s-3-3000.m4s",  // segunda ocurrencia
		"https://h/s-4-10000.m4s", // t explícito reancla el timeline
		"https://h/s-5-10500.m4s", // r=-1: una ocurrencia, sin Period no se puede repetir
	}
	if len(rep.SegmentURLs) != len(want) {
		t.Fatalf("segmentos: %d, se esperaban %d (%v)", len(rep.SegmentURLs), len(want), rep.SegmentURLs)
	}
	for i := range want {
		if rep.SegmentURLs[i] != want[i] {
			t.Errorf("segmento %d: %q, se esperaba %q", i, rep.SegmentURLs[i], want[i])
		}
	}
	if rep.Initialization != "" {
		t.Errorf("sin @initialization no debe haber inicialización: %q", rep.Initialization)
	}
	wantDur := []time.Duration{1000 * time.Second, 2000 * time.Second, 2000 * time.Second, 500 * time.Second, 500 * time.Second}
	if len(rep.SegmentDurations) != len(wantDur) {
		t.Fatalf("duraciones: %v, se esperaban %v", rep.SegmentDurations, wantDur)
	}
	for i := range wantDur {
		if rep.SegmentDurations[i] != wantDur[i] {
			t.Errorf("duración %d: %s, se esperaba %s", i, rep.SegmentDurations[i], wantDur[i])
		}
	}
}

// SegmentList@duration se expone por segmento en SegmentDurations, paralelo a
// SegmentURLs. Sin @duration la duración queda desconocida (cero), nunca inventada.
func TestParseSegmentListDurations(t *testing.T) {
	src := `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet mimeType="audio/mp4">
      <Representation id="a1" bandwidth="128000">
        <SegmentList timescale="48000" duration="4800">
          <Initialization sourceURL="init.mp4"/>
          <SegmentURL media="s1.m4s"/>
          <SegmentURL media="s2.m4s"/>
        </SegmentList>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`
	m, err := Parse("https://h/manifest.mpd", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	if len(rep.SegmentDurations) != 2 {
		t.Fatalf("duraciones: %v", rep.SegmentDurations)
	}
	for i, d := range rep.SegmentDurations {
		if d != 100*time.Millisecond {
			t.Errorf("duración %d: %s, se esperaba 100ms", i, d)
		}
	}

	sinDur := `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011"><Period><AdaptationSet>
      <Representation id="a1" bandwidth="128000">
        <SegmentList timescale="48000"><SegmentURL media="s1.m4s"/></SegmentList>
      </Representation></AdaptationSet></Period></MPD>`
	m, err = Parse("https://h/manifest.mpd", strings.NewReader(sinDur))
	if err != nil {
		t.Fatalf("parse sin duration: %v", err)
	}
	rep = m.Representations[0]
	if len(rep.SegmentDurations) != 1 || rep.SegmentDurations[0] != 0 {
		t.Fatalf("sin @duration la duración debe ser 0: %v", rep.SegmentDurations)
	}
}

const capMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet>
      <Representation id="r" bandwidth="1">
        <SegmentTemplate media="$Number$.m4s">
          <SegmentTimeline><S d="1" r="20000"/></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseTimelineRepetitionCap(t *testing.T) {
	m, err := Parse("https://h/m.mpd", strings.NewReader(capMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	urls := m.Representations[0].SegmentURLs
	if len(urls) != maxSegmentsPerRepresentation {
		t.Fatalf("segmentos: %d, se esperaba el tope %d", len(urls), maxSegmentsPerRepresentation)
	}
	if urls[0] != "https://h/1.m4s" {
		t.Errorf("primero: %q", urls[0])
	}
	if urls[len(urls)-1] != "https://h/10000.m4s" {
		t.Errorf("último: %q", urls[len(urls)-1])
	}
}

const listMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet mimeType="audio/mp4">
      <Representation id="a1" bandwidth="128000">
        <BaseURL>https://media.example.com/audio/</BaseURL>
        <SegmentList timescale="48000">
          <Initialization sourceURL="init.mp4"/>
          <SegmentURL media="s1.m4s"/>
          <SegmentURL media="https://other.example.com/s2.m4s?sig=AbC%2F1"/>
        </SegmentList>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseSegmentList(t *testing.T) {
	m, err := Parse("https://cdn.example.com/manifests/audio.mpd", strings.NewReader(listMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	if rep.BaseURL != "https://media.example.com/audio/" {
		t.Errorf("base absoluta: %q", rep.BaseURL)
	}
	if rep.Initialization != "https://media.example.com/audio/init.mp4" {
		t.Errorf("inicialización: %q", rep.Initialization)
	}
	if rep.Timescale != 48000 {
		t.Errorf("timescale de SegmentList: %d", rep.Timescale)
	}
	want := []string{
		"https://media.example.com/audio/s1.m4s",
		"https://other.example.com/s2.m4s?sig=AbC%2F1",
	}
	if len(rep.SegmentURLs) != len(want) {
		t.Fatalf("segmentos: %v", rep.SegmentURLs)
	}
	for i := range want {
		if rep.SegmentURLs[i] != want[i] {
			t.Errorf("segmento %d: %q, se esperaba %q", i, rep.SegmentURLs[i], want[i])
		}
	}
	segments := rep.Segments()
	if len(segments) != 3 || segments[0] != rep.Initialization {
		t.Errorf("Segments(): %v", segments)
	}
}

const bareMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet>
      <Representation id="x" bandwidth="1">
        <BaseURL>folder/</BaseURL>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseWithoutTemplateOrList(t *testing.T) {
	m, err := Parse("https://h/m.mpd", strings.NewReader(bareMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	if rep.BaseURL != "https://h/folder/" {
		t.Errorf("BaseURL: %q", rep.BaseURL)
	}
	if len(rep.SegmentURLs) != 0 || rep.Initialization != "" || rep.Timescale != 0 {
		t.Errorf("sin template ni lista no hay URLs ni timescale: %+v", rep)
	}
	if got := rep.Segments(); len(got) != 0 {
		t.Errorf("Segments(): %v", got)
	}
}

const timeWithoutTimelineMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet>
      <Representation id="r" bandwidth="10">
        <SegmentTemplate initialization="$RepresentationID$.init"
            media="$Number$-$Time$.m4s"/>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseTimeTemplateWithoutTimeline(t *testing.T) {
	m, err := Parse("https://h/m.mpd", strings.NewReader(timeWithoutTimelineMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	if rep.Initialization != "https://h/r.init" {
		t.Errorf("inicialización: %q", rep.Initialization)
	}
	if len(rep.SegmentURLs) != 0 {
		t.Errorf("sin timeline no se fabrican segmentos: %v", rep.SegmentURLs)
	}
}

const unknownPlaceholderMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet>
      <Representation id="r" bandwidth="5">
        <SegmentTemplate media="seg-$Foo$-$Number$.m4s">
          <SegmentTimeline><S d="1" r="2"/></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseUnknownPlaceholderDoesNotFabricateURLs(t *testing.T) {
	m, err := Parse("https://h/m.mpd", strings.NewReader(unknownPlaceholderMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := m.Representations[0].SegmentURLs; len(got) != 0 {
		t.Errorf("un identificador desconocido no debe producir URLs: %v", got)
	}
}

const widthMPD = `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet>
      <Representation id="r" bandwidth="5">
        <SegmentTemplate startNumber="100" media="$Number%02d$-$Number%05d$.m4s">
          <SegmentTimeline><S d="1"/></SegmentTimeline>
        </SegmentTemplate>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestParseTemplateWidthWhenNumberExceedsWidth(t *testing.T) {
	m, err := Parse("https://h/m.mpd", strings.NewReader(widthMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got := m.Representations[0].SegmentURLs
	if len(got) != 1 {
		t.Fatalf("segmentos: %v", got)
	}
	if got[0] != "https://h/100-00100.m4s" {
		t.Errorf("ancho: %q", got[0])
	}
}

func TestParseBOM(t *testing.T) {
	src := "\ufeff<MPD xmlns=\"urn:mpeg:dash:schema:mpd:2011\"><Period/></MPD>"
	m, err := Parse("", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse con BOM: %v", err)
	}
	if len(m.Representations) != 0 {
		t.Errorf("representaciones: %d", len(m.Representations))
	}
}

func TestSelectRepresentation(t *testing.T) {
	m := Manifest{Representations: []Representation{
		{ID: "a", Bandwidth: 10},
		{ID: "b", Bandwidth: 20},
		{ID: "c", Bandwidth: 20},
	}}
	best, ok := m.SelectRepresentation()
	if !ok || best.ID != "b" {
		t.Fatalf("en empate debe ganar la primera: %+v ok=%v", best, ok)
	}
	if _, ok := (Manifest{}).SelectRepresentation(); ok {
		t.Error("un MPD sin representaciones no debe seleccionar nada")
	}
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		code string
	}{
		{"vacío", "", "dash.not_mpd"},
		{"solo declaración", `<?xml version="1.0"?>`, "dash.not_mpd"},
		{"html", "<!doctype html><html><body>error</body></html>", "dash.not_mpd"},
		{"json", `{"a":1}`, "dash.not_mpd"},
		{"xmltv", "<tv><channel id=\"a\"/></tv>", "dash.not_mpd"},
		{"mpd truncado", "<MPD><Period></MPD>", "dash.invalid_xml"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse(manifestBase, strings.NewReader(tt.src))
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

// Regresión CRÍTICO-3: cualquier <ContentProtection> declarado impide el perfil
// soportado, tanto si está en la representación como si se hereda del AdaptationSet.
func TestParseDetectsContentProtection(t *testing.T) {
	src := `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet mimeType="video/mp4">
      <ContentProtection schemeIdUri="urn:mpeg:dash:mp4protection:2011" value="cenc"/>
      <Representation id="r" bandwidth="800000">
        <SegmentList>
          <Initialization sourceURL="init.mp4"/>
          <SegmentURL media="s1.m4s"/>
        </SegmentList>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`
	m, err := Parse("https://h/manifest.mpd", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(m.Representations) != 1 {
		t.Fatalf("representaciones: %d", len(m.Representations))
	}
	if !m.Representations[0].DRM {
		t.Error("una protección declarada debía marcar DRM")
	}
}

func TestParseDetectsRepresentationContentProtection(t *testing.T) {
	src := `<MPD xmlns="urn:mpeg:dash:schema:mpd:2011">
  <Period>
    <AdaptationSet mimeType="video/mp4">
      <Representation id="r" bandwidth="800000">
        <ContentProtection schemeIdUri="urn:mpeg:dash:mp4protection:2011"/>
        <SegmentList><SegmentURL media="s1.m4s"/></SegmentList>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`
	m, err := Parse("https://h/manifest.mpd", strings.NewReader(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !m.Representations[0].DRM {
		t.Error("una protección a nivel de representación debía marcar DRM")
	}
}

// Regresión ALTO-3: MediaSegments no incluye el init, que no aporta timestamps.
func TestMediaSegmentsExcludesInitialization(t *testing.T) {
	m, err := Parse(manifestBase, strings.NewReader(templateMPD))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	rep := m.Representations[0]
	media := rep.MediaSegments()
	if len(media) != len(rep.SegmentURLs) || len(media) != 3 {
		t.Fatalf("MediaSegments(): %v", media)
	}
	for _, s := range media {
		if s == rep.Initialization {
			t.Errorf("MediaSegments no debe contener la inicialización: %q", s)
		}
	}
}

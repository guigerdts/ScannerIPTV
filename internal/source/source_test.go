package source

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
)

// fakeFetcher sirve cuerpos fijos por URL y registra las peticiones.
type fakeFetcher struct {
	bodies  map[string]string
	headers map[string]http.Header
	final   map[string]string
	errs    map[string]error
	seen    []string
}

func (f *fakeFetcher) Get(_ context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	f.seen = append(f.seen, req.URL)
	if err, ok := f.errs[req.URL]; ok {
		return nil, err
	}
	body, ok := f.bodies[req.URL]
	if !ok {
		return nil, fmt.Errorf("sin cuerpo para %s", req.URL)
	}
	final := req.URL
	if v, ok := f.final[req.URL]; ok {
		final = v
	}
	h := http.Header{}
	if v, ok := f.headers[req.URL]; ok {
		h = v
	}
	return &contract.FetchResponse{
		Status: 200, Header: h, FinalURL: final,
		Body: io.NopCloser(strings.NewReader(body)),
	}, nil
}

func settings(f contract.Fetcher) Settings {
	return Settings{Fetcher: f, Detector: detect.New(0.5), MaxBytes: 1 << 20, MaxEntries: 1000}
}

func TestLocalPlaylistOrderAndRelativeResolution(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lista.m3u")
	content := "#EXTM3U\n" +
		"#EXTINF:-1 tvg-id=\"a\",Uno\nhttp://host.test/aaa.ts\n" +
		"#EXTINF:-1 tvg-id=\"b\",Dos\nrelativa.ts\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	res := Load(context.Background(), settings(nil), Input{Ref: path})
	if res.State != StateOK {
		t.Fatalf("estado %s err %v", res.State, res.Err)
	}
	if len(res.Channels) != 2 {
		t.Fatalf("canales %d", len(res.Channels))
	}
	if res.Channels[0].Name != "Uno" || res.Channels[1].Name != "Dos" {
		t.Fatalf("orden: %q %q", res.Channels[0].Name, res.Channels[1].Name)
	}
	if res.Channels[1].Seq != res.Channels[0].Seq+1 {
		t.Fatalf("seq no consecutivo: %d %d", res.Channels[0].Seq, res.Channels[1].Seq)
	}
	if got := res.Channels[0].URL; got != "http://host.test/aaa.ts" {
		t.Fatalf("absoluta alterada: %q", got)
	}
	if got := res.Channels[1].URL; got != filepath.Join(dir, "relativa.ts") {
		t.Fatalf("relativa no resuelta: %q", got)
	}
	if res.ID.Kind != contract.SourceFile {
		t.Fatalf("kind %s", res.ID.Kind)
	}
}

func TestHTTPPlaylistUsesFinalURLAsBase(t *testing.T) {
	f := &fakeFetcher{
		bodies: map[string]string{
			"http://in.test/goto": "#EXTM3U\n#EXTINF:-1,Canal\nseg/1.ts\n",
		},
		final: map[string]string{"http://in.test/goto": "http://cdn.test/live/lista.m3u"},
	}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/goto"})
	if res.State != StateOK || len(res.Channels) != 1 {
		t.Fatalf("estado %s canales %d err %v", res.State, len(res.Channels), res.Err)
	}
	if got := res.Channels[0].URL; got != "http://cdn.test/live/seg/1.ts" {
		t.Fatalf("base tras redirección: %q", got)
	}
}

func TestW3UIsUnsupportedNotDead(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{
		"http://in.test/w3u": `{"w3u":{"channels":[]}}`,
	}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/w3u"})
	if res.Err == nil || res.Err.Class != contract.ClassUnsupported {
		t.Fatalf("w3u debe ser unsupported: %#v", res.Err)
	}
	if !strings.Contains(res.Err.Code, "w3u") {
		t.Fatalf("código: %s", res.Err.Code)
	}
}

func TestArbitraryJSONIsFormatError(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{"http://in.test/j": `{"hola":1}`}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/j"})
	if res.Err == nil || res.Err.Class != contract.ClassFormat {
		t.Fatalf("json arbitrario: %#v", res.Err)
	}
	if strings.Contains(res.Err.Code, "w3u") {
		t.Fatalf("no debe nombrar W3U: %s", res.Err.Code)
	}
}

func TestTruncatedKeepsReadEntries(t *testing.T) {
	var b strings.Builder
	b.WriteString("#EXTM3U\n")
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "#EXTINF:-1,Canal %d\nhttp://h.test/%d.ts\n", i, i)
	}
	s := settings(nil)
	s.MaxBytes = 200
	f := &fakeFetcher{bodies: map[string]string{"http://in.test/big": b.String()}}
	s.Fetcher = f
	res := Load(context.Background(), s, Input{Ref: "http://in.test/big"})
	if res.State != StateTruncated {
		t.Fatalf("estado %s", res.State)
	}
	if len(res.Channels) == 0 {
		t.Fatal("debía conservar las entradas ya leídas")
	}
	if res.Err == nil || res.Err.Class != contract.ClassLimit {
		t.Fatalf("err: %#v", res.Err)
	}
}

func TestSingleHLSManifestBecomesOneChannel(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{
		"http://in.test/one.m3u8": "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6,\nseg0.ts\n#EXT-X-ENDLIST\n",
	}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/one.m3u8"})
	if res.State != StateOK || len(res.Channels) != 1 {
		t.Fatalf("estado %s canales %d", res.State, len(res.Channels))
	}
	if res.Channels[0].URL != "http://in.test/one.m3u8" {
		t.Fatalf("url %q", res.Channels[0].URL)
	}
}

func TestDASHManifestSourcePreservesRawAndEffectiveURL(t *testing.T) {
	f := &fakeFetcher{
		bodies: map[string]string{
			"http://in.test/goto": `<?xml version="1.0"?><MPD xmlns="urn:mpeg:dash:schema:mpd:2011"></MPD>`,
		},
		final: map[string]string{"http://in.test/goto": "http://cdn.test/live/manifest.mpd"},
	}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/goto"})
	if res.State != StateOK || len(res.Channels) != 1 {
		t.Fatalf("estado %s canales %d err %v", res.State, len(res.Channels), res.Err)
	}
	if got := res.Channels[0].RawURL; got != "http://in.test/goto" {
		t.Fatalf("RawURL debe ser la URL original: %q", got)
	}
	if got := res.Channels[0].URL; got != "http://cdn.test/live/manifest.mpd" {
		t.Fatalf("URL efectiva tras redirección: %q", got)
	}
}

func TestSingleStreamKeepsRawInputPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stream.ts")
	body := make([]byte, 188*4)
	for i := 0; i < len(body); i += 188 {
		body[i] = 0x47
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	rel := "stream.ts"
	res := Load(context.Background(), settings(nil), Input{Ref: rel})
	if res.State != StateOK || len(res.Channels) != 1 {
		t.Fatalf("estado %s canales %d err %v", res.State, len(res.Channels), res.Err)
	}
	if res.Channels[0].RawURL != rel {
		t.Fatalf("RawURL debe preservar la referencia original: %q", res.Channels[0].RawURL)
	}
	if res.Channels[0].URL != path {
		t.Fatalf("URL debe ser la ruta efectiva resuelta: %q", res.Channels[0].URL)
	}
}

func TestXMLTVInputIsNotAChannelList(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{
		"http://in.test/guia.xml": `<?xml version="1.0"?><tv><channel id="x"/></tv>`,
	}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://in.test/guia.xml"})
	if res.State != StateOK || len(res.Channels) != 0 {
		t.Fatalf("XMLTV: estado %s canales %d", res.State, len(res.Channels))
	}
}

func TestMissingFileIsFormatError(t *testing.T) {
	res := Load(context.Background(), settings(nil), Input{Ref: filepath.Join(t.TempDir(), "nope.m3u")})
	if res.State != StateFormatErr || res.Err == nil {
		t.Fatalf("archivo ausente: %s %#v", res.State, res.Err)
	}
}

func TestSourceIDRedactsURL(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{"http://u:p@h.test/x?token=s3cr3t": "#EXTM3U\n#EXTINF:-1,A\nhttp://h.test/a.ts\n"}}
	res := Load(context.Background(), settings(f), Input{Ref: "http://u:p@h.test/x?token=s3cr3t"})
	if strings.Contains(res.ID.Label, "s3cr3t") || strings.Contains(res.ID.Label, "u:p") {
		t.Fatalf("etiqueta filtra: %q", res.ID.Label)
	}
	if !strings.HasPrefix(res.ID.Digest, "") || res.ID.Digest == "" {
		t.Fatal("falta digest")
	}
}

func TestLoadResolvesRightsBySourceKind(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "lista.m3u")
	if err := os.WriteFile(path, []byte("#EXTM3U\n#EXTINF:-1,A\nhttp://h.test/a.ts\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// Entrada manual sin declaración conserva el modo manual.
	res := Load(context.Background(), settings(nil), Input{Ref: path})
	if res.Rights.State != contract.RightsNotApplicable || !res.Rights.AllowsRedistribution() {
		t.Fatalf("manual sin declaración = %#v", res.Rights)
	}
	// Declaración explícita restringida se conserva y bloquea la exportación.
	restricted := contract.RightsRecord{State: contract.RightsRestricted, Restrictions: []string{"solo uso personal"}}
	res = Load(context.Background(), settings(nil), Input{Ref: path, Rights: restricted})
	if res.Rights.State != contract.RightsRestricted || res.Rights.AllowsRedistribution() {
		t.Fatalf("manual restringida = %#v", res.Rights)
	}
	// Declaración inválida no se convierte en permiso.
	bad := contract.RightsRecord{State: contract.RightsAuthorized}
	res = Load(context.Background(), settings(nil), Input{Ref: path, Rights: bad})
	if res.Rights.State != contract.RightsPermissionUnknown || res.Rights.AllowsRedistribution() {
		t.Fatalf("declaración inválida = %#v", res.Rights)
	}
}

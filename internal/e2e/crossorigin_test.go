package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// originLog registra las cabeceras efectivamente recibidas por un servidor de prueba.
// Las pruebas de origen comparan lo que llegó por la red, no solo una llamada a una
// función de saneamiento.
type originLog struct {
	mu      sync.Mutex
	headers []http.Header
	paths   []string
}

func (l *originLog) record(r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.headers = append(l.headers, r.Header.Clone())
	l.paths = append(l.paths, r.URL.Path)
}

func (l *originLog) hits() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.headers)
}

// values devuelve los valores no vacíos de una cabecera en todas las peticiones.
func (l *originLog) values(name string) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []string
	for _, h := range l.headers {
		if v := h.Get(name); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// mustHaveHeader exige que el servidor haya recibido la cabecera al menos una vez.
func (l *originLog) mustHaveHeader(t *testing.T, name string) {
	t.Helper()
	if len(l.values(name)) == 0 {
		t.Errorf("el servidor del mismo origen debía recibir %s", name)
	}
}

// mustNotLeak exige que ninguna petición haya llevado credenciales.
func (l *originLog) mustNotLeak(t *testing.T, headers ...string) {
	t.Helper()
	for _, name := range headers {
		if v := l.values(name); len(v) > 0 {
			t.Errorf("el servidor de otro origen recibió %s=%q (fuga de credenciales)", name, v)
		}
	}
}

// recordingFileServer publica dir por HTTP y registra cada cabecera recibida.
func recordingFileServer(t *testing.T, dir string) (*httptest.Server, *originLog) {
	t.Helper()
	log := &originLog{}
	fs := http.FileServer(http.Dir(dir))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.record(r)
		fs.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, log
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatalf("leer %s: %v", src, err)
	}
	if err := os.WriteFile(dst, data, 0o644); err != nil {
		t.Fatalf("escribir %s: %v", dst, err)
	}
}

const crossOriginEntryHeaders = `#EXTHTTP:{"Authorization":"Bearer SECRETO","Cookie":"sid=SECRETO","X-Api-Key":"SECRETO"}` + "\n"

// TestCrossOriginHLSVariantAndSegmentsStripCredentials: el manifiesto se sirve en el
// origen de la entrada (recibe las cabeceras), mientras variante, media playlist y
// segmentos viven en otro origen (mismo host, otro puerto) y no deben recibirlas.
func TestCrossOriginHLSVariantAndSegmentsStripCredentials(t *testing.T) {
	dir2 := t.TempDir()
	makeHLSTS(t, dir2, 6) // index.m3u8 + seg*.ts reales
	srv2, log2 := recordingFileServer(t, dir2)

	dir1 := t.TempDir()
	writeFile(t, dir1, "master.m3u8",
		"#EXTM3U\n#EXT-X-VERSION:3\n"+
			"#EXT-X-STREAM-INF:BANDWIDTH=800000,RESOLUTION=64x64,CODECS=\"mp2v,mp2a\"\n"+
			srv2.URL+"/index.m3u8\n")
	srv1, log1 := recordingFileServer(t, dir1)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Cruzado HLS\n"+crossOriginEntryHeaders+srv1.URL+"/master.m3u8\n")
	if code, stderr, _ := scan(t, configFile(t, cfg), "--input", list); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}

	log1.mustHaveHeader(t, "Authorization")
	log1.mustHaveHeader(t, "X-Api-Key")
	if log2.hits() == 0 {
		t.Fatal("el segundo origen no recibió ninguna petición: la prueba no ejercitó el camino")
	}
	log2.mustNotLeak(t, "Authorization", "Cookie", "X-Api-Key")
}

// TestCrossOriginExtXMapStripsCredentials: la media playlist es del mismo origen (lleva
// cabeceras) pero #EXT-X-MAP apunta a otro origen, que no debe recibirlas.
func TestCrossOriginExtXMapStripsCredentials(t *testing.T) {
	dir1 := t.TempDir()
	makeHLSfMP4(t, dir1, 4)
	initPath := filepath.Join(dir1, "init.mp4")

	dir2 := t.TempDir()
	copyFile(t, initPath, filepath.Join(dir2, "init.mp4"))
	srv2, log2 := recordingFileServer(t, dir2)

	// Redirige el init a otro origen; los segmentos siguen relativos al mismo origen.
	raw := readFile(t, filepath.Join(dir1, "index.m3u8"))
	raw = strings.ReplaceAll(raw, `URI="init.mp4"`, `URI="`+srv2.URL+`/init.mp4"`)
	writeFile(t, dir1, "index.m3u8", raw)
	srv1, log1 := recordingFileServer(t, dir1)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,ExtXMap cruzado\n"+crossOriginEntryHeaders+srv1.URL+"/index.m3u8\n")
	if code, stderr, _ := scan(t, configFile(t, cfg), "--input", list); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}

	log1.mustHaveHeader(t, "Authorization")
	if log2.hits() == 0 {
		t.Fatal("el origen del init no recibió la petición: la prueba no ejercitó EXT-X-MAP")
	}
	log2.mustNotLeak(t, "Authorization", "Cookie", "X-Api-Key")
}

// TestCrossOriginDASHInitAndSegmentsStripCredentials: el MPD se sirve en el origen de
// la entrada; initialization y media segments apuntan a otro origen sin credenciales.
func TestCrossOriginDASHInitAndSegmentsStripCredentials(t *testing.T) {
	dir1 := t.TempDir()
	makeDASH(t, dir1, 4)

	dir2 := t.TempDir()
	entries, err := os.ReadDir(dir1)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "manifest.mpd" {
			continue
		}
		copyFile(t, filepath.Join(dir1, e.Name()), filepath.Join(dir2, e.Name()))
	}
	srv2, log2 := recordingFileServer(t, dir2)

	raw := readFile(t, filepath.Join(dir1, "manifest.mpd"))
	raw = strings.ReplaceAll(raw, `initialization="init-stream`, `initialization="`+srv2.URL+`/init-stream`)
	raw = strings.ReplaceAll(raw, `media="chunk-stream`, `media="`+srv2.URL+`/chunk-stream`)
	writeFile(t, dir1, "manifest.mpd", raw)
	srv1, log1 := recordingFileServer(t, dir1)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,DASH cruzado\n"+crossOriginEntryHeaders+srv1.URL+"/manifest.mpd\n")
	if code, stderr, _ := scan(t, configFile(t, cfg), "--input", list); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}

	log1.mustHaveHeader(t, "Authorization")
	if log2.hits() == 0 {
		t.Fatal("el origen de los segmentos DASH no recibió peticiones: la prueba no los ejercitó")
	}
	log2.mustNotLeak(t, "Authorization", "Cookie", "X-Api-Key")
}

// TestCrossOriginRedirectStripsCredentials: la entrada redirige a otro origen; el origen
// de la entrada recibe las cabeceras legítimas, el destino de la redirección ninguna.
func TestCrossOriginRedirectStripsCredentials(t *testing.T) {
	dir2 := t.TempDir()
	makeHLSTS(t, dir2, 6)
	srv2, log2 := recordingFileServer(t, dir2)

	log1 := &originLog{}
	srv1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log1.record(r)
		http.Redirect(w, r, srv2.URL+"/index.m3u8", http.StatusFound)
	}))
	t.Cleanup(srv1.Close)

	cfg := testConfig(t)
	list := writeFile(t, t.TempDir(), "lista.m3u",
		"#EXTM3U\n#EXTINF:-1,Redirección cruzada\n"+crossOriginEntryHeaders+srv1.URL+"/start\n")
	if code, stderr, _ := scan(t, configFile(t, cfg), "--input", list); code != 0 {
		t.Fatalf("exit %d\n%s", code, stderr)
	}

	log1.mustHaveHeader(t, "Authorization")
	if log2.hits() == 0 {
		t.Fatal("el destino de la redirección no recibió peticiones")
	}
	log2.mustNotLeak(t, "Authorization", "Cookie", "X-Api-Key")
}

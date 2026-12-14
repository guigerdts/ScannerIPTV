package transport

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"scanneriptv/internal/contract"
)

// receivedHeaders registra las cabeceras de una petición concreta.
type receivedHeaders struct {
	auth   string
	cookie string
	custom string
	ref    string
	ua     string
}

func recordHeaders(r *http.Request) receivedHeaders {
	return receivedHeaders{
		auth:   r.Header.Get("Authorization"),
		cookie: r.Header.Get("Cookie"),
		custom: r.Header.Get("X-Api-Key"),
		ref:    r.Header.Get("Referer"),
		ua:     r.Header.Get("User-Agent"),
	}
}

func entryHeaders() contract.HTTPHeaders {
	return contract.HTTPHeaders{
		UserAgent: "entry-agent",
		Referer:   "http://origen/lista.m3u?token=secreto",
		Extra: [][2]string{
			{"Authorization", "Bearer SECRETO"},
			{"Cookie", "sid=SECRETO"},
			{"X-Api-Key", "SECRETO"},
		},
	}
}

func TestSanitizeAcrossOriginKeepsOnlySafeHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer SECRETO")
	h.Set("Proxy-Authorization", "Basic SECRETO")
	h.Set("Cookie", "sid=SECRETO")
	h.Set("Referer", "http://origen/lista.m3u?token=secreto")
	h.Set("X-Api-Key", "SECRETO")
	h.Set("User-Agent", "entry-agent")
	h.Set("Accept", "*/*")
	h.Set("Accept-Language", "es")

	sanitizeAcrossOrigin(h)

	for _, name := range []string{"Authorization", "Proxy-Authorization", "Cookie", "Referer", "X-Api-Key"} {
		if got := h.Get(name); got != "" {
			t.Errorf("%s sobrevivió al cambio de origen: %q", name, got)
		}
	}
	for _, name := range []string{"User-Agent", "Accept", "Accept-Language"} {
		if got := h.Get(name); got == "" {
			t.Errorf("%s debería conservarse", name)
		}
	}
}

func TestRedirectSameOriginPreservesHeaders(t *testing.T) {
	var seen receivedHeaders
	mux := http.NewServeMux()
	mux.HandleFunc("/start", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/target", http.StatusFound)
	})
	mux.HandleFunc("/target", func(w http.ResponseWriter, r *http.Request) {
		seen = recordHeaders(r)
		_, _ = io.WriteString(w, "ok")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: srv.URL + "/start", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if seen.auth != "Bearer SECRETO" || seen.cookie != "sid=SECRETO" || seen.custom != "SECRETO" {
		t.Errorf("mismo origen debe conservar cabeceras: %+v", seen)
	}
}

func TestRedirectCrossOriginStripsSensitiveHeaders(t *testing.T) {
	var seen receivedHeaders
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = recordHeaders(r)
		_, _ = io.WriteString(w, "ok")
	}))
	defer dest.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL+"/target", http.StatusFound)
	}))
	defer origin.Close()

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: origin.URL + "/start", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if seen.auth != "" || seen.cookie != "" || seen.custom != "" || seen.ref != "" {
		t.Fatalf("fuga de credenciales a otro origen: %+v", seen)
	}
	if seen.ua == "" {
		t.Error("el User-Agent no debe quedar vacío")
	}
}

// Un cambio solo de puerto es otro origen, aunque Go lo considere el mismo host y
// conserve Authorization por su cuenta. La política debe eliminarla igual.
func TestRedirectPortChangeStripsSensitiveHeaders(t *testing.T) {
	var seen receivedHeaders
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = recordHeaders(r)
		_, _ = io.WriteString(w, "ok")
	}))
	defer dest.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL+"/target", http.StatusFound)
	}))
	defer origin.Close()

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: origin.URL + "/start", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if seen.auth != "" || seen.cookie != "" || seen.custom != "" {
		t.Fatalf("el cambio de puerto filtró credenciales: %+v", seen)
	}
}

// La primera petición sí lleva las cabeceras: la política solo actúa al cambiar de
// origen, no antes.
func TestInitialRequestKeepsEntryHeaders(t *testing.T) {
	var seen receivedHeaders
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = recordHeaders(r)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: srv.URL + "/a", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if seen.auth != "Bearer SECRETO" || seen.cookie != "sid=SECRETO" || seen.custom != "SECRETO" {
		t.Errorf("la petición inicial debe llevar las cabeceras de la entrada: %+v", seen)
	}
}

// Una cadena A→B→C donde B y C comparten origen (distinto del inicial) no debe recibir
// credenciales en C. Go recopia las cabeceras de la petición inicial en cada salto y
// conserva Authorization/Cookie aunque cambie el puerto; comparar solo con el salto
// anterior dejaría pasar la fuga. Este es el caso que la primera versión no cubría.
func TestRedirectMultiHopCrossOriginNeverResendsHeaders(t *testing.T) {
	var hop, final receivedHeaders
	mux := http.NewServeMux()
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) {
		hop = recordHeaders(r)
		http.Redirect(w, r, "/final", http.StatusFound)
	})
	mux.HandleFunc("/final", func(w http.ResponseWriter, r *http.Request) {
		final = recordHeaders(r)
		_, _ = io.WriteString(w, "ok")
	})
	dest := httptest.NewServer(mux)
	defer dest.Close()

	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, dest.URL+"/hop", http.StatusFound)
	}))
	defer origin.Close()

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: origin.URL + "/start", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if hop.auth != "" || hop.cookie != "" || hop.custom != "" {
		t.Fatalf("el primer salto cross-origin filtró credenciales: %+v", hop)
	}
	if final.auth != "" || final.cookie != "" || final.custom != "" {
		t.Fatalf("el segundo salto (mismo origen que el primero, distinto del inicial) filtró credenciales: %+v", final)
	}
}

// Volver al origen inicial en un salto posterior sí conserva las cabeceras: pertenecen
// a ese origen. La política no debe over-strip.
func TestRedirectBackToInitialOriginPreservesHeaders(t *testing.T) {
	var (
		back    receivedHeaders
		destURL string
	)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/back" {
			back = recordHeaders(r)
			_, _ = io.WriteString(w, "ok")
			return
		}
		http.Redirect(w, r, destURL+"/hop", http.StatusFound)
	}))
	defer origin.Close()

	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, origin.URL+"/back", http.StatusFound)
	}))
	defer dest.Close()
	destURL = dest.URL

	resp, err := testFetcher(true).Get(context.Background(), contract.FetchRequest{
		URL: origin.URL + "/start", Headers: entryHeaders(),
	})
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)

	if back.auth != "Bearer SECRETO" || back.cookie != "sid=SECRETO" || back.custom != "SECRETO" {
		t.Fatalf("volver al origen inicial debe conservar las cabeceras: %+v", back)
	}
}

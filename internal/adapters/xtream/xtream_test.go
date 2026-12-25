package xtream

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// fakeFetcher implementa contract.Fetcher: una sola petición por llamada.
type fakeFetcher struct {
	bodies map[string]string // acción -> cuerpo
	err    error
	calls  []string
}

func (f *fakeFetcher) Get(_ context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	f.calls = append(f.calls, req.URL)
	if f.err != nil {
		return nil, f.err
	}
	action := ""
	if u, err := url.Parse(req.URL); err == nil {
		action = u.Query().Get("action")
	}
	body, ok := f.bodies[action]
	if !ok {
		return &contract.FetchResponse{Status: 404, Body: io.NopCloser(strings.NewReader(""))}, nil
	}
	return &contract.FetchResponse{
		Status:   200,
		Body:     io.NopCloser(strings.NewReader(body)),
		FinalURL: req.URL,
	}, nil
}

func TestFetchCatalogBuildsChannels(t *testing.T) {
	const cats = `[{"category_id":"1","category_name":"Noticias"},{"category_id":2,"category_name":"Deportes"}]`
	const streams = `[
		{"stream_id":101,"name":"Canal Uno","stream_icon":"http://logos/uno.png","epg_channel_id":"uno.epg","category_id":"1","num":1},
		{"stream_id":"202","name":"Canal Dos","stream_icon":"","epg_channel_id":null,"category_id":2,"num":"2"},
		{"name":"Sin identificador","category_id":1,"num":3}
	]`
	f := &fakeFetcher{bodies: map[string]string{
		"get_live_categories": cats,
		"get_live_streams":    streams,
	}}
	c := Credentials{Scheme: "http", Host: "portal.example:8080", User: "user", Password: "pass"}

	got, err := FetchCatalog(context.Background(), f, c, 1<<20)
	if err != nil {
		t.Fatalf("FetchCatalog devolvió error: %v", err)
	}

	wantCalls := []string{
		"http://portal.example:8080/player_api.php?action=get_live_categories&password=pass&username=user",
		"http://portal.example:8080/player_api.php?action=get_live_streams&password=pass&username=user",
	}
	if len(f.calls) != len(wantCalls) {
		t.Fatalf("peticiones = %d, se esperaban %d: %v", len(f.calls), len(wantCalls), f.calls)
	}
	for i := range wantCalls {
		if f.calls[i] != wantCalls[i] {
			t.Errorf("petición %d = %q, se esperaba %q", i, f.calls[i], wantCalls[i])
		}
	}
	if got.Categories != 2 {
		t.Errorf("Categories = %d, se esperaban 2", got.Categories)
	}
	if len(got.Channels) != 2 {
		t.Fatalf("canales = %d, se esperaban 2 (la entrada sin stream_id se descarta)", len(got.Channels))
	}

	wantSrc := contract.SourceID{
		Kind:   contract.SourceXtream,
		Label:  "http://portal.example:8080",
		Digest: contract.Fingerprint("http://portal.example:8080"),
	}
	cases := []struct {
		seq      int
		name     string
		url      string
		extinf   string
		attrs    []contract.Attribute
		wantLogo bool
		wantEPG  bool
	}{
		{
			seq:    0,
			name:   "Canal Uno",
			url:    "http://portal.example:8080/live/user/pass/101.ts",
			extinf: `#EXTINF:-1 tvg-id="uno.epg" tvg-logo="http://logos/uno.png" group-title="Noticias",Canal Uno`,
			attrs: []contract.Attribute{
				{Key: "tvg-id", Value: "uno.epg"},
				{Key: "tvg-logo", Value: "http://logos/uno.png"},
				{Key: "group-title", Value: "Noticias"},
			},
			wantLogo: true,
			wantEPG:  true,
		},
		{
			seq:    1,
			name:   "Canal Dos",
			url:    "http://portal.example:8080/live/user/pass/202.ts",
			extinf: `#EXTINF:-1 group-title="Deportes",Canal Dos`,
			attrs: []contract.Attribute{
				{Key: "group-title", Value: "Deportes"},
			},
		},
	}
	for i, tc := range cases {
		ch := got.Channels[i]
		if ch.Seq != tc.seq {
			t.Errorf("canal %d: Seq = %d, se esperaba %d", i, ch.Seq, tc.seq)
		}
		if ch.Name != tc.name {
			t.Errorf("canal %d: Name = %q, se esperaba %q", i, ch.Name, tc.name)
		}
		if ch.RawURL != tc.url || ch.URL != tc.url {
			t.Errorf("canal %d: URLs = %q / %q, se esperaba %q", i, ch.RawURL, ch.URL, tc.url)
		}
		if ch.RawEXTINF != tc.extinf {
			t.Errorf("canal %d: RawEXTINF = %q, se esperaba %q", i, ch.RawEXTINF, tc.extinf)
		}
		if len(ch.Attrs) != len(tc.attrs) {
			t.Errorf("canal %d: %d atributos, se esperaban %d: %v", i, len(ch.Attrs), len(tc.attrs), ch.Attrs)
		}
		for j, a := range tc.attrs {
			if j >= len(ch.Attrs) || ch.Attrs[j] != a {
				t.Errorf("canal %d: atributo %d = %v, se esperaba %v", i, j, ch.Attrs, a)
			}
		}
		if tc.wantLogo && strings.Contains(ch.RawEXTINF, `tvg-logo=""`) {
			t.Errorf("canal %d: comillas vacías en tvg-logo: %s", i, ch.RawEXTINF)
		}
		if !tc.wantEPG && strings.Contains(ch.RawEXTINF, "tvg-id") {
			t.Errorf("canal %d: no debía tener tvg-id: %s", i, ch.RawEXTINF)
		}
		if ch.Source != wantSrc {
			t.Errorf("canal %d: Source = %+v, se esperaba %+v", i, ch.Source, wantSrc)
		}
	}
}

func TestFetchCatalogAuthRejectedWithoutPassword(t *testing.T) {
	const password = "s3cr3tPass"
	const auth = `{"user_info":{"username":"user","auth":0},"server_info":{"url":"portal.example"}}`
	f := &fakeFetcher{bodies: map[string]string{"get_live_categories": auth}}
	c := Credentials{Scheme: "http", Host: "portal.example", User: "user", Password: password}

	_, err := FetchCatalog(context.Background(), f, c, 1<<20)
	if err == nil {
		t.Fatal("se esperaba error de autenticación")
	}
	ce := apperr.AsError(err)
	if ce == nil {
		t.Fatalf("el error no es *contract.Error: %v", err)
	}
	if ce.Class != contract.ClassAuth {
		t.Errorf("Class = %s, se esperaba %s", ce.Class, contract.ClassAuth)
	}
	if ce.Code != "auth.rejected" {
		t.Errorf("Code = %q, se esperaba auth.rejected", ce.Code)
	}
	if strings.Contains(err.Error(), password) || strings.Contains(ce.Detail, password) {
		t.Fatalf("el error filtró la contraseña: %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("peticiones = %d, se esperaba abortar tras las categorías", len(f.calls))
	}
}

func TestFetchCatalogNeverLeaksFetcherMessage(t *testing.T) {
	const password = "s3cr3tPass"
	c := Credentials{Scheme: "http", Host: "portal.example", User: "user", Password: password}
	cases := []struct {
		name      string
		err       error
		wantClass contract.ErrorClass
		wantCode  string
	}{
		{
			name:      "error sin tipo",
			err:       fmt.Errorf("fallo de red con password=%s", password),
			wantClass: contract.ClassInternal,
			wantCode:  "fetch.failed",
		},
		{
			name:      "error tipado con detalle crudo",
			err:       apperr.New(contract.ClassConnect, "fetch", "net.connect", true, "detalle con "+password),
			wantClass: contract.ClassConnect,
			wantCode:  "net.connect",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeFetcher{err: tc.err}
			_, err := FetchCatalog(context.Background(), f, c, 1<<20)
			if err == nil {
				t.Fatal("se esperaba error")
			}
			if strings.Contains(err.Error(), password) {
				t.Fatalf("el error filtró la contraseña: %v", err)
			}
			ce := apperr.AsError(err)
			if ce == nil {
				t.Fatalf("el error no es *contract.Error: %v", err)
			}
			if ce.Class != tc.wantClass {
				t.Errorf("Class = %s, se esperaba %s", ce.Class, tc.wantClass)
			}
			if ce.Code != tc.wantCode {
				t.Errorf("Code = %q, se esperaba %q", ce.Code, tc.wantCode)
			}
			if ce.Detail == "" || strings.Contains(ce.Detail, password) {
				t.Errorf("Detail debe ser la URL redactada: %q", ce.Detail)
			}
			if ce.Err != nil {
				t.Errorf("el error no debe exponer la causa cruda: %v", ce.Err)
			}
		})
	}
}

func TestFetchCatalogLimit(t *testing.T) {
	f := &fakeFetcher{bodies: map[string]string{
		"get_live_categories": `[{"category_id":"1","category_name":"Noticias"}]`,
	}}
	c := Credentials{Scheme: "http", Host: "portal.example", User: "user", Password: "pass"}

	_, err := FetchCatalog(context.Background(), f, c, 8)
	if err == nil {
		t.Fatal("se esperaba error de límite")
	}
	ce := apperr.AsError(err)
	if ce == nil || ce.Class != contract.ClassLimit {
		t.Fatalf("se esperaba ClassLimit: %v", err)
	}
}

func TestStreamURL(t *testing.T) {
	c := Credentials{Scheme: "http", Host: "h:8080", User: "u@x", Password: "p:w&q"}
	if got, want := StreamURL(c, 7, ""), "http://h:8080/live/u@x/p:w&q/7.ts"; got != want {
		t.Errorf("StreamURL por defecto = %q, se esperaba %q", got, want)
	}
	if got, want := StreamURL(c, 7, "m3u8"), "http://h:8080/live/u@x/p:w&q/7.m3u8"; got != want {
		t.Errorf("StreamURL con extensión = %q, se esperaba %q", got, want)
	}
}

// F-01: nombres y metadatos Xtream con CR/LF, comillas o intentos de línea se
// serializan en un único #EXTINF seguro y la URL del canal no se altera.
func TestFetchCatalogSanitizesExtinfInjection(t *testing.T) {
	const streams = `[{"stream_id":1,"name":"Canal\r\n#EXTINF:-1,Inyectado\r\nhttp://evil.example/x","stream_icon":"http://logo/\"x\"\n#EXTINF:-1,E","epg_channel_id":"id\"y","category_id":1}]`
	const cats = `[{"category_id":1,"category_name":"Grupo\nhttp://evil.example/g"}]`
	f := &fakeFetcher{bodies: map[string]string{
		"get_live_categories": cats,
		"get_live_streams":    streams,
	}}
	got, err := FetchCatalog(context.Background(), f, Credentials{
		Scheme: "http", Host: "portal.example", User: "user", Password: "pass",
	}, 1<<20)
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if len(got.Channels) != 1 {
		t.Fatalf("canales=%d, quiero 1", len(got.Channels))
	}
	ch := got.Channels[0]
	if strings.ContainsAny(ch.RawEXTINF, "\r\n") {
		t.Fatalf("RawEXTINF con salto de línea: %q", ch.RawEXTINF)
	}
	if strings.Contains(ch.RawEXTINF, `"x"`) || !strings.Contains(ch.RawEXTINF, `\"`) {
		t.Fatalf("comillas sin escapar en RawEXTINF: %q", ch.RawEXTINF)
	}
	if ch.URL != "http://portal.example/live/user/pass/1.ts" {
		t.Fatalf("URL legítima alterada: %q", ch.URL)
	}
}

// httpFetcher realiza la petición HTTP real contra un servidor local; no
// interpreta ni reescribe la URL, para verificar la codificación de la query.
type httpFetcher struct{}

func (httpFetcher) Get(ctx context.Context, req contract.FetchRequest) (*contract.FetchResponse, error) {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodGet, req.URL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(hreq)
	if err != nil {
		return nil, err
	}
	return &contract.FetchResponse{Status: resp.StatusCode, Header: resp.Header, Body: resp.Body, FinalURL: req.URL}, nil
}

// F-05: credenciales con caracteres reservados viajan codificadas con net/url y
// llegan decodificadas exactamente al servidor; ningún error revela la contraseña.
func TestFetchCatalogEscapesCredentials(t *testing.T) {
	const (
		user = "a+b&c#d"
		pass = "p% q ü#x"
	)
	var queries []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		queries = append(queries, q)
		if q.Get("username") != user || q.Get("password") != pass {
			http.Error(w, "credenciales decodificadas incorrectas", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	got, err := FetchCatalog(context.Background(), httpFetcher{}, Credentials{
		Scheme: "http", Host: host, User: user, Password: pass,
	}, 1<<20)
	if err != nil {
		t.Fatalf("FetchCatalog: %v", err)
	}
	if len(got.Channels) != 0 || len(queries) != 2 {
		t.Fatalf("canales=%d consultas=%d", len(got.Channels), len(queries))
	}
	if queries[0].Get("action") != "get_live_categories" || queries[1].Get("action") != "get_live_streams" {
		t.Fatalf("acciones = %q / %q", queries[0].Get("action"), queries[1].Get("action"))
	}

	// Error del servidor: el diagnóstico no debe contener la contraseña en claro.
	srvErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srvErr.Close()
	hostErr := strings.TrimPrefix(srvErr.URL, "http://")
	_, err = FetchCatalog(context.Background(), httpFetcher{}, Credentials{
		Scheme: "http", Host: hostErr, User: user, Password: pass,
	}, 1<<20)
	if err == nil {
		t.Fatal("se esperaba error HTTP")
	}
	if strings.Contains(err.Error(), pass) {
		t.Fatalf("el error filtró la contraseña: %v", err)
	}
}

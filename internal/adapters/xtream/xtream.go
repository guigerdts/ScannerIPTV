// Package xtream implementa el adaptador del catálogo Xtream: dos peticiones a
// player_api.php y conversión a canales del contrato.
//
// La contraseña viaja en la URL de las peticiones porque el portal la exige así, y
// también queda en la URL de reproducción porque es lo que el reproductor necesita.
// Ningún error, código ni detalle puede contenerla: todo detalle sale redactado.
package xtream

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/m3u"
)

// defaultMaxBytes es el tope de lectura del catálogo cuando el llamador no fija uno.
const defaultMaxBytes int64 = 8 << 20

// utf8BOM se descarta si el portal lo antepone al JSON.
var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// Credentials son los datos de acceso al portal Xtream. Host puede incluir ":puerto".
type Credentials struct {
	Scheme   string
	Host     string
	User     string
	Password string
}

// Catalog es el resultado de leer el catálogo del portal.
type Catalog struct {
	Channels   []contract.Channel
	Categories int
}

// StreamURL construye la URL de reproducción de un stream. No escapa usuario ni
// contraseña y no normaliza el host: los portales esperan los bytes tal cual.
// La URL contiene credenciales de forma intencional; el journal la redacta.
func StreamURL(c Credentials, streamID int, ext string) string {
	if ext == "" {
		ext = "ts"
	}
	return c.Scheme + "://" + c.Host + "/live/" + c.User + "/" + c.Password + "/" +
		strconv.Itoa(streamID) + "." + ext
}

// FetchCatalog pide las categorías y luego los streams, y devuelve los canales en el
// orden en que el portal los entregó.
func FetchCatalog(ctx context.Context, f contract.Fetcher, c Credentials, maxBytes int64) (Catalog, error) {
	if f == nil {
		return Catalog{}, apperr.New(contract.ClassInternal, "xtream", "fetcher.nil", false, "fetcher ausente")
	}
	if err := ctx.Err(); err != nil {
		return Catalog{}, apperr.New(contract.ClassCancelled, "xtream", "ctx.cancelled", false, "contexto cancelado")
	}
	if maxBytes <= 0 {
		maxBytes = defaultMaxBytes
	}

	catsRaw, err := fetch(ctx, f, endpoint(c, "get_live_categories"), maxBytes)
	if err != nil {
		return Catalog{}, err
	}
	cats, err := parseCategories(catsRaw)
	if err != nil {
		return Catalog{}, err
	}

	streamsRaw, err := fetch(ctx, f, endpoint(c, "get_live_streams"), maxBytes)
	if err != nil {
		return Catalog{}, err
	}
	streams, err := parseStreams(streamsRaw)
	if err != nil {
		return Catalog{}, err
	}

	names := make(map[string]string, len(cats))
	for _, cat := range cats {
		id, ok := cat.ID.String()
		if !ok || id == "" {
			continue
		}
		if _, dup := names[id]; !dup {
			names[id] = cat.Name
		}
	}

	src := contract.SourceID{
		Kind:   contract.SourceXtream,
		Label:  contract.Redact(c.Scheme + "://" + c.Host),
		Digest: contract.Fingerprint(c.Scheme + "://" + c.Host),
	}
	out := Catalog{Categories: len(cats), Channels: make([]contract.Channel, 0, len(streams))}
	for _, s := range streams {
		id, ok := s.ID.Int()
		if !ok {
			// Sin stream_id no hay URL defendible: la entrada no se acepta.
			continue
		}
		ch, berr := buildChannel(c, s, id, len(out.Channels), names, src)
		if berr != nil {
			return Catalog{}, berr
		}
		out.Channels = append(out.Channels, ch)
	}
	return out, nil
}

// endpoint compone la URL de player_api.php usando net/url: usuario, contraseña
// y acción se codifican como query estándar. La URL de reproducción (StreamURL)
// mantiene la regla del portal y no normaliza credenciales.
func endpoint(c Credentials, action string) string {
	q := url.Values{}
	q.Set("username", c.User)
	q.Set("password", c.Password)
	q.Set("action", action)
	u := url.URL{
		Scheme:   c.Scheme,
		Host:     c.Host,
		Path:     "/player_api.php",
		RawQuery: q.Encode(),
	}
	return u.String()
}

// fetch realiza una petición acotada y devuelve el cuerpo. Todos los errores llevan
// detalle redactado o texto fijo; nunca se propaga el mensaje crudo del fetcher.
func fetch(ctx context.Context, f contract.Fetcher, rawURL string, maxBytes int64) ([]byte, error) {
	resp, err := f.Get(ctx, contract.FetchRequest{URL: rawURL, MaxBytes: maxBytes + 1})
	if err != nil {
		return nil, fetchError(err, rawURL)
	}
	if resp == nil || resp.Body == nil {
		return nil, apperr.New(contract.ClassInternal, "xtream", "fetch.empty", false, "respuesta sin cuerpo")
	}
	defer resp.Body.Close()
	if resp.Status >= 400 {
		return nil, apperr.FromStatus("xtream", resp.Status)
	}
	buf, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, apperr.New(contract.ClassConnect, "xtream", "read.failed", true,
			"lectura del catálogo interrumpida")
	}
	if int64(len(buf)) > maxBytes {
		return nil, apperr.New(contract.ClassLimit, "xtream", "limit.bytes", false,
			fmt.Sprintf("catálogo mayor que %d bytes", maxBytes))
	}
	return bytes.TrimPrefix(buf, utf8BOM), nil
}

// fetchError conserva la clase y el código de un error tipado, pero reemplaza el
// detalle por la URL redactada y descarta la causa: puede contener la contraseña.
func fetchError(err error, rawURL string) *contract.Error {
	detail := contract.Redact(rawURL)
	if ce := apperr.AsError(err); ce != nil {
		return &contract.Error{
			Class:     ce.Class,
			Op:        "xtream",
			Code:      ce.Code,
			Retryable: ce.Retryable,
			Detail:    detail,
		}
	}
	return apperr.New(contract.ClassInternal, "xtream", "fetch.failed", false, detail)
}

// category es una fila de get_live_categories.
type category struct {
	ID   flexNumber `json:"category_id"`
	Name string     `json:"category_name"`
}

// liveStream es una fila de get_live_streams. Num se decodifica solo para tolerar
// portales que lo envían como cadena; no participa de la construcción del canal.
type liveStream struct {
	ID         flexNumber `json:"stream_id"`
	Name       string     `json:"name"`
	Icon       string     `json:"stream_icon"`
	EPGChannel string     `json:"epg_channel_id"`
	CategoryID flexNumber `json:"category_id"`
	Num        flexNumber `json:"num"`
}

// parseCategories valida la forma de la respuesta y decodifica las categorías.
func parseCategories(raw []byte) ([]category, error) {
	if err := requireArray(raw); err != nil {
		return nil, err
	}
	var cats []category
	if err := json.Unmarshal(raw, &cats); err != nil {
		return nil, apperr.New(contract.ClassFormat, "xtream", "json.categories", false,
			"categorías ilegibles")
	}
	return cats, nil
}

// parseStreams valida la forma de la respuesta y decodifica los streams.
func parseStreams(raw []byte) ([]liveStream, error) {
	if err := requireArray(raw); err != nil {
		return nil, err
	}
	var streams []liveStream
	if err := json.Unmarshal(raw, &streams); err != nil {
		return nil, apperr.New(contract.ClassFormat, "xtream", "json.streams", false,
			"streams ilegibles")
	}
	return streams, nil
}

// requireArray exige una respuesta en forma de array. Un objeto es una negativa del
// portal: auth=0 o cualquier otra respuesta de error se informa como ClassAuth.
func requireArray(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return apperr.New(contract.ClassFormat, "xtream", "json.empty", false, "respuesta vacía")
	}
	switch trimmed[0] {
	case '[':
		return nil
	case '{':
		var envelope struct {
			UserInfo *struct {
				Auth *flexNumber `json:"auth"`
			} `json:"user_info"`
		}
		_ = json.Unmarshal(trimmed, &envelope)
		if envelope.UserInfo != nil && envelope.UserInfo.Auth != nil {
			if n, ok := envelope.UserInfo.Auth.Int(); !ok || n == 0 {
				return apperr.New(contract.ClassAuth, "xtream", "auth.rejected", false,
					"credenciales rechazadas por el portal")
			}
		}
		return apperr.New(contract.ClassAuth, "xtream", "auth.rejected", false,
			"el portal no devolvió un catálogo")
	default:
		return apperr.New(contract.ClassFormat, "xtream", "json.invalid", false,
			"respuesta no reconocida")
	}
}

// buildChannel convierte una fila en un canal del contrato.
func buildChannel(c Credentials, s liveStream, id, seq int, cats map[string]string, src contract.SourceID) (contract.Channel, error) {
	attrs := make([]contract.Attribute, 0, 3)
	if s.EPGChannel != "" {
		attrs = append(attrs, contract.Attribute{Key: "tvg-id", Value: s.EPGChannel})
	}
	if s.Icon != "" {
		attrs = append(attrs, contract.Attribute{Key: "tvg-logo", Value: s.Icon})
	}
	if catID, ok := s.CategoryID.String(); ok {
		if name, found := cats[catID]; found && name != "" {
			attrs = append(attrs, contract.Attribute{Key: "group-title", Value: name})
		}
	}

	extinf, err := m3u.SynthesizeEXTINF(s.Name, attrs)
	if err != nil {
		return contract.Channel{}, apperr.New(contract.ClassFormat, "xtream", "channel.metadata",
			false, "metadatos del canal no serializables de forma segura")
	}
	streamURL := StreamURL(c, id, "")
	return contract.Channel{
		Seq:       seq,
		Name:      s.Name,
		RawEXTINF: extinf,
		Attrs:     attrs,
		RawURL:    streamURL,
		URL:       streamURL,
		Source:    src,
	}, nil
}

// flexNumber acepta un número JSON o una cadena: los portales Xtream no son
// consistentes con stream_id, category_id ni num.
type flexNumber struct {
	present bool
	value   string
}

// UnmarshalJSON acepta número, cadena y null; null deja el valor ausente.
func (n *flexNumber) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		n.present = true
		n.value = s
		return nil
	}
	var num json.Number
	if err := json.Unmarshal(b, &num); err != nil {
		return err
	}
	n.present = true
	n.value = num.String()
	return nil
}

// String devuelve la representación cruda y si el valor estaba presente.
func (n flexNumber) String() (string, bool) {
	if !n.present {
		return "", false
	}
	return n.value, true
}

// Int interpreta el valor como entero, rechazando texto no numérico.
func (n flexNumber) Int() (int, bool) {
	if !n.present {
		return 0, false
	}
	v, err := strconv.Atoi(strings.TrimSpace(n.value))
	if err != nil {
		return 0, false
	}
	return v, true
}

package discovery

import (
	"net/url"
	"path"
	"strings"
)

// Relevance es una decisión explicable sobre la aptitud de una referencia como
// candidato IPTV. No es una veredicto multimedia: L0–L5 sigue decidiendo la
// funcionalidad real. Ninguna referencia se descarta sin motivo registrado.
type Relevance struct {
	State    string            `json:"state"`
	Score    int               `json:"score"`
	Reasons  []string          `json:"reasons,omitempty"`
	Evidence map[string]string `json:"evidence,omitempty"`
}

const (
	RelevanceAccepted  = "accepted"
	RelevanceUncertain = "uncertain"
	RelevanceRejected  = "rejected"
)

// ClassifyCandidate usa solo evidencia observable en la referencia entregada
// por el proveedor: URL, título y fragmento. La pista del proveedor (KindHint)
// nunca decide, igual que la extensión nunca decide el formato.
func ClassifyCandidate(c Candidate) Relevance {
	r := Relevance{State: RelevanceUncertain, Evidence: map[string]string{}}
	text := strings.ToLower(c.Title + " " + c.Snippet)
	add := func(code string, score int) {
		r.Score += score
		r.Reasons = append(r.Reasons, code)
	}
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		add("invalid_url", -5)
		r.State = RelevanceRejected
		return r
	}
	rawURL := strings.ToLower(u.String())
	ext := strings.ToLower(path.Ext(u.Path))
	r.Evidence["host"] = u.Hostname()
	r.Evidence["path_ext"] = ext

	// La señal en la URL pesa más que la señal textual: una noticia que menciona
	// IPTV no es una lista. La evidencia textual sola deja el candidato uncertain.
	signal := ""
	for _, token := range []string{"m3u8", "m3u", "iptv", "playlist", "xtream", "epg"} {
		if strings.Contains(rawURL, token) {
			signal = token
			break
		}
	}
	if signal != "" {
		add("url_signal:"+signal, 2)
	} else {
		for _, token := range []string{"iptv", "m3u8", "m3u", "playlist", "xtream", "epg"} {
			if strings.Contains(text, token) {
				add("text_signal:"+token, 1)
				break
			}
		}
	}
	switch ext {
	case ".m3u", ".m3u8":
		add("list_extension:"+ext, 3)
	case ".ts", ".mpd":
		add("media_extension:"+ext, 1)
	case ".pdf", ".zip", ".exe", ".jpg", ".jpeg", ".png", ".gif", ".mp3", ".mp4":
		add("irrelevant_extension:"+ext, -5)
	}
	if strings.Contains(text, "login") || strings.Contains(text, "sign in") {
		add("auth_page", -3)
	}
	switch {
	case r.Score <= -1:
		r.State = RelevanceRejected
	case r.Score >= 2:
		r.State = RelevanceAccepted
	default:
		r.State = RelevanceUncertain
		if len(r.Reasons) == 0 {
			r.Reasons = append(r.Reasons, "no_iptv_evidence")
		}
	}
	return r
}

// Package epg parsea guías XMLTV con un decodificador en flujo: una guía grande
// no se carga en memoria de una sola vez.
package epg

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// Guide es el índice mínimo de una guía XMLTV.
type Guide struct {
	ChannelIDs []string       // ids de <channel> en orden de aparición, sin repetir
	Programmes map[string]int // programas contados por id de canal
}

// Parse lee una guía XMLTV y cuenta sus canales y programas. La raíz debe ser <tv>.
// maxEntries > 0 acota el total de programas; maxEntries <= 0 no aplica tope.
func Parse(r io.Reader, maxEntries int) (*Guide, error) {
	if r == nil {
		return nil, apperr.New(contract.ClassFormat, "epg", "xml.empty", false, "guía ausente")
	}
	g := &Guide{Programmes: make(map[string]int)}
	seen := make(map[string]bool)
	dec := xml.NewDecoder(r)
	rootSeen := false
	programmes := 0

	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, tokenError(err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		if !rootSeen {
			if start.Name.Local != "tv" {
				return nil, apperr.New(contract.ClassFormat, "epg", "xml.root", false,
					"la raíz de una guía XMLTV debe ser <tv>")
			}
			rootSeen = true
			continue
		}
		switch start.Name.Local {
		case "channel":
			id, ok := attr(start, "id")
			if !ok || id == "" || seen[id] {
				continue
			}
			seen[id] = true
			g.ChannelIDs = append(g.ChannelIDs, id)
		case "programme":
			programmes++
			if maxEntries > 0 && programmes > maxEntries {
				return nil, apperr.New(contract.ClassLimit, "epg", "limit.programmes", false,
					fmt.Sprintf("la guía supera %d programas", maxEntries))
			}
			if ch, ok := attr(start, "channel"); ok && ch != "" {
				g.Programmes[ch]++
			}
		}
	}
	if !rootSeen {
		return nil, apperr.New(contract.ClassFormat, "epg", "xml.root", false,
			"documento XMLTV vacío")
	}
	return g, nil
}

// HasChannel informa si la guía declara el canal, tenga programas o no.
func (g *Guide) HasChannel(id string) bool {
	if g == nil || id == "" {
		return false
	}
	for _, c := range g.ChannelIDs {
		if c == id {
			return true
		}
	}
	return false
}

// attr busca un atributo por nombre local.
func attr(start xml.StartElement, key string) (string, bool) {
	for _, a := range start.Attr {
		if a.Name.Local == key {
			return a.Value, true
		}
	}
	return "", false
}

// tokenError clasifica un fallo del decodificador. Los mensajes de encoding/xml no
// se copian tal cual: solo se conserva el número de línea.
func tokenError(err error) *contract.Error {
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return apperr.New(contract.ClassFormat, "epg", "xml.incomplete", false,
			"documento XMLTV truncado")
	}
	var syntax *xml.SyntaxError
	if errors.As(err, &syntax) {
		return apperr.New(contract.ClassFormat, "epg", "xml.invalid", false,
			fmt.Sprintf("XML inválido en la línea %d", syntax.Line))
	}
	return apperr.New(contract.ClassConnect, "epg", "read.failed", true,
		"lectura de la guía interrumpida")
}

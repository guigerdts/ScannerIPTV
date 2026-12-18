package epg

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// GuideChannel is one XMLTV <channel> entry. Text fields are bounded by
// EPG.MaxFieldBytes and no external entity is resolved.
type GuideChannel struct {
	ID          string `json:"id"`
	DisplayName string `json:"display_name,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// Programme is one XMLTV <programme> entry with parsed UTC timestamps.
type Programme struct {
	ChannelID   string    `json:"channel_id"`
	Start       time.Time `json:"start"`
	Stop        time.Time `json:"stop"`
	Title       string    `json:"title,omitempty"`
	Category    string    `json:"category,omitempty"`
	Description string    `json:"description,omitempty"`
}

// DetailedGuide is the streaming result of ParseDetailed. InvalidProgrammes is
// reported explicitly instead of being silently discarded.
type DetailedGuide struct {
	Channels          []GuideChannel `json:"channels"`
	Programmes        []Programme    `json:"programmes"`
	InvalidProgrammes int            `json:"invalid_programmes"`
}

type xmltvChannel struct {
	ID          string `xml:"id,attr"`
	DisplayName []struct {
		Value string `xml:",chardata"`
	} `xml:"display-name"`
	Icon []struct {
		Src string `xml:"src,attr"`
	} `xml:"icon"`
}

type xmltvProgramme struct {
	Channel string `xml:"channel,attr"`
	Start   string `xml:"start,attr"`
	Stop    string `xml:"stop,attr"`
	Titles  []struct {
		Value string `xml:",chardata"`
	} `xml:"title"`
	Categories []struct {
		Value string `xml:",chardata"`
	} `xml:"category"`
	Descriptions []struct {
		Value string `xml:",chardata"`
	} `xml:"desc"`
}

// ParseDetailed reads an XMLTV guide in streaming mode and returns channels
// and programmes. It keeps the existing Parse contract untouched, so scan and
// xtream behaviour does not change.
func ParseDetailed(r io.Reader, maxChannels, maxProgrammes, maxFieldBytes int) (*DetailedGuide, error) {
	if r == nil {
		return nil, apperr.New(contract.ClassFormat, "epg", "xml.empty", false, "guía ausente")
	}
	if maxChannels <= 0 || maxProgrammes <= 0 || maxFieldBytes <= 0 {
		return nil, apperr.New(contract.ClassInternal, "epg", "limits.missing", false, "límites EPG inválidos")
	}
	dec := xml.NewDecoder(r)
	dec.Entity = nil // never resolve external entities
	out := &DetailedGuide{}
	rootSeen := false
	seen := make(map[string]bool)

	for {
		tok, err := dec.Token()
		if err == io.EOF {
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
			var raw xmltvChannel
			if err := dec.DecodeElement(&raw, &start); err != nil {
				return nil, tokenError(err)
			}
			if raw.ID == "" || seen[raw.ID] {
				continue
			}
			if len(out.Channels) >= maxChannels {
				return nil, apperr.New(contract.ClassLimit, "epg", "limit.channels", false,
					fmt.Sprintf("la guía supera %d canales", maxChannels))
			}
			seen[raw.ID] = true
			ch := GuideChannel{ID: capField(raw.ID, maxFieldBytes)}
			if len(raw.DisplayName) > 0 {
				ch.DisplayName = capField(raw.DisplayName[0].Value, maxFieldBytes)
			}
			if len(raw.Icon) > 0 {
				ch.Icon = capField(raw.Icon[0].Src, maxFieldBytes)
			}
			out.Channels = append(out.Channels, ch)
		case "programme":
			var raw xmltvProgramme
			if err := dec.DecodeElement(&raw, &start); err != nil {
				return nil, tokenError(err)
			}
			if len(out.Programmes) >= maxProgrammes {
				return nil, apperr.New(contract.ClassLimit, "epg", "limit.programmes", false,
					fmt.Sprintf("la guía supera %d programas", maxProgrammes))
			}
			startAt, errStart := parseXMLTVTime(raw.Start)
			stopAt, errStop := parseXMLTVTime(raw.Stop)
			if raw.Channel == "" || errStart != nil || errStop != nil || !stopAt.After(startAt) {
				out.InvalidProgrammes++
				continue
			}
			p := Programme{
				ChannelID: capField(raw.Channel, maxFieldBytes),
				Start:     startAt.UTC(),
				Stop:      stopAt.UTC(),
			}
			if len(raw.Titles) > 0 {
				p.Title = capField(raw.Titles[0].Value, maxFieldBytes)
			}
			if len(raw.Categories) > 0 {
				p.Category = capField(raw.Categories[0].Value, maxFieldBytes)
			}
			if len(raw.Descriptions) > 0 {
				p.Description = capField(raw.Descriptions[0].Value, maxFieldBytes)
			}
			out.Programmes = append(out.Programmes, p)
		}
	}
	if !rootSeen {
		return nil, apperr.New(contract.ClassFormat, "epg", "xml.root", false,
			"documento XMLTV vacío")
	}
	return out, nil
}

func parseXMLTVTime(raw string) (time.Time, error) {
	value := strings.TrimSpace(raw)
	if i := strings.IndexByte(value, ' '); i > 0 {
		value = value[:i] + " " + strings.TrimSpace(raw[i+1:])
	}
	t, err := time.Parse("20060102150405 -0700", value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid XMLTV timestamp %q", raw)
	}
	return t, nil
}

func capField(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) > max {
		return s[:max]
	}
	return s
}

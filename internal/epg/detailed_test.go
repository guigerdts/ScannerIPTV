package epg

import (
	"strings"
	"testing"
	"time"
)

const sampleXMLTV = `<?xml version="1.0"?>
<tv>
  <channel id="ch1"><display-name>Canal Uno</display-name><icon src="http://img.test/1.png"/></channel>
  <channel id="ch2"><display-name>Canal Dos</display-name></channel>
  <programme start="20261218100000 +0000" stop="20261218110000 +0000" channel="ch1">
    <title>Noticias</title><category>Información</category><desc>Resumen</desc>
  </programme>
  <programme start="bad" stop="also-bad" channel="ch2"><title>Invalido</title></programme>
</tv>`

func TestParseDetailedStreaming(t *testing.T) {
	g, err := ParseDetailed(strings.NewReader(sampleXMLTV), 10, 10, 512)
	if err != nil {
		t.Fatalf("ParseDetailed: %v", err)
	}
	if len(g.Channels) != 2 || len(g.Programmes) != 1 || g.InvalidProgrammes != 1 {
		t.Fatalf("channels=%d programmes=%d invalid=%d", len(g.Channels), len(g.Programmes), g.InvalidProgrammes)
	}
	p := g.Programmes[0]
	if p.ChannelID != "ch1" || p.Title != "Noticias" || p.Category != "Información" {
		t.Fatalf("programme=%+v", p)
	}
	if !p.Start.Equal(time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("start=%v", p.Start)
	}
	if g.Channels[0].DisplayName != "Canal Uno" || g.Channels[0].Icon != "http://img.test/1.png" {
		t.Fatalf("channel=%+v", g.Channels[0])
	}
}

func TestParseDetailedRejectsInvalidAndBounded(t *testing.T) {
	if _, err := ParseDetailed(strings.NewReader(`<other/>`), 10, 10, 512); err == nil {
		t.Fatal("invalid root should fail")
	}
	if _, err := ParseDetailed(strings.NewReader(`<tv><channel id="a">`), 10, 10, 512); err == nil {
		t.Fatal("truncated guide should fail")
	}
	if _, err := ParseDetailed(strings.NewReader(sampleXMLTV), 1, 10, 512); err == nil {
		t.Fatal("channel limit should fail")
	}
	if _, err := ParseDetailed(strings.NewReader(sampleXMLTV), 10, 1, 512); err == nil {
		t.Fatal("programme limit should fail")
	}
}

func TestExistingParseContractUnchanged(t *testing.T) {
	g, err := Parse(strings.NewReader(sampleXMLTV), 100)
	if err != nil {
		t.Fatal(err)
	}
	if !g.HasChannel("ch1") || g.Programmes["ch1"] != 1 {
		t.Fatalf("legacy guide=%+v", g)
	}
}

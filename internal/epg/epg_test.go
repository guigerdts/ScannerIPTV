package epg

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"scanneriptv/internal/contract"
)

const validGuide = `<?xml version="1.0" encoding="UTF-8"?>
<tv>
  <channel id="uno"><display-name>Uno</display-name></channel>
  <channel id="dos" />
  <programme start="20260101000000 +0000" channel="uno"><title>P1</title></programme>
  <programme start="20260101010000 +0000" channel="dos"><title>P2</title></programme>
  <programme start="20260101020000 +0000" channel="uno"><title>P3</title></programme>
</tv>`

func TestParseValidGuide(t *testing.T) {
	g, err := Parse(strings.NewReader(validGuide), 100)
	if err != nil {
		t.Fatalf("Parse devolvió error: %v", err)
	}
	if want := []string{"uno", "dos"}; !reflect.DeepEqual(g.ChannelIDs, want) {
		t.Errorf("ChannelIDs = %v, se esperaba %v", g.ChannelIDs, want)
	}
	if g.Programmes["uno"] != 2 || g.Programmes["dos"] != 1 {
		t.Errorf("Programmes = %v, se esperaba uno=2 y dos=1", g.Programmes)
	}
	if !g.HasChannel("uno") || !g.HasChannel("dos") {
		t.Error("HasChannel debe reconocer los canales declarados")
	}
	if g.HasChannel("tres") {
		t.Error("HasChannel no debe inventar canales")
	}
}

func TestParseRejectsWrongRoot(t *testing.T) {
	_, err := Parse(strings.NewReader(`<playlist><channel id="x" /></playlist>`), 100)
	if err == nil {
		t.Fatal("se esperaba rechazo de una raíz distinta de <tv>")
	}
	ce := asContractError(t, err)
	if ce.Class != contract.ClassFormat {
		t.Errorf("Class = %s, se esperaba %s", ce.Class, contract.ClassFormat)
	}
}

func TestParseRejectsExceededLimit(t *testing.T) {
	_, err := Parse(strings.NewReader(validGuide), 2)
	if err == nil {
		t.Fatal("se esperaba error de límite")
	}
	ce := asContractError(t, err)
	if ce.Class != contract.ClassLimit {
		t.Errorf("Class = %s, se esperaba %s", ce.Class, contract.ClassLimit)
	}
}

func TestParseWithoutLimit(t *testing.T) {
	if _, err := Parse(strings.NewReader(validGuide), 0); err != nil {
		t.Fatalf("maxEntries=0 no debe aplicar tope: %v", err)
	}
}

func TestParseChannelWithoutProgrammes(t *testing.T) {
	g, err := Parse(strings.NewReader(`<tv><channel id="solo" /></tv>`), 10)
	if err != nil {
		t.Fatalf("Parse devolvió error: %v", err)
	}
	if len(g.ChannelIDs) != 1 || !g.HasChannel("solo") {
		t.Errorf("el canal declarado debe existir aunque no tenga programas: %v", g.ChannelIDs)
	}
	if len(g.Programmes) != 0 {
		t.Errorf("Programmes = %v, se esperaba vacío", g.Programmes)
	}
}

func TestParseRejectsMalformedXML(t *testing.T) {
	_, err := Parse(strings.NewReader(`<tv><channel id="x">`), 10)
	if err == nil {
		t.Fatal("se esperaba rechazo de un documento truncado")
	}
	ce := asContractError(t, err)
	if ce.Class != contract.ClassFormat {
		t.Errorf("Class = %s, se esperaba %s", ce.Class, contract.ClassFormat)
	}
}

// asContractError exige que el error sea del contrato y lo devuelve tipado.
func asContractError(t *testing.T, err error) *contract.Error {
	t.Helper()
	var ce *contract.Error
	if !errors.As(err, &ce) {
		t.Fatalf("el error no es *contract.Error: %v", err)
	}
	return ce
}

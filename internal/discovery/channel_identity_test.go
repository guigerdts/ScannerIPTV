package discovery

import "testing"

// T1.1 (cierre): una colisión de ID se resuelve con sufijo y nunca sobrescribe
// el canal previo; la repetición se contabiliza sin crear otro objeto.
func TestChannelRegistryCollisionAndDuplicate(t *testing.T) {
	r := newChannelRegistry(nil)
	c1 := ChannelReport{ExtractionID: "ext-a", RawURL: "http://example.test/one", Name: "uno", State: ChannelStateEmitted}
	id1, ok := r.assign("run-x", c1, 0)
	if !ok || id1 == "" {
		t.Fatal("primer canal no aceptado")
	}
	// Se fuerza una colisión: el ID calculado ya pertenece a otra identidad.
	// Se retira la clave de dedupe para aislar la rama de colisión.
	delete(r.byDedupe, c1.ExtractionID+"\x00"+c1.RawURL)
	r.byID[id1] = channelIdentity{"ext-otro", "http://example.test/otro", "otro", ""}
	id2, ok := r.assign("run-x", c1, 0)
	if !ok {
		t.Fatal("canal con ID colisionado no aceptado")
	}
	if id2 == id1 || r.collision != 1 {
		t.Fatalf("colisión no resuelta: id=%q colisiones=%d", id2, r.collision)
	}
	// Una repetición dentro de la misma extracción no produce objeto nuevo.
	if _, ok := r.assign("run-x", c1, 1); ok {
		t.Fatal("canal repetido aceptado como nuevo")
	}
	if r.duplicate != 1 {
		t.Fatalf("repeticiones = %d, quiero 1", r.duplicate)
	}
}

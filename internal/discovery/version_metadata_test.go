package discovery

import "testing"

// Los números de esquema son independientes de la versión del producto; la
// corrección de identificación de v0.4.2 no debe modificarlos.
func TestSchemaVersionsUnchanged(t *testing.T) {
	if reportVersion != 1 || frontierVersion != 1 || runCountersVersion != 1 {
		t.Fatalf("esquemas = report:%d frontier:%d counters:%d, quiero 1/1/1",
			reportVersion, frontierVersion, runCountersVersion)
	}
}

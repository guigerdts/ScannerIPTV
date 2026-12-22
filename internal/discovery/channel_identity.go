package discovery

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// channelIdentity es la clave estable de un objeto de canal ya registrado. No
// incluye el ordinal: ese solo interviene en el ID cuando el mismo canal se
// repite dentro de una extracción.
type channelIdentity struct {
	extractionID string
	url          string
	name         string
	group        string
}

// channelRegistry conserva la identidad de los canales persistidos y decide, de
// forma determinista, si un canal nuevo es una repetición o una colisión de ID.
type channelRegistry struct {
	byID      map[string]channelIdentity
	byDedupe  map[string]string
	collision int
	duplicate int
}

func newChannelRegistry(prior []ChannelReport) *channelRegistry {
	r := &channelRegistry{
		byID:     map[string]channelIdentity{},
		byDedupe: map[string]string{},
	}
	for _, c := range prior {
		id := channelIdentity{c.ExtractionID, c.RawURL, c.Name, c.Group}
		r.byID[c.ChannelID] = id
		r.byDedupe[c.ExtractionID+"\x00"+c.RawURL] = c.ChannelID
	}
	return r
}

// discardedID identifica la ocurrencia repetida sin reutilizar el ID del canal
// original: queda como objeto `discarded`, nunca como duplicado entregado.
func discardedID(runID string, c ChannelReport, ordinal int) string {
	seed := fmt.Sprintf("%s\x00discarded\x00%s\x00%s\x00%s\x00%d",
		runID, c.ExtractionID, c.RawURL, c.Name, ordinal)
	sum := sha256.Sum256([]byte(seed))
	return "ch-" + hex.EncodeToString(sum[:8])
}

// assign devuelve el ID estable del canal. El segundo valor es falso cuando el
// canal ya estaba registrado: se cuenta como repetido y no se entrega de nuevo.
func (r *channelRegistry) assign(runID string, c ChannelReport, ordinal int) (string, bool) {
	key := c.ExtractionID + "\x00" + c.RawURL
	if _, ok := r.byDedupe[key]; ok {
		r.duplicate++
		return discardedID(runID, c, ordinal), false
	}
	seed := fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%s\x00%d",
		runID, c.ExtractionID, c.RawURL, c.Name, c.Group, ordinal)
	sum := sha256.Sum256([]byte(seed))
	id := "ch-" + hex.EncodeToString(sum[:8])
	identity := channelIdentity{c.ExtractionID, c.RawURL, c.Name, c.Group}
	for suffix := 0; ; suffix++ {
		candidate := id
		if suffix > 0 {
			candidate = fmt.Sprintf("%s-%d", id, suffix+1)
		}
		owner, taken := r.byID[candidate]
		if !taken || owner == identity {
			r.byID[candidate] = identity
			r.byDedupe[key] = candidate
			return candidate, true
		}
		// Colisión explícita: otro canal distinto ya usa este ID. Se resuelve
		// con un sufijo determinista y se contabiliza, nunca se sobrescribe.
		if suffix == 0 {
			r.collision++
		}
	}
}

// loadPersistedChannels recupera los objetos ya registrados en report.json. Un
// archivo ausente significa corrida nueva; un archivo ilegible es un error
// explícito, nunca una pérdida silenciosa de identidad.
func loadPersistedChannels(runDir string) ([]ChannelReport, error) {
	path := filepath.Join(runDir, "report.json")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("descubrimiento: leer informe persistido: %w", err)
	}
	var rep RunReport
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, fmt.Errorf("descubrimiento: informe persistido ilegible: %w", err)
	}
	return rep.Channels, nil
}

// seedEmittedChannels reconstruye las huellas ya entregadas al reanudar una
// corrida, para no volver a contabilizar ni reenviar un canal preservado antes.
func seedEmittedChannels(channels []ChannelReport) map[string]string {
	seen := make(map[string]string, len(channels))
	for _, c := range channels {
		if c.State == ChannelStateEmitted && c.Fingerprint != "" {
			seen[c.Fingerprint] = c.ChannelID
		}
	}
	return seen
}

func countEmitted(channels []ChannelReport) int {
	n := 0
	for _, c := range channels {
		if c.State == ChannelStateEmitted {
			n++
		}
	}
	return n
}

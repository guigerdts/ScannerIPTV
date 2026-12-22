package discovery

import (
	"fmt"
	"sort"
	"time"
)

// ProviderOptions reúne lo que un proveedor necesita para construirse. El CLI
// lo traduce desde la configuración; las pruebas lo construyen con servidores
// locales. Ningún proveedor lee variables de entorno ni credenciales por sí mismo.
type ProviderOptions struct {
	Settings            ProviderSettings
	UserAgent           string
	MaxBytes            int64
	Indexes             []string
	SearchURL           string
	AllowedContentTypes []string
	Now                 func() time.Time
}

// ProviderFactory construye un proveedor por identificador. Registrar un
// proveedor nuevo no exige tocar run.go: el registro es la única tabla de
// despacho (P-PORT-01).
type ProviderFactory func(id ProviderID, opt ProviderOptions) (Provider, error)

// ProviderRegistry es el registro cerrado de fábricas disponibles.
type ProviderRegistry struct {
	factories map[ProviderID]ProviderFactory
}

func NewProviderRegistry() *ProviderRegistry {
	return &ProviderRegistry{factories: map[ProviderID]ProviderFactory{}}
}

// Register añade una fábrica. Un ID duplicado es error explícito, nunca una
// sustitución silenciosa.
func (r *ProviderRegistry) Register(id ProviderID, factory ProviderFactory) error {
	if id == "" {
		return fmt.Errorf("proveedor: identificador vacío")
	}
	if factory == nil {
		return fmt.Errorf("proveedor %q: fábrica nula", id)
	}
	if _, ok := r.factories[id]; ok {
		return fmt.Errorf("proveedor %q ya registrado", id)
	}
	r.factories[id] = factory
	return nil
}

// IDs devuelve los identificadores registrados en orden determinista.
func (r *ProviderRegistry) IDs() []ProviderID {
	out := make([]ProviderID, 0, len(r.factories))
	for id := range r.factories {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// Build construye exactamente los proveedores pedidos, en el orden declarado
// por el llamador. Un ID no registrado es error, nunca un proveedor silencioso.
func (r *ProviderRegistry) Build(ids []ProviderID, opt ProviderOptions) ([]Provider, error) {
	out := make([]Provider, 0, len(ids))
	for _, id := range ids {
		factory, ok := r.factories[id]
		if !ok {
			return nil, fmt.Errorf("proveedor no registrado %q", id)
		}
		p, err := factory(id, opt)
		if err != nil {
			return nil, fmt.Errorf("proveedor %q: %w", id, err)
		}
		if p == nil {
			return nil, fmt.Errorf("proveedor %q: fábrica devolvió nil", id)
		}
		out = append(out, p)
	}
	return out, nil
}

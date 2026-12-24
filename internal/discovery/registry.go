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

// Has informa si un identificador está registrado. El registro es la única
// autoridad sobre el universo de adaptadores; no existe una lista fija paralela.
func (r *ProviderRegistry) Has(id ProviderID) bool {
	_, ok := r.factories[id]
	return ok
}

func (r *ProviderRegistry) buildOne(id ProviderID, opt ProviderOptions) (Provider, error) {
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
	return p, nil
}

// Build construye exactamente los proveedores pedidos, en el orden declarado
// por el llamador. Un ID no registrado es error, nunca un proveedor silencioso.
// Es una selección explícita opcional; el universo por defecto se obtiene con
// BuildAll.
func (r *ProviderRegistry) Build(ids []ProviderID, opt ProviderOptions) ([]Provider, error) {
	out := make([]Provider, 0, len(ids))
	for _, id := range ids {
		p, err := r.buildOne(id, opt)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// BuildAll enumera todos los adaptadores registrados y construye cada uno de
// forma aislada. Un fallo de inicialización se convierte en un proveedor de
// fallo visible en el inventario y nunca impide inicializar a los demás.
func (r *ProviderRegistry) BuildAll(opt ProviderOptions) []Provider {
	ids := r.IDs()
	out := make([]Provider, 0, len(ids))
	for _, id := range ids {
		p, err := r.buildOne(id, opt)
		if err != nil {
			out = append(out, &failedProvider{id: id, err: err})
			continue
		}
		out = append(out, p)
	}
	return out
}

// failedProvider representa un adaptador registrado que no pudo construirse.
// Permanece en el inventario con su error y no bloquea al resto del run.
type failedProvider struct {
	id  ProviderID
	err error
}

func (f *failedProvider) ID() ProviderID              { return f.id }
func (f *failedProvider) Capabilities() CapabilitySet { return 0 }
func (f *failedProvider) Status() ProviderStatus      { return StatusUnavailable }
func (f *failedProvider) Close() error                { return nil }
func (f *failedProvider) Availability() AvailabilityState {
	return AvailabilityTemporarilyUnavailable
}
func (f *failedProvider) Requirements() []Requirement { return nil }
func (f *failedProvider) InitError() string {
	if f.err == nil {
		return ""
	}
	return f.err.Error()
}

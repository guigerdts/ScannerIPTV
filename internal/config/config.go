// Package config carga y valida la configuración completa (doc 03 §1). Se valida
// antes de escanear: un error aquí no crea directorio de corrida ni abre red.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Duration acepta el formato de time.ParseDuration en JSON.
type Duration time.Duration

// UnmarshalJSON exige una cadena de duración; nunca coerciona números.
func (d *Duration) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return fmt.Errorf("se esperaba una duración como \"5s\": %w", err)
	}
	v, err := time.ParseDuration(s)
	if err != nil {
		return fmt.Errorf("duración inválida %q", s)
	}
	*d = Duration(v)
	return nil
}

// MarshalJSON serializa como duración legible.
func (d Duration) MarshalJSON() ([]byte, error) {
	return json.Marshal(time.Duration(d).String())
}

// Std devuelve el valor estándar.
func (d Duration) Std() time.Duration { return time.Duration(d) }

// Config es el esquema completo y cerrado.
type Config struct {
	Detect     Detect     `json:"detect"`
	Transport  Transport  `json:"transport"`
	Retry      Retry      `json:"retry"`
	Jobs       Jobs       `json:"jobs"`
	Limits     Limits     `json:"limits"`
	Validation Validation `json:"validate"`
	Export     Export     `json:"export"`
	Journal    Journal    `json:"journal"`
	FFprobe    FFprobe    `json:"ffprobe"`
	// Discovery es el grupo `discovery.*` (08 §1.4). Solo lo consume `discover`;
	// `scan`, `xtream` y `version` no lo leen ni cambian por su presencia.
	Discovery Discovery `json:"discovery"`
	// Storage configures the optional SQLite catalog index (D-A3, D-A6). It is a
	// closed schema section: unknown keys are rejected like the rest of Config.
	Storage Storage `json:"storage"`
	// Health configures the bounded, CLI-invoked health monitor (D-A7).
	Health Health `json:"health"`
	// EPG configures the XMLTV extension and its conservative matching (D-A9).
	EPG EPG `json:"epg"`
}

// EPG configures bounded XMLTV import and channel matching. It never changes
// validation state or export eligibility.
type EPG struct {
	MaxChannels     int     `json:"max_channels"`
	MaxProgrammes   int     `json:"max_programmes"`
	MaxFieldBytes   int     `json:"max_field_bytes"`
	RetentionDays   int     `json:"retention_days"`
	MatchByName     bool    `json:"match_by_name"`
	MatchConfidence float64 `json:"match_confidence"`
}

const (
	DefaultEPGMaxChannels     = 10000
	DefaultEPGMaxProgrammes   = 100000
	DefaultEPGMaxFieldBytes   = 512
	DefaultEPGRetentionDays   = 7
	DefaultEPGMatchByName     = true
	DefaultEPGMatchConfidence = 0.8
)

// Health configures the bounded health monitor. Health never changes
// contract.State or the D5 export matrix (D-A7).
type Health struct {
	FailureThreshold int      `json:"failure_threshold"`
	Window           Duration `json:"window"`
	Limit            int      `json:"limit"`
	Timeout          Duration `json:"timeout"`
}

const (
	DefaultHealthFailureThreshold = 3
	DefaultHealthWindow           = Duration(24 * time.Hour)
	DefaultHealthLimit            = 10
	DefaultHealthTimeout          = Duration(30 * time.Second)
)

type Detect struct {
	MinConfidence float64 `json:"min_confidence"`
}

type Transport struct {
	DNSTimeout     Duration `json:"dns_timeout"`
	ConnectTimeout Duration `json:"connect_timeout"`
	ReadTimeout    Duration `json:"read_timeout"`
	TLSTimeout     Duration `json:"tls_timeout"`
	MaxRedirects   int      `json:"max_redirects"`
	KeepAlive      bool     `json:"keep_alive"`
	AllowLoopback  bool     `json:"allow_loopback"`
}

type Retry struct {
	MaxAttempts  int      `json:"max_attempts"`
	Base         Duration `json:"base"`
	Cap          Duration `json:"cap"`
	TotalTimeout Duration `json:"total_timeout"`
	Seed         int64    `json:"seed"`
}

type Jobs struct {
	Workers      int      `json:"workers"`
	PerHost      int      `json:"per_host"`
	Queue        int      `json:"queue"`
	StallTimeout Duration `json:"stall_timeout"`
	MediaProcs   int      `json:"media_procs"`
}

type Limits struct {
	ManifestBytes    int64 `json:"manifest_bytes"`
	SegmentBytes     int64 `json:"segment_bytes"`
	ChannelBytes     int64 `json:"channel_bytes"`
	MaxEntries       int   `json:"max_entries"`
	ProbeOutputBytes int64 `json:"probe_output_bytes"`
	// SniffBytes acota la lectura inicial de detección y la muestra L3 de un stream
	// directo (default 32 KiB). Un stream en vivo nunca termina: leer channel_bytes
	// completos bloquearía la validación hasta agotar el presupuesto de red.
	SniffBytes int64 `json:"sniff_bytes"`
	// ProbePrefixBytes es el máximo de bytes locales que se entregan a L4 para un
	// stream directo remoto (default 256 KiB).
	ProbePrefixBytes int64 `json:"probe_prefix_bytes"`
	// DirectMinSampleBytes es la muestra mínima de un stream directo para considerarla
	// completa en L3 (default 2 KiB).
	DirectMinSampleBytes int64 `json:"direct_min_sample_bytes"`
	// MaxManifestSegments es el máximo de segmentos que se piden en la segunda ventana
	// de estabilidad de un manifiesto (default 10).
	MaxManifestSegments int `json:"max_manifest_segments"`
}

// Defaults documentados de los límites de sondeo.
const (
	DefaultSniffBytes           int64 = 32 << 10
	DefaultProbePrefixBytes     int64 = 256 << 10
	DefaultDirectMinSampleBytes int64 = 2048
	DefaultMaxManifestSegments  int   = 10
)

type Validation struct {
	AdvanceWindow    Duration `json:"advance_window"`
	AdvanceWindowMax Duration `json:"advance_window_max"`
	AdvanceMinMedia  Duration `json:"advance_min_media"`
	AdvanceMinUnits  int      `json:"advance_min_units"`
	StabilityWindow  Duration `json:"stability_window"`
	MinTracks        int      `json:"min_tracks"`
	DecodeErrorRatio float64  `json:"decode_error_ratio"`
	// DecodeSamplePackets es el tope global de paquetes de la invocación única de
	// L4 (`-read_intervals %+#N`) (default 200).
	DecodeSamplePackets int `json:"decode_sample_packets"`
	// DecodeMinPackets es el mínimo de unidades computables por pista para
	// evaluar su ratio de errores de decodificación (default 10).
	DecodeMinPackets int `json:"decode_min_packets"`
	// SlowStartThreshold es el TTFB máximo del intento exitoso de entrada antes
	// de emitir play.slow_start (default 5s).
	SlowStartThreshold Duration `json:"slow_start_threshold"`
	// MeasureSlack es el margen añadido a la ventana de avance al medir sobre un
	// buffer local prefetcheado (default 1s).
	MeasureSlack Duration `json:"measure_slack"`
}

// DefaultMeasureSlack es el margen documentado para la medición local de L5.
const DefaultMeasureSlack Duration = Duration(time.Second)

// Defaults documentados de la métrica de decodificación y del arranque lento.
const (
	DefaultDecodeSamplePackets int      = 200
	DefaultDecodeMinPackets    int      = 10
	DefaultSlowStartThreshold  Duration = Duration(5 * time.Second)
)

type Export struct {
	IncludeWarnings bool   `json:"include_warnings"`
	Output          string `json:"output"`
}

type Journal struct {
	Dir      string `json:"dir"`
	KeepRuns int    `json:"keep_runs"`
	State    bool   `json:"state"`
}

type FFprobe struct {
	Path string `json:"path"`
}

// Storage configures the SQLite catalog index. The SQLite journal mode is fixed
// to DELETE (no WAL artifacts) and the file/directory permissions are enforced
// by the catalog package (0600/0700).
type Storage struct {
	Path          string   `json:"path"`
	BusyTimeout   Duration `json:"busy_timeout"`
	RetentionDays int      `json:"retention_days"`
}

// Defaults for storage (D-A6).
const (
	DefaultStoragePath          = "catalog/scanneriptv.db"
	DefaultStorageBusyTimeout   = Duration(5 * time.Second)
	DefaultStorageRetentionDays = 30
)

// Default devuelve la configuración con los defaults documentados.
func Default() Config {
	return Config{
		Detect: Detect{MinConfidence: 0.8},
		Transport: Transport{
			DNSTimeout:     Duration(5 * time.Second),
			ConnectTimeout: Duration(5 * time.Second),
			ReadTimeout:    Duration(10 * time.Second),
			TLSTimeout:     Duration(5 * time.Second),
			MaxRedirects:   10,
			KeepAlive:      true,
			AllowLoopback:  false,
		},
		Retry: Retry{
			MaxAttempts:  3,
			Base:         Duration(500 * time.Millisecond),
			Cap:          Duration(8 * time.Second),
			TotalTimeout: Duration(60 * time.Second),
			Seed:         0,
		},
		Jobs: Jobs{
			Workers:      8,
			PerHost:      2,
			Queue:        32,
			StallTimeout: Duration(15 * time.Second),
			MediaProcs:   2,
		},
		Limits: Limits{
			ManifestBytes:        8 << 20,
			SegmentBytes:         4 << 20,
			ChannelBytes:         24 << 20,
			MaxEntries:           200000,
			ProbeOutputBytes:     256 << 10,
			SniffBytes:           DefaultSniffBytes,
			ProbePrefixBytes:     DefaultProbePrefixBytes,
			DirectMinSampleBytes: DefaultDirectMinSampleBytes,
			MaxManifestSegments:  DefaultMaxManifestSegments,
		},
		Validation: Validation{
			AdvanceWindow:       Duration(2 * time.Second),
			AdvanceWindowMax:    Duration(20 * time.Second),
			AdvanceMinMedia:     Duration(1 * time.Second),
			AdvanceMinUnits:     2,
			StabilityWindow:     Duration(10 * time.Second),
			MinTracks:           1,
			DecodeErrorRatio:    0.05,
			DecodeSamplePackets: DefaultDecodeSamplePackets,
			DecodeMinPackets:    DefaultDecodeMinPackets,
			SlowStartThreshold:  DefaultSlowStartThreshold,
			MeasureSlack:        DefaultMeasureSlack,
		},
		Export:    Export{IncludeWarnings: false, Output: "ListaIPTV.m3u"},
		Journal:   Journal{Dir: "runs", KeepRuns: 5, State: false},
		FFprobe:   FFprobe{Path: "ffprobe"},
		Discovery: defaultDiscovery(),
		Storage: Storage{
			Path:          DefaultStoragePath,
			BusyTimeout:   DefaultStorageBusyTimeout,
			RetentionDays: DefaultStorageRetentionDays,
		},
		Health: Health{
			FailureThreshold: DefaultHealthFailureThreshold,
			Window:           DefaultHealthWindow,
			Limit:            DefaultHealthLimit,
			Timeout:          DefaultHealthTimeout,
		},
		EPG: EPG{
			MaxChannels:     DefaultEPGMaxChannels,
			MaxProgrammes:   DefaultEPGMaxProgrammes,
			MaxFieldBytes:   DefaultEPGMaxFieldBytes,
			RetentionDays:   DefaultEPGRetentionDays,
			MatchByName:     DefaultEPGMatchByName,
			MatchConfidence: DefaultEPGMatchConfidence,
		},
	}
}

// ConfigError nombra la sección, la clave, el valor y el rango admitido.
type ConfigError struct {
	Section string
	Key     string
	Value   string
	Reason  string
}

func (e *ConfigError) Error() string {
	loc := e.Key
	if e.Section != "" {
		loc = e.Section + "." + e.Key
	}
	if e.Value != "" {
		return fmt.Sprintf("configuración inválida %s=%s: %s", loc, e.Value, e.Reason)
	}
	return fmt.Sprintf("configuración inválida %s: %s", loc, e.Reason)
}

// Load lee, decodifica estrictamente y valida el archivo. Un archivo vacío no es
// válido: usar Default() cuando no hay --config.
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("no se pudo leer --config: %w", err)
	}
	return Parse(bytes.NewReader(data))
}

// Parse decodifica sin aceptar claves desconocidas y luego valida.
func Parse(r io.Reader) (Config, error) {
	cfg := Default()
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return Config{}, fmt.Errorf("configuración inválida: %w", err)
	}
	if dec.More() {
		return Config{}, fmt.Errorf("configuración inválida: contenido extra tras el objeto JSON")
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// Validate aplica la tabla de rangos y relaciones del doc 03 §1.1.
func (c Config) Validate() error {
	d := func(v Duration) time.Duration { return time.Duration(v) }
	fail := func(section, key string, value any, reason string) error {
		return &ConfigError{Section: section, Key: key, Value: fmt.Sprint(value), Reason: reason}
	}
	pos := func(section, key string, v time.Duration) error {
		if v <= 0 {
			return fail(section, key, v, "debe ser > 0")
		}
		return nil
	}
	if !(c.Detect.MinConfidence > 0 && c.Detect.MinConfidence <= 1) {
		return fail("detect", "min_confidence", c.Detect.MinConfidence, "rango (0, 1]")
	}
	total := d(c.Retry.TotalTimeout)
	if err := pos("retry", "total_timeout", total); err != nil {
		return err
	}
	for _, k := range []struct {
		name string
		v    Duration
	}{
		{"dns_timeout", c.Transport.DNSTimeout},
		{"connect_timeout", c.Transport.ConnectTimeout},
		{"read_timeout", c.Transport.ReadTimeout},
		{"tls_timeout", c.Transport.TLSTimeout},
	} {
		if d(k.v) <= 0 {
			return fail("transport", k.name, d(k.v), "debe ser > 0")
		}
		if d(k.v) > total {
			return fail("transport", k.name, d(k.v), "no puede superar retry.total_timeout")
		}
	}
	if c.Transport.MaxRedirects < 0 || c.Transport.MaxRedirects > 20 {
		return fail("transport", "max_redirects", c.Transport.MaxRedirects, "rango 0–20")
	}
	if c.Retry.MaxAttempts < 1 || c.Retry.MaxAttempts > 10 {
		return fail("retry", "max_attempts", c.Retry.MaxAttempts, "rango 1–10")
	}
	if d(c.Retry.Base) <= 0 || d(c.Retry.Base) > d(c.Retry.Cap) {
		return fail("retry", "base", d(c.Retry.Base), "debe ser > 0 y ≤ retry.cap")
	}
	if err := pos("retry", "cap", d(c.Retry.Cap)); err != nil {
		return err
	}
	if c.Jobs.Workers < 1 || c.Jobs.Workers > 64 {
		return fail("jobs", "workers", c.Jobs.Workers, "rango 1–64")
	}
	if c.Jobs.PerHost < 1 || c.Jobs.PerHost > c.Jobs.Workers {
		return fail("jobs", "per_host", c.Jobs.PerHost, "debe ser ≥ 1 y ≤ jobs.workers")
	}
	if c.Jobs.Queue < 1 || c.Jobs.Queue > 4096 {
		return fail("jobs", "queue", c.Jobs.Queue, "rango 1–4096")
	}
	if err := pos("jobs", "stall_timeout", d(c.Jobs.StallTimeout)); err != nil {
		return err
	}
	if c.Jobs.MediaProcs < 1 || c.Jobs.MediaProcs > c.Jobs.Workers {
		return fail("jobs", "media_procs", c.Jobs.MediaProcs, "debe ser ≥ 1 y ≤ jobs.workers")
	}
	if c.Limits.ManifestBytes <= 0 {
		return fail("limits", "manifest_bytes", c.Limits.ManifestBytes, "debe ser > 0")
	}
	if c.Limits.SegmentBytes <= 0 || c.Limits.SegmentBytes > c.Limits.ChannelBytes {
		return fail("limits", "segment_bytes", c.Limits.SegmentBytes, "debe ser > 0 y ≤ limits.channel_bytes")
	}
	if c.Limits.ChannelBytes < c.Limits.ManifestBytes {
		return fail("limits", "channel_bytes", c.Limits.ChannelBytes, "debe ser ≥ limits.manifest_bytes")
	}
	if c.Limits.MaxEntries <= 0 {
		return fail("limits", "max_entries", c.Limits.MaxEntries, "debe ser > 0")
	}
	if c.Limits.ProbeOutputBytes <= 0 {
		return fail("limits", "probe_output_bytes", c.Limits.ProbeOutputBytes, "debe ser > 0")
	}
	if c.Limits.SniffBytes <= 0 {
		return fail("limits", "sniff_bytes", c.Limits.SniffBytes, "debe ser > 0")
	}
	if c.Limits.ProbePrefixBytes <= 0 {
		return fail("limits", "probe_prefix_bytes", c.Limits.ProbePrefixBytes, "debe ser > 0")
	}
	if c.Limits.DirectMinSampleBytes <= 0 {
		return fail("limits", "direct_min_sample_bytes", c.Limits.DirectMinSampleBytes, "debe ser > 0")
	}
	if c.Limits.MaxManifestSegments <= 0 {
		return fail("limits", "max_manifest_segments", c.Limits.MaxManifestSegments, "debe ser > 0")
	}
	aw, awm := d(c.Validation.AdvanceWindow), d(c.Validation.AdvanceWindowMax)
	if aw < time.Second || aw > 15*time.Second {
		return fail("validate", "advance_window", aw, "rango 1s–15s")
	}
	if awm < aw {
		return fail("validate", "advance_window_max", awm, "debe ser ≥ validate.advance_window")
	}
	if d(c.Validation.AdvanceMinMedia) <= 0 || d(c.Validation.AdvanceMinMedia) > aw {
		return fail("validate", "advance_min_media", d(c.Validation.AdvanceMinMedia), "debe ser > 0 y ≤ validate.advance_window")
	}
	if c.Validation.AdvanceMinUnits < 2 || c.Validation.AdvanceMinUnits > 10 {
		return fail("validate", "advance_min_units", c.Validation.AdvanceMinUnits, "rango 2–10")
	}
	if d(c.Validation.StabilityWindow) < aw {
		return fail("validate", "stability_window", d(c.Validation.StabilityWindow), "debe ser ≥ validate.advance_window")
	}
	if c.Validation.MinTracks < 1 || c.Validation.MinTracks > 8 {
		return fail("validate", "min_tracks", c.Validation.MinTracks, "rango 1–8")
	}
	if c.Validation.DecodeErrorRatio < 0 || c.Validation.DecodeErrorRatio > 1 {
		return fail("validate", "decode_error_ratio", c.Validation.DecodeErrorRatio, "rango 0–1")
	}
	if c.Validation.DecodeSamplePackets < 50 || c.Validation.DecodeSamplePackets > 300 {
		return fail("validate", "decode_sample_packets", c.Validation.DecodeSamplePackets, "rango 50–300")
	}
	if c.Limits.ProbeOutputBytes < 1024*int64(c.Validation.DecodeSamplePackets) {
		return fail("limits", "probe_output_bytes", c.Limits.ProbeOutputBytes,
			"debe ser ≥ 1024 × validate.decode_sample_packets")
	}
	if c.Validation.DecodeMinPackets < 5 || c.Validation.DecodeMinPackets > c.Validation.DecodeSamplePackets {
		return fail("validate", "decode_min_packets", c.Validation.DecodeMinPackets,
			"rango 5–validate.decode_sample_packets")
	}
	if d(c.Validation.SlowStartThreshold) <= 0 {
		return fail("validate", "slow_start_threshold", d(c.Validation.SlowStartThreshold), "debe ser > 0")
	}
	sniffBudget := d(c.Transport.ReadTimeout)
	if total < sniffBudget {
		sniffBudget = total
	}
	if d(c.Validation.SlowStartThreshold) >= sniffBudget {
		return fail("validate", "slow_start_threshold", d(c.Validation.SlowStartThreshold),
			"debe ser < min(transport.read_timeout, retry.total_timeout)")
	}
	if err := pos("validate", "measure_slack", d(c.Validation.MeasureSlack)); err != nil {
		return err
	}
	if strings.TrimSpace(c.Export.Output) == "" {
		return fail("export", "output", c.Export.Output, "no puede estar vacío")
	}
	if strings.TrimSpace(c.Journal.Dir) == "" {
		return fail("journal", "dir", c.Journal.Dir, "no puede estar vacío")
	}
	if c.Journal.KeepRuns < 1 || c.Journal.KeepRuns > 100 {
		return fail("journal", "keep_runs", c.Journal.KeepRuns, "rango 1–100")
	}
	if strings.TrimSpace(c.FFprobe.Path) == "" {
		return fail("ffprobe", "path", c.FFprobe.Path, "no puede estar vacío")
	}
	if err := c.Discovery.validate(); err != nil {
		return err
	}
	if strings.TrimSpace(c.Storage.Path) == "" {
		return fail("storage", "path", c.Storage.Path, "cannot be empty")
	}
	if d(c.Storage.BusyTimeout) <= 0 || d(c.Storage.BusyTimeout) > time.Minute {
		return fail("storage", "busy_timeout", c.Storage.BusyTimeout, "range (0s, 60s]")
	}
	if c.Storage.RetentionDays < 1 || c.Storage.RetentionDays > 3650 {
		return fail("storage", "retention_days", c.Storage.RetentionDays, "range 1–3650")
	}
	if c.Health.FailureThreshold < 1 || c.Health.FailureThreshold > 100 {
		return fail("health", "failure_threshold", c.Health.FailureThreshold, "range 1–100")
	}
	if d(c.Health.Window) <= 0 || d(c.Health.Window) > 30*24*time.Hour {
		return fail("health", "window", c.Health.Window, "range (0s, 720h]")
	}
	if c.Health.Limit < 1 || c.Health.Limit > 10000 {
		return fail("health", "limit", c.Health.Limit, "range 1–10000")
	}
	if d(c.Health.Timeout) <= 0 || d(c.Health.Timeout) > 10*time.Minute {
		return fail("health", "timeout", c.Health.Timeout, "range (0s, 10m]")
	}
	if c.EPG.MaxChannels < 1 || c.EPG.MaxChannels > 1000000 {
		return fail("epg", "max_channels", c.EPG.MaxChannels, "range 1–1000000")
	}
	if c.EPG.MaxProgrammes < 1 || c.EPG.MaxProgrammes > 10000000 {
		return fail("epg", "max_programmes", c.EPG.MaxProgrammes, "range 1–10000000")
	}
	if c.EPG.MaxFieldBytes < 16 || c.EPG.MaxFieldBytes > 4096 {
		return fail("epg", "max_field_bytes", c.EPG.MaxFieldBytes, "range 16–4096")
	}
	if c.EPG.RetentionDays < 1 || c.EPG.RetentionDays > 365 {
		return fail("epg", "retention_days", c.EPG.RetentionDays, "range 1–365")
	}
	if c.EPG.MatchConfidence < 0 || c.EPG.MatchConfidence > 1 {
		return fail("epg", "match_confidence", c.EPG.MatchConfidence, "range 0–1")
	}
	return nil
}

// Clone devuelve una copia independiente. Discovery contiene slices y debe copiarse
// en profundidad para que mutar el clon no altere el original.
func (c Config) Clone() Config {
	out := c
	out.Discovery.Providers = append([]string(nil), c.Discovery.Providers...)
	out.Discovery.Seeds = append([]string(nil), c.Discovery.Seeds...)
	out.Discovery.AllowedSchemes = append([]string(nil), c.Discovery.AllowedSchemes...)
	out.Discovery.AllowedContentTypes = append([]string(nil), c.Discovery.AllowedContentTypes...)
	return out
}

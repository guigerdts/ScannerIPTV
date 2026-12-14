// Package media implementa L4 (ffprobe, una sola vez) y L5 (avance medido por nuestro
// propio lector de timestamps).
//
// ffprobe no hace red: recibe siempre un archivo local con bytes que ya pasaron por
// nuestro transporte (guarda SSRF, límites y redirecciones controladas). Así un
// manifiesto que apunte a un destino interno no puede provocar que el proceso externo
// se conecte a él, ni seguir redirecciones por su cuenta, ni pedir recursos
// secundarios. ffprobe tampoco se usa para L5.
package media

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// Settings configura los procesos de media.
type Settings struct {
	Binary   string // ruta o nombre de ffprobe
	MaxProcs int    // procesos de media simultáneos en todo el proceso (doc 03 §5)
	Timeout  time.Duration
	// OutputBytes acota la salida JSON de ffprobe (limits.probe_output_bytes).
	OutputBytes int64
	// Fetcher lo usa el lector L5; el prober no lo necesita.
	Fetcher contract.Fetcher
	// L5: límites de medición para no leer indefinidamente.
	MaxUnits     int           // unidades de media suficientes para cerrar la medición
	MaxMediaSpan time.Duration // avance de media suficiente para cerrar la medición
	MaxGap       time.Duration // salto de PTS que cuenta como discontinuidad
}

func (s Settings) withDefaults() Settings {
	if s.Binary == "" {
		s.Binary = "ffprobe"
	}
	if s.MaxProcs <= 0 {
		s.MaxProcs = 2
	}
	if s.Timeout <= 0 {
		s.Timeout = 15 * time.Second
	}
	if s.MaxUnits <= 0 {
		s.MaxUnits = 200
	}
	if s.MaxMediaSpan <= 0 {
		s.MaxMediaSpan = 10 * time.Second
	}
	if s.MaxGap <= 0 {
		s.MaxGap = 2 * time.Second
	}
	if s.OutputBytes <= 0 {
		s.OutputBytes = 256 << 10
	}
	return s
}

// Prober implementa contract.Prober con ffprobe. Solo L4.
type Prober struct {
	settings Settings
	sem      chan struct{}
}

// NewProber construye el prober con el tope global de procesos.
func NewProber(s Settings) *Prober {
	s = s.withDefaults()
	return &Prober{settings: s, sem: make(chan struct{}, s.MaxProcs)}
}

// Kind informa que este prober no aporta avance.
func (p *Prober) Kind() contract.Kind { return contract.KindDirectStream }

type probeJSON struct {
	Streams []struct {
		CodecType string `json:"codec_type"`
		CodecName string `json:"codec_name"`
	} `json:"streams"`
}

// Probe ejecuta ffprobe una vez, acotado por presupuesto y por el tope de procesos.
func (p *Prober) Probe(ctx context.Context, req contract.ProbeRequest, b contract.Budget) (contract.ProbeResult, error) {
	select {
	case p.sem <- struct{}{}:
		defer func() { <-p.sem }()
	case <-ctx.Done():
		return contract.ProbeResult{}, apperr.Wrap(contract.ClassCancelled, "probe", "ctx.cancelled", false, ctx.Err())
	}

	timeout := p.settings.Timeout
	if b.MaxDuration > 0 && b.MaxDuration < timeout {
		timeout = b.MaxDuration
	}
	if !b.Deadline.IsZero() {
		if d := time.Until(b.Deadline); d < timeout {
			timeout = d
		}
	}
	if timeout <= 0 {
		return contract.ProbeResult{}, apperr.New(contract.ClassTimeout, "probe", "budget.exhausted", false, "sin tiempo para L4")
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Barrera técnica: ffprobe solo interpreta archivos locales. Cualquier valor con
	// esquema (http://, https://, file://, rtmp://…) se rechaza aquí, antes de crear el
	// proceso, de modo que ningún llamador futuro pueda devolverle capacidad de red.
	path, perr := localProbePath(req.File)
	if perr != nil {
		return contract.ProbeResult{}, perr
	}

	args := []string{
		"-v", "error",
		// Barrera de defensa en profundidad: aunque el contenido sea un manifiesto,
		// ffprobe no puede abrir ningún protocolo de red; solo el archivo local.
		"-protocol_whitelist", "file",
		"-print_format", "json",
		"-show_entries", "stream=codec_type,codec_name",
		"-i", path,
	}

	cmd := exec.CommandContext(pctx, p.settings.Binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &limitedWriter{w: &stdout, n: p.settings.OutputBytes}
	cmd.Stderr = &limitedWriter{w: &stderr, n: 4 << 10}
	err := cmd.Run()
	if err != nil {
		// Nunca propagar stdout/stderr crudos: pueden traer la URL con credenciales.
		if pctx.Err() == context.DeadlineExceeded {
			return contract.ProbeResult{}, apperr.New(contract.ClassTimeout, "probe", "probe.timeout", true, "ffprobe agotó el tiempo")
		}
		if ctx.Err() == context.Canceled {
			return contract.ProbeResult{}, apperr.Wrap(contract.ClassCancelled, "probe", "ctx.cancelled", false, ctx.Err())
		}
		return contract.ProbeResult{}, apperr.New(contract.ClassFormat, "probe", "probe.failed", false,
			"ffprobe no pudo interpretar el medio local")
	}

	var out probeJSON
	if err := json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return contract.ProbeResult{}, apperr.New(contract.ClassFormat, "probe", "probe.bad_json", false, "salida de ffprobe ilegible")
	}
	res := contract.ProbeResult{Level: contract.LevelProbe}
	for _, s := range out.Streams {
		res.Tracks = append(res.Tracks, contract.Track{Type: s.CodecType, Codec: s.CodecName})
	}
	if len(res.Tracks) == 0 {
		return res, apperr.New(contract.ClassFormat, "probe", "probe.no_tracks", false, "ffprobe no reportó pistas")
	}
	return res, nil
}

// localProbePath valida que la entrada de L4 sea un archivo local existente.
//
// No es una comprobación cosmética: es la garantía de que ffprobe no recibe nunca una
// URL y, por tanto, no puede conectarse a un destino interno ni seguir redirecciones.
func localProbePath(file string) (string, *contract.Error) {
	f := strings.TrimSpace(file)
	if f == "" {
		return "", apperr.New(contract.ClassInternal, "probe", "probe.no_input", false, "sin archivo local para L4")
	}
	if strings.Contains(f, "://") {
		return "", apperr.New(contract.ClassInternal, "probe", "probe.remote_input_rejected", false,
			"L4 solo acepta archivos locales; ffprobe no hace red")
	}
	info, err := os.Stat(f)
	if err != nil {
		return "", apperr.New(contract.ClassInternal, "probe", "probe.no_input", false, "archivo local para L4 inaccesible")
	}
	if info.IsDir() {
		return "", apperr.New(contract.ClassInternal, "probe", "probe.no_input", false, "L4 necesita un archivo, no un directorio")
	}
	// Barrera de contenido: un cuerpo descargado puede ser en sí un manifiesto
	// (#EXTM3U, MPD o XMLTV) que dirigiría a ffprobe a pedir recursos secundarios
	// remotos. Se rechaza antes de crear el proceso.
	if manifest, rerr := fileLooksLikeManifest(f); rerr == nil && manifest {
		return "", apperr.New(contract.ClassInternal, "probe", "probe.remote_input_rejected", false,
			"L4 rechaza un archivo cuyo contenido es un manifiesto, no un medio")
	}
	return f, nil
}

// fileLooksLikeManifest lee un prefijo acotado y decide si el contenido es un
// manifiesto/lista en lugar de un medio. Es la comprobación que impide que ffprobe
// interprete un segmento malicioso como HLS/DASH y salga a la red.
func fileLooksLikeManifest(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 1024)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return false, err
	}
	head = bytes.TrimPrefix(head[:n], []byte{0xEF, 0xBB, 0xBF}) // BOM UTF-8
	s := strings.TrimLeft(string(head), " \t\r\n")
	if strings.HasPrefix(s, "#EXTM3U") || strings.HasPrefix(s, "#EXT-X-") {
		return true, nil
	}
	if strings.HasPrefix(s, "<?xml") || strings.Contains(s, "<MPD") {
		return true, nil
	}
	return false, nil
}

// limitedWriter descarta lo que excede n bytes pero informa la escritura como exitosa.
type limitedWriter struct {
	w io.Writer
	n int64
}

func (l *limitedWriter) Write(p []byte) (int, error) {
	if l.n <= 0 {
		return len(p), nil
	}
	if int64(len(p)) > l.n {
		p = p[:l.n]
	}
	n, err := l.w.Write(p)
	l.n -= int64(n)
	if err != nil {
		return n, err
	}
	return len(p), nil
}

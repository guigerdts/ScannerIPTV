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
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// decodeSampleDefault es el tope documentado de paquetes de la invocación L4
// (validate.decode_sample_packets).
const decodeSampleDefault = 200

// stderrRetainBytes es el máximo que se conserva de stderr; nunca se interpreta.
const stderrRetainBytes = 4 << 10

// decodeTimestampToleranceUS es la tolerancia fija de emparejamiento (1 ms).
const decodeTimestampToleranceUS = 1000

// Settings configura los procesos de media.
type Settings struct {
	Binary   string // ruta o nombre de ffprobe
	MaxProcs int    // procesos de media simultáneos en todo el proceso (doc 03 §5)
	Timeout  time.Duration
	// OutputBytes acota la salida JSON de ffprobe (limits.probe_output_bytes).
	OutputBytes int64
	// DecodeSamplePackets es el tope global de paquetes de la invocación única
	// de L4 (-read_intervals %+#N) (validate.decode_sample_packets).
	DecodeSamplePackets int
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
	if s.DecodeSamplePackets <= 0 {
		s.DecodeSamplePackets = decodeSampleDefault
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
	Streams []probeStream `json:"streams"`
	// Se usan punteros para distinguir la presencia de la clave (aunque sea un
	// array vacío) de su ausencia: una métrica no reconocida no se confunde con
	// una muestra limpia.
	PacketsAndFrames *[]probeCombined `json:"packets_and_frames"`
	Packets          *[]probePacket   `json:"packets"`
	Frames           *[]probeFrame    `json:"frames"`
}

type probeStream struct {
	Index     int    `json:"index"`
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
}

type probeCombined struct {
	Type        string         `json:"type"`
	StreamIndex int            `json:"stream_index"`
	PtsTime     probeTimestamp `json:"pts_time"`
	BestEffort  probeTimestamp `json:"best_effort_timestamp_time"`
	Flags       string         `json:"flags"`
}

type probePacket struct {
	StreamIndex int            `json:"stream_index"`
	PtsTime     probeTimestamp `json:"pts_time"`
	Flags       string         `json:"flags"`
}

type probeFrame struct {
	StreamIndex int            `json:"stream_index"`
	PtsTime     probeTimestamp `json:"pts_time"`
	BestEffort  probeTimestamp `json:"best_effort_timestamp_time"`
}

// probeTimestamp acepta un instante en segundos (cadena o número JSON) y lo
// redondea a microsegundos enteros. ok=false si el campo falta, es null o no es
// numérico (p. ej. "N/A").
type probeTimestamp struct {
	us int64
	ok bool
}

func (t *probeTimestamp) UnmarshalJSON(b []byte) error {
	t.us, t.ok = 0, false
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" || s == `""` || s == `"N/A"` {
		return nil
	}
	if strings.HasPrefix(s, `"`) {
		var q string
		if err := json.Unmarshal(b, &q); err != nil {
			return nil
		}
		s = strings.TrimSpace(q)
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	t.us = int64(math.Round(f * 1e6))
	t.ok = true
	return nil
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
		"-err_detect", "explode",
		"-show_streams", "-show_packets", "-show_frames",
		"-show_entries", "stream=index,codec_type,codec_name:packet=stream_index,pts_time,flags:frame=stream_index,pts_time,best_effort_timestamp_time",
		"-read_intervals", fmt.Sprintf("%%+#%d", p.settings.DecodeSamplePackets),
		"-i", path,
	}

	cmd := exec.CommandContext(pctx, p.settings.Binary, args...)
	stdout := &boundedWriter{remaining: p.settings.OutputBytes}
	stderr := &boundedWriter{remaining: stderrRetainBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	runErr := cmd.Run()
	if runErr != nil {
		// Nunca propagar stdout/stderr crudos: pueden traer la URL con credenciales.
		if pctx.Err() == context.DeadlineExceeded {
			return contract.ProbeResult{}, apperr.New(contract.ClassTimeout, "probe", "probe.timeout", true, "ffprobe agotó el tiempo")
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			return contract.ProbeResult{}, apperr.Wrap(contract.ClassCancelled, "probe", "ctx.cancelled", false, ctx.Err())
		}
		if stdout.truncated {
			return contract.ProbeResult{Level: contract.LevelProbe, OutputTruncated: true}, nil
		}
		return contract.ProbeResult{}, apperr.New(contract.ClassFormat, "probe", "probe.failed", false,
			"ffprobe no pudo interpretar el medio local")
	}
	if stdout.truncated {
		return contract.ProbeResult{Level: contract.LevelProbe, OutputTruncated: true}, nil
	}

	var out probeJSON
	if err := json.Unmarshal(stdout.w.Bytes(), &out); err != nil {
		return contract.ProbeResult{}, apperr.New(contract.ClassFormat, "probe", "probe.bad_json", false, "salida de ffprobe ilegible")
	}
	res := contract.ProbeResult{Level: contract.LevelProbe}
	for _, s := range out.Streams {
		res.Tracks = append(res.Tracks, contract.Track{Type: s.CodecType, Codec: s.CodecName})
	}
	if len(res.Tracks) == 0 {
		return res, apperr.New(contract.ClassFormat, "probe", "probe.no_tracks", false, "ffprobe no reportó pistas")
	}
	res.TrackDecode, res.DecodeMetricAvailable = parseTrackDecode(out)
	return res, nil
}

// parseTrackDecode calcula la métrica por pista A/V de la muestra. Devuelve
// available=false si el JSON válido no trae ni packets_and_frames ni el par
// packets/frames; en ese caso no se infiere E=0 ni un veredicto por ratio.
//
// La regla es por pista: U_t son los paquetes con PTS numérico y sin flag D;
// F_t son los frames con timestamp numérico menos un frame por paquete D con PTS
// numérico (retirado uno a uno con tolerancia 1 ms antes de emparejar); E_t son
// los paquetes computables sin frame propio, emparejados uno a uno por
// multiplicidad y tolerancia 1 ms, descartando frames sobrantes.
func parseTrackDecode(out probeJSON) ([]contract.ProbeTrackDecode, bool) {
	var packets []probePacket
	var frames []probeFrame
	switch {
	case out.PacketsAndFrames != nil:
		for _, e := range *out.PacketsAndFrames {
			switch e.Type {
			case "packet":
				packets = append(packets, probePacket{StreamIndex: e.StreamIndex, PtsTime: e.PtsTime, Flags: e.Flags})
			case "frame":
				frames = append(frames, probeFrame{StreamIndex: e.StreamIndex, PtsTime: e.PtsTime, BestEffort: e.BestEffort})
			}
		}
	case out.Packets != nil && out.Frames != nil:
		packets = append(packets, *out.Packets...)
		frames = append(frames, *out.Frames...)
	default:
		return nil, false
	}

	packetsByStream := map[int][]probePacket{}
	for _, p := range packets {
		packetsByStream[p.StreamIndex] = append(packetsByStream[p.StreamIndex], p)
	}
	framesByStream := map[int][]probeFrame{}
	for _, f := range frames {
		framesByStream[f.StreamIndex] = append(framesByStream[f.StreamIndex], f)
	}

	var tracks []contract.ProbeTrackDecode
	for _, s := range out.Streams {
		if s.CodecType != "video" && s.CodecType != "audio" {
			continue
		}
		var units, dpts []int64
		for _, p := range packetsByStream[s.Index] {
			if !p.PtsTime.ok {
				continue
			}
			if strings.Contains(p.Flags, "D") {
				dpts = append(dpts, p.PtsTime.us)
				continue
			}
			units = append(units, p.PtsTime.us)
		}
		var rawFrames []int64
		for _, f := range framesByStream[s.Index] {
			us, ok := f.PtsTime.us, f.PtsTime.ok
			if !ok {
				us, ok = f.BestEffort.us, f.BestEffort.ok
			}
			if ok {
				rawFrames = append(rawFrames, us)
			}
		}
		sort.Slice(units, func(i, j int) bool { return units[i] < units[j] })
		sort.Slice(dpts, func(i, j int) bool { return dpts[i] < dpts[j] })
		sort.Slice(rawFrames, func(i, j int) bool { return rawFrames[i] < rawFrames[j] })
		framesAfterD := removeFramesForD(rawFrames, dpts)
		tracks = append(tracks, contract.ProbeTrackDecode{
			StreamIndex: s.Index,
			Type:        s.CodecType,
			Units:       len(units),
			Frames:      len(framesAfterD),
			Errors:      countMissingFrames(units, framesAfterD),
		})
	}
	return tracks, true
}

// removeFramesForD retira de frames (ordenado, con duplicados) un frame por cada
// paquete D con PTS numérico (dpts ordenado), uno a uno y con tolerancia de 1 ms.
// Un paquete D sin frame dentro de la tolerancia no altera F_t ni cuenta error.
func removeFramesForD(frames, dpts []int64) []int64 {
	kept := make([]int64, 0, len(frames))
	i, j := 0, 0
	for i < len(dpts) && j < len(frames) {
		d, f := dpts[i], frames[j]
		switch {
		case d < f-decodeTimestampToleranceUS:
			i++
		case f < d-decodeTimestampToleranceUS:
			kept = append(kept, f)
			j++
		default:
			i++
			j++
		}
	}
	kept = append(kept, frames[j:]...)
	return kept
}

// countMissingFrames empareja paquetes computables y frames por multiplicidad,
// uno a uno y con tolerancia de 1 ms, y cuenta los paquetes sin frame propio.
// Los frames sobrantes se descartan y no compensan déficits.
func countMissingFrames(packets, frames []int64) int {
	errs := 0
	i, j := 0, 0
	for i < len(packets) && j < len(frames) {
		p, f := packets[i], frames[j]
		switch {
		case p < f-decodeTimestampToleranceUS:
			errs++
			i++
		case f < p-decodeTimestampToleranceUS:
			j++
		default:
			i++
			j++
		}
	}
	errs += len(packets) - i
	return errs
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

// boundedWriter conserva hasta remaining bytes y descarta el resto. Acepta
// siempre la escritura completa (len(p), nil) para que un límite de recursos
// nunca se convierta en short write ni en probe.failed; marca truncated si la
// salida excede el tope. stderr usa el mismo tipo y nunca se interpreta.
type boundedWriter struct {
	w         bytes.Buffer
	remaining int64
	truncated bool
}

func (b *boundedWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if b.remaining <= 0 {
		b.truncated = true
		return len(p), nil
	}
	keep := p
	if int64(len(keep)) > b.remaining {
		keep = keep[:b.remaining]
		b.truncated = true
	}
	_, _ = b.w.Write(keep)
	b.remaining -= int64(len(keep))
	return len(p), nil
}

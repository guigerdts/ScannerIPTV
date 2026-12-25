package media

import (
	"context"
	"encoding/binary"
	"io"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
	"scanneriptv/internal/detect"
)

// AdvanceReader implementa contract.AdvanceReader: mide avance real leyendo los
// timestamps del propio flujo. No invoca ffprobe.
type AdvanceReader struct {
	settings Settings
}

// NewAdvanceReader construye el lector L5. Settings.Fetcher es obligatorio.
func NewAdvanceReader(s Settings) *AdvanceReader {
	return &AdvanceReader{settings: s.withDefaults()}
}

// Kind informa el tipo de medio que mide.
func (a *AdvanceReader) Kind() contract.Kind { return contract.KindDirectStream }

// Measure lee el flujo hasta agotar el presupuesto o alcanzar los límites de
// medición, y devuelve la evidencia observable. Un error de red se devuelve junto
// con la evidencia parcial ya obtenida.
func (a *AdvanceReader) Measure(ctx context.Context, ch contract.Channel, b contract.Budget) (contract.Advance, []contract.Warning, error) {
	if a.settings.Fetcher == nil {
		return contract.Advance{}, nil, apperr.New(contract.ClassInternal, "measure", "fetcher.missing", false, "sin fetcher configurado")
	}
	timeout := a.settings.Timeout
	if b.MaxDuration > 0 && b.MaxDuration < timeout {
		timeout = b.MaxDuration
	}
	if !b.Deadline.IsZero() {
		if d := time.Until(b.Deadline); d < timeout {
			timeout = d
		}
	}
	if timeout <= 0 {
		return contract.Advance{}, nil, apperr.New(contract.ClassTimeout, "measure", "budget.exhausted", false, "sin tiempo para L5")
	}
	mctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	startWall := time.Now()

	maxBytes := b.MaxBytes
	if maxBytes <= 0 {
		maxBytes = 8 << 20
	}
	resp, err := a.settings.Fetcher.Get(mctx, contract.FetchRequest{
		URL:      ch.URL,
		Headers:  ch.HTTP,
		MaxBytes: maxBytes,
	})
	if err != nil {
		return contract.Advance{}, nil, err
	}
	defer resp.Body.Close()

	headSize := int64(4096)
	if maxBytes < headSize {
		headSize = maxBytes
	}
	head := make([]byte, headSize)
	n, rerr := io.ReadFull(resp.Body, head)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return contract.Advance{}, nil, apperr.FromNet("measure", rerr)
	}
	head = head[:n]

	kind := containerKind(head, resp.Header)
	body := io.MultiReader(bytesReader(head), io.LimitReader(resp.Body, maxBytes-int64(n)))

	var adv contract.Advance
	switch kind {
	case contract.KindMPEGTS:
		adv, err = a.measureTS(mctx, body, maxBytes)
	case contract.KindDirectStream:
		adv, err = a.measureMP4(mctx, body, maxBytes)
	default:
		// Sin contenedor reconocible no hay timestamps que medir; no se inventa avance.
		adv = contract.Advance{}
	}
	if err != nil {
		adv.Wall = time.Since(startWall)
		return adv, nil, err
	}
	adv.Wall = time.Since(startWall)
	// Continuous sólo se sostiene si la lectura realmente ocupó la ventana completa.
	// Un archivo finito o una fuente que termina antes se juzga por unidades y span,
	// nunca por un tiempo de pared que no ocurrió.
	if adv.Continuous && adv.Wall < b.MaxDuration {
		adv.Continuous = false
	}
	return adv, nil, nil
}

func bytesReader(b []byte) io.Reader { return &sliceReader{b: b} }

type sliceReader struct {
	b []byte
	i int
}

func (r *sliceReader) Read(p []byte) (int, error) {
	if r.i >= len(r.b) {
		return 0, io.EOF
	}
	n := copy(p, r.b[r.i:])
	r.i += n
	return n, nil
}

// containerKind reconoce TS y fMP4 sin fiarse de la extensión.
func containerKind(head []byte, hdr map[string][]string) contract.Kind {
	d := detect.New(0.5).Detect(head, hdr, "")
	if d.Kind == contract.KindMPEGTS {
		return contract.KindMPEGTS
	}
	if len(head) >= 12 && string(head[4:8]) == "ftyp" {
		return contract.KindDirectStream
	}
	if len(head) >= 8 && (string(head[4:8]) == "moof" || string(head[4:8]) == "moov") {
		return contract.KindDirectStream
	}
	if isTSSync(head) {
		return contract.KindMPEGTS
	}
	return contract.KindUnknown
}

func isTSSync(b []byte) bool {
	if len(b) < 377 {
		return len(b) > 0 && b[0] == 0x47
	}
	return b[0] == 0x47 && b[188] == 0x47 && b[376] == 0x47
}

const tsPacketSize = 188
const ptsMod = int64(1) << 33

// measureTS recorre paquetes TS y extrae PTS de los encabezados PES.
func (a *AdvanceReader) measureTS(ctx context.Context, r io.Reader, maxBytes int64) (contract.Advance, error) {
	refPID := -1
	var first, last int64 = 0, 0
	units, gaps := 0, 0
	seen := false

	buf := make([]byte, tsPacketSize*64)
	var acc []byte
	var read int64
	for {
		select {
		case <-ctx.Done():
			return summarizeTS(seen, first, last, units, gaps), apperr.Wrap(contract.ClassTimeout, "measure", "advance.timeout", true, ctx.Err())
		default:
		}
		if read >= maxBytes || (units >= a.settings.MaxUnits && ptsDuration(last-first) >= a.settings.MaxMediaSpan) {
			break
		}
		n, err := r.Read(buf)
		if n > 0 {
			read += int64(n)
			acc = append(acc, buf[:n]...)
			acc = alignTS(acc)
			refPID, first, last, units, gaps, seen = a.scanTS(acc, refPID, first, last, units, gaps, seen)
			acc = trimTS(acc)
		}
		if err != nil {
			if err == io.EOF {
				break
			}
			return summarizeTS(seen, first, last, units, gaps), apperr.FromNet("measure", err)
		}
	}
	return summarizeTS(seen, first, last, units, gaps), nil
}

// scanTS procesa todos los paquetes completos alineados en acc.
func (a *AdvanceReader) scanTS(acc []byte, refPID int, first, last int64, units, gaps int, seen bool) (int, int64, int64, int, int, bool) {
	for len(acc) >= tsPacketSize {
		if acc[0] != 0x47 {
			// Resincronizar: buscar el próximo 0x47 con continuidad.
			idx := resyncOffset(acc)
			if idx <= 0 {
				return refPID, first, last, units, gaps, seen
			}
			acc = acc[idx:]
			continue
		}
		p := acc[:tsPacketSize]
		pusi := p[1]&0x40 != 0
		pid := int(p[1]&0x1f)<<8 | int(p[2])
		afc := (p[3] >> 4) & 0x3
		off := 4
		if afc&0x2 != 0 {
			off += 1 + int(p[4])
		}
		if pusi && afc&0x1 != 0 && off+14 <= tsPacketSize && pid != 0x1fff {
			pl := p[off:]
			if pl[0] == 0 && pl[1] == 0 && pl[2] == 1 {
				sid := pl[3]
				if (sid >= 0xC0 && sid <= 0xEF) || sid == 0xBD {
					if pl[7]>>6&0x3 >= 2 {
						pts := decodePTS(pl[9:14])
						if refPID == -1 {
							refPID = pid
						}
						if pid == refPID {
							if !seen {
								first, last, seen = pts, pts, true
								units++
							} else {
								next := unwrapPTS(last, pts)
								delta := next - last
								if delta > int64(a.settings.MaxGap)*90000/1e9 {
									gaps++
								} else if delta < 0 {
									gaps++
								}
								if delta != 0 {
									last = next
									units++
								}
							}
						}
					}
				}
			}
		}
		acc = acc[tsPacketSize:]
	}
	return refPID, first, last, units, gaps, seen
}

// alignTS descarta bytes hasta el próximo paquete TS plausible, evitando que un
// flujo sin sincronismo crezca sin límite.
func alignTS(acc []byte) []byte {
	for len(acc) >= tsPacketSize && acc[0] != 0x47 {
		if idx := resyncOffset(acc); idx > 0 {
			acc = acc[idx:]
			continue
		}
		// Sin sincronismo: conservar solo la cola mínima necesaria.
		keep := tsPacketSize - 1
		if len(acc) <= keep {
			return acc
		}
		out := make([]byte, keep)
		copy(out, acc[len(acc)-keep:])
		return out
	}
	return acc
}

// resyncOffset devuelve el desplazamiento del próximo paquete TS plausible.
func resyncOffset(b []byte) int {
	for i := 1; i < len(b); i++ {
		if b[i] == 0x47 && (i+tsPacketSize >= len(b) || b[i+tsPacketSize] == 0x47) {
			return i
		}
	}
	return -1
}

// trimTS conserva el resto no consumido del buffer.
func trimTS(b []byte) []byte {
	rem := len(b) % tsPacketSize
	if rem == 0 {
		return b[:0]
	}
	out := make([]byte, rem)
	copy(out, b[len(b)-rem:])
	return out
}

func decodePTS(b []byte) int64 {
	return int64(b[0]>>1&0x7)<<30 |
		int64(binary.BigEndian.Uint16(b[1:3])>>1)<<15 |
		int64(binary.BigEndian.Uint16(b[3:5])>>1)
}

func unwrapPTS(prev, cur int64) int64 {
	if cur < prev && prev-cur > ptsMod/2 {
		return cur + ptsMod
	}
	return cur
}

func ptsDuration(ticks int64) time.Duration {
	return time.Duration(ticks * int64(time.Second) / 90000)
}

func summarizeTS(seen bool, first, last int64, units, gaps int) contract.Advance {
	if !seen {
		return contract.Advance{}
	}
	return contract.Advance{
		Units:      units,
		MediaStart: ptsDuration(first),
		MediaEnd:   ptsDuration(last),
		Gaps:       gaps,
		Continuous: true,
	}
}

// measureMP4 lee cajas ISO BMFF y extrae baseMediaDecodeTime de cada tfdt.
func (a *AdvanceReader) measureMP4(ctx context.Context, r io.Reader, maxBytes int64) (contract.Advance, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes))
	if err != nil {
		return contract.Advance{}, apperr.FromNet("measure", err)
	}
	if ctx.Err() != nil {
		return contract.Advance{}, apperr.Wrap(contract.ClassTimeout, "measure", "advance.timeout", true, ctx.Err())
	}

	timescales := map[uint32]uint32{}
	_ = walkBoxes(data, 0, len(data), func(typ string, body []byte) {
		if typ == "moov" {
			parseMoovTimescales(body, timescales)
		}
	})

	refTrack := uint32(0)
	seenRef := false
	var first, last int64
	units, gaps := 0, 0
	walkBoxes(data, 0, len(data), func(typ string, body []byte) {
		if typ != "moof" {
			return
		}
		walkBoxes(body, 0, len(body), func(t2 string, traf []byte) {
			if t2 != "traf" {
				return
			}
			var track uint32
			var tfdt int64
			var hasTFDT bool
			walkBoxes(traf, 0, len(traf), func(t3 string, p []byte) {
				switch t3 {
				case "tfhd":
					if len(p) >= 8 {
						track = binary.BigEndian.Uint32(p[4:8])
					}
				case "tfdt":
					if len(p) < 8 {
						return
					}
					ver := p[0]
					if ver == 1 && len(p) >= 12 {
						tfdt = int64(binary.BigEndian.Uint64(p[4:12]))
					} else {
						tfdt = int64(binary.BigEndian.Uint32(p[4:8]))
					}
					hasTFDT = true
				}
			})
			if !hasTFDT {
				return
			}
			if !seenRef {
				refTrack, seenRef = track, true
			}
			if track != refTrack {
				return
			}
			ts, ok := timescales[track]
			if !ok || ts == 0 {
				return
			}
			if units == 0 {
				first, last = tfdt, tfdt
			} else {
				delta := tfdt - last
				gapTicks := int64(a.settings.MaxGap) * int64(ts) / int64(time.Second)
				if delta > gapTicks || delta < 0 {
					gaps++
				}
				if delta > 0 {
					last = tfdt
				}
			}
			units++
		})
	})

	adv := contract.Advance{}
	if units > 0 && seenRef {
		ts := timescales[refTrack]
		if ts > 0 {
			adv = contract.Advance{
				Units:      units,
				MediaStart: ticksDuration(first, ts),
				MediaEnd:   ticksDuration(last, ts),
				Gaps:       gaps,
				Continuous: true,
			}
		}
	}
	return adv, nil
}

func ticksDuration(ticks int64, timescale uint32) time.Duration {
	return time.Duration(ticks * int64(time.Second) / int64(timescale))
}

// parseMoovTimescales asocia track_ID con el timescale de su mdhd.
func parseMoovTimescales(moov []byte, out map[uint32]uint32) {
	walkBoxes(moov, 0, len(moov), func(typ string, body []byte) {
		if typ != "trak" {
			return
		}
		var track uint32
		var ts uint32
		walkBoxes(body, 0, len(body), func(t2 string, p []byte) {
			switch t2 {
			case "tkhd":
				if len(p) < 8 {
					return
				}
				if p[0] == 1 && len(p) >= 24 {
					track = binary.BigEndian.Uint32(p[20:24])
				} else if len(p) >= 16 {
					track = binary.BigEndian.Uint32(p[12:16])
				}
			case "mdia":
				// mdhd vive dentro de trak → mdia, no como hijo directo de trak.
				// Sin esta recursión ningún fMP4/DASH podía medir avance (falso
				// negativo: todo canal fMP4 quedaba indeterminate).
				walkBoxes(p, 0, len(p), func(t3 string, q []byte) {
					if t3 != "mdhd" || len(q) < 8 {
						return
					}
					if q[0] == 1 && len(q) >= 24 {
						ts = binary.BigEndian.Uint32(q[20:24])
					} else if len(q) >= 16 {
						ts = binary.BigEndian.Uint32(q[12:16])
					}
				})
			}
		})
		if track != 0 && ts != 0 {
			out[track] = ts
		}
	})
}

// walkBoxes recorre cajas de nivel superior dentro de data[off:end].
func walkBoxes(data []byte, off, end int, fn func(typ string, body []byte)) error {
	for off+8 <= end {
		size := int(binary.BigEndian.Uint32(data[off : off+4]))
		typ := string(data[off+4 : off+8])
		hdr := 8
		switch size {
		case 0:
			size = end - off
		case 1:
			if off+16 > end {
				return nil
			}
			ls := binary.BigEndian.Uint64(data[off+8 : off+16])
			if ls > uint64(end-off) {
				return nil
			}
			size = int(ls)
			hdr = 16
		}
		if size < hdr || off+size > end {
			return nil
		}
		fn(typ, data[off+hdr:off+size])
		off += size
	}
	return nil
}

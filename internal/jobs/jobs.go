// Package jobs ejecuta validaciones concurrentes con tres límites distintos
// (workers, per_host, media_procs en su paquete) y publica resultados en orden Seq.
package jobs

import (
	"context"
	"fmt"
	"sync"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

// Options configura el pool.
type Options struct {
	Workers      int
	PerHost      int
	StallTimeout time.Duration
}

// Executor ejecuta tareas con límites por host.
type Executor struct {
	opt Options
}

// New construye el ejecutor con defaults conservadores.
func New(o Options) *Executor {
	if o.Workers <= 0 {
		o.Workers = 8
	}
	if o.PerHost <= 0 {
		o.PerHost = 2
	}
	if o.StallTimeout <= 0 {
		o.StallTimeout = 15 * time.Second
	}
	return &Executor{opt: o}
}

// Work es una tarea: recibe contexto con watchdog y una función para señalar progreso.
type Work[T any] func(ctx context.Context, i int, progress func()) (T, error)

// Run procesa n tareas y llama emit en orden 0..n-1, una sola vez por índice, a medida
// que el prefijo contiguo queda completo. Un error de tarea no cancela las demás.
// Devuelve el error de contexto si la corrida se canceló.
func Run[T any](ctx context.Context, e *Executor, n int, host func(int) string, work Work[T], emit func(i int, val T, err error)) error {
	if n <= 0 {
		return nil
	}
	results := make([]result[T], n)
	done := make([]bool, n)
	var mu sync.Mutex
	next := 0
	flush := func() {
		for next < n && done[next] {
			emit(next, results[next].val, results[next].err)
			next++
		}
	}

	index := make(chan int, e.opt.Workers)
	go func() {
		defer close(index)
		for i := 0; i < n; i++ {
			select {
			case index <- i:
			case <-ctx.Done():
				return
			}
		}
	}()

	hosts := &hostSem{limit: e.opt.PerHost, sem: map[string]chan struct{}{}}
	var wg sync.WaitGroup
	for w := 0; w < e.opt.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range index {
				if ctx.Err() != nil {
					return
				}
				release, err := hosts.acquire(ctx, host(i))
				if err != nil {
					if ctx.Err() != nil {
						return
					}
					mu.Lock()
					results[i] = result[T]{err: apperr.Wrap(contract.ClassCancelled, "jobs", "ctx.cancelled", false, err)}
					done[i] = true
					flush()
					mu.Unlock()
					continue
				}
				val, werr := runOne(ctx, e.opt.StallTimeout, i, work)
				release()
				if ctx.Err() != nil {
					return
				}
				mu.Lock()
				results[i] = result[T]{val: val, err: werr}
				done[i] = true
				flush()
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return nil
}

type result[T any] struct {
	val T
	err error
}

// runOne ejecuta una tarea con watchdog de estancamiento.
func runOne[T any](parent context.Context, stall time.Duration, i int, work Work[T]) (T, error) {
	jctx, cancel := context.WithCancel(parent)
	defer cancel()

	progress := make(chan struct{}, 1)
	stopped := make(chan struct{})
	var stalled, done bool
	var mu sync.Mutex

	go func() {
		t := time.NewTimer(stall)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				mu.Lock()
				if !done {
					stalled = true
				}
				mu.Unlock()
				cancel()
				return
			case <-progress:
				if !t.Stop() {
					select {
					case <-t.C:
					default:
					}
				}
				t.Reset(stall)
			case <-stopped:
				return
			case <-parent.Done():
				return
			}
		}
	}()

	val, err := work(jctx, i, func() {
		select {
		case progress <- struct{}{}:
		default:
		}
	})
	// La finalización y el vencimiento del watchdog se sincronizan bajo mu:
	// si work terminó correctamente, el éxito prevalece sobre un timer que
	// venció en la misma ventana; un error tras el timeout conserva el valor
	// parcial y reporta la causa real del estancamiento.
	mu.Lock()
	done = true
	wasStalled := stalled && err != nil
	mu.Unlock()
	close(stopped)
	if wasStalled {
		// El watchdog canceló la tarea por estancamiento: la causa es un timeout
		// reintentable, pero el valor parcial que work alcanzó a producir (evidencia,
		// intentos y estado de la operación) debe conservarse. Antes se descartaba.
		return val, apperr.Wrap(contract.ClassTimeout, "jobs", "job.stalled", true, fmt.Errorf("sin progreso durante %s", stall))
	}
	return val, err
}

// hostSem limita conexiones simultáneas por host.
type hostSem struct {
	limit int
	mu    sync.Mutex
	sem   map[string]chan struct{}
}

func (h *hostSem) acquire(ctx context.Context, host string) (func(), error) {
	h.mu.Lock()
	ch, ok := h.sem[host]
	if !ok {
		ch = make(chan struct{}, h.limit)
		h.sem[host] = ch
	}
	h.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

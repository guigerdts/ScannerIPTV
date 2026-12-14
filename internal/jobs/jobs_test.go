package jobs

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
	"scanneriptv/internal/contract"
)

func TestRunRestoresSeqOrder(t *testing.T) {
	e := New(Options{Workers: 4, PerHost: 4, StallTimeout: time.Second})
	var got []int
	var mu sync.Mutex
	err := Run(context.Background(), e, 10,
		func(i int) string { return "host" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			// Los índices altos terminan antes: el reordenamiento debe ocultarlo.
			time.Sleep(time.Duration(10-i) * time.Millisecond)
			return i, nil
		},
		func(i int, v int, err error) {
			mu.Lock()
			defer mu.Unlock()
			got = append(got, v)
		})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(got) != 10 {
		t.Fatalf("emitidos: %d", len(got))
	}
	for i, v := range got {
		if v != i {
			t.Fatalf("orden: pos %d valor %d", i, v)
		}
	}
}

func TestPerHostLimit(t *testing.T) {
	var cur, peak int32
	e := New(Options{Workers: 8, PerHost: 2, StallTimeout: time.Second})
	err := Run(context.Background(), e, 20,
		func(i int) string { return "mismo" },
		func(ctx context.Context, i int, progress func()) (struct{}, error) {
			n := atomic.AddInt32(&cur, 1)
			for {
				p := atomic.LoadInt32(&peak)
				if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			atomic.AddInt32(&cur, -1)
			return struct{}{}, nil
		},
		func(int, struct{}, error) {})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if peak > 2 {
		t.Fatalf("per_host superado: %d", peak)
	}
}

func TestStallWatchdogCancels(t *testing.T) {
	e := New(Options{Workers: 1, PerHost: 1, StallTimeout: 30 * time.Millisecond})
	var gotErr error
	err := Run(context.Background(), e, 1,
		func(int) string { return "h" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			select {
			case <-ctx.Done():
				return 0, ctx.Err()
			case <-time.After(5 * time.Second):
				return 1, nil
			}
		},
		func(_ int, _ int, err error) { gotErr = err })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	ce := apperr.AsError(gotErr)
	if ce == nil || ce.Class != contract.ClassTimeout || !ce.Retryable {
		t.Fatalf("estancamiento debe ser timeout reintentable: %#v", ce)
	}
}

func TestProgressPreventsStall(t *testing.T) {
	e := New(Options{Workers: 1, PerHost: 1, StallTimeout: 40 * time.Millisecond})
	err := Run(context.Background(), e, 1,
		func(int) string { return "h" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			for i := 0; i < 6; i++ {
				progress()
				time.Sleep(15 * time.Millisecond)
			}
			return 1, nil
		},
		func(_ int, v int, err error) {
			if err != nil || v != 1 {
				t.Errorf("progreso debía evitar el watchdog: %v %d", err, v)
			}
		})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestCancelStopsEverything(t *testing.T) {
	e := New(Options{Workers: 4, PerHost: 1, StallTimeout: time.Second})
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(50 * time.Millisecond)
		cancel()
	}()
	var emitted int32
	err := Run(ctx, e, 100,
		func(i int) string { return "h" },
		func(c context.Context, i int, progress func()) (struct{}, error) {
			<-c.Done()
			return struct{}{}, c.Err()
		},
		func(int, struct{}, error) { atomic.AddInt32(&emitted, 1) })
	if err == nil {
		t.Fatal("debía devolver cancelación")
	}
	if atomic.LoadInt32(&emitted) != 0 {
		t.Errorf("no debe emitir con cancelación raíz: %d", emitted)
	}
}

// Regresión MEDIO: aunque la tarea devuelva un valor parcial sin error tras ser
// cancelada, el estancamiento es un timeout reintentable y no un éxito.
func TestStallWatchdogOverridesNilError(t *testing.T) {
	e := New(Options{Workers: 1, PerHost: 1, StallTimeout: 30 * time.Millisecond})
	var gotVal int
	var gotErr error
	err := Run(context.Background(), e, 1,
		func(int) string { return "h" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			<-ctx.Done()
			return 42, nil
		},
		func(_ int, v int, werr error) { gotVal, gotErr = v, werr })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if gotVal != 0 {
		t.Errorf("un valor de una tarea estancada no debe propagarse: %d", gotVal)
	}
	ce := apperr.AsError(gotErr)
	if ce == nil || ce.Class != contract.ClassTimeout || !ce.Retryable {
		t.Fatalf("estancamiento debe ser timeout reintentable: %#v", ce)
	}
}

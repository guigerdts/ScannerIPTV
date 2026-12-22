package jobs

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"scanneriptv/internal/apperr"
)

// Defecto A: una operación activa que supera el timeout de solicitud pero
// envía latidos no debe ser cancelada por job.stalled.
func TestHeartbeatPreventsFalseStallBeyondRequestTimeout(t *testing.T) {
	stall := 60 * time.Millisecond
	requestTimeout := 15 * time.Millisecond // deliberadamente menor que el trabajo
	val, err := runOne(context.Background(), stall, 0,
		func(ctx context.Context, _ int, progress func()) (string, error) {
			deadline := time.Now().Add(requestTimeout * 6)
			for time.Now().Before(deadline) {
				progress()
				time.Sleep(stall / 4)
			}
			return "completado", nil
		})
	if err != nil {
		t.Fatalf("falso job.stalled: %v", err)
	}
	if val != "completado" {
		t.Fatalf("valor=%q", val)
	}
}

// Defecto A: finalización en la ventana de vencimiento del watchdog sin
// cancelación observada por el trabajo no produce job.stalled.
func TestCompletionAtDeadlineWinsOverTimer(t *testing.T) {
	stall := 25 * time.Millisecond
	val, err := runOne(context.Background(), stall, 0,
		func(ctx context.Context, _ int, _ func()) (string, error) {
			time.Sleep(stall * 2)
			return "ok", nil
		})
	if err != nil {
		t.Fatalf("job.stalled tras completar: %v", err)
	}
	if val != "ok" {
		t.Fatalf("valor=%q", val)
	}
}

// Defecto A: cancelación del contexto padre se distingue de estancamiento.
func TestParentCancellationIsNotStall(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	_, err := runOne(parent, time.Second, 0,
		func(ctx context.Context, _ int, progress func()) (int, error) {
			progress()
			<-ctx.Done()
			return 0, ctx.Err()
		})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error=%v, quiero context.Canceled", err)
	}
	if ce := apperr.AsError(err); ce != nil && ce.Code == "job.stalled" {
		t.Fatal("cancelación padre confundida con estancamiento")
	}
}

// Defecto A: ejecución concurrente con latidos y estancamientos mixtos.
func TestConcurrentHeartbeatAndStall(t *testing.T) {
	e := New(Options{Workers: 4, PerHost: 4, StallTimeout: 60 * time.Millisecond})
	var mu sync.Mutex
	success, stalled := 0, 0
	err := Run(context.Background(), e, 6,
		func(int) string { return "h" },
		func(ctx context.Context, i int, progress func()) (int, error) {
			if i%2 == 0 {
				for k := 0; k < 8; k++ {
					progress()
					time.Sleep(15 * time.Millisecond)
				}
				return i, nil
			}
			<-ctx.Done()
			return i, ctx.Err()
		},
		func(_ int, _ int, werr error) {
			mu.Lock()
			defer mu.Unlock()
			if werr == nil {
				success++
			} else if ce := apperr.AsError(werr); ce != nil && strings.Contains(ce.Code, "job.stalled") {
				stalled++
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if success != 3 || stalled != 3 {
		t.Fatalf("success=%d stalled=%d, quiero 3/3", success, stalled)
	}
}

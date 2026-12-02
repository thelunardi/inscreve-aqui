package job_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/platform/job"
)

// syncBuffer é um bytes.Buffer seguro para o logger e o teste usarem juntos.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestEveryRunsUntilCanceled(t *testing.T) {
	logs := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(logs, nil))
	ctx, cancel := context.WithCancel(context.Background())

	var mu sync.Mutex
	runs := 0
	done := make(chan struct{})
	go func() {
		defer close(done)
		job.Every(ctx, logger, "test", 5*time.Millisecond, func(ctx context.Context) error {
			mu.Lock()
			defer mu.Unlock()
			runs++
			switch runs {
			case 2:
				return errors.New("boom")
			case 3:
				panic("kaboom")
			case 5:
				cancel()
			}
			return nil
		})
	}()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Every did not return after cancel")
	}

	mu.Lock()
	defer mu.Unlock()
	if runs != 5 {
		t.Fatalf("runs = %d, want 5 (errors and panics must not stop the job)", runs)
	}
	out := logs.String()
	for _, want := range []string{"job started", "boom", "panic: kaboom", "job stopped"} {
		if !strings.Contains(out, want) {
			t.Errorf("logs do not contain %q:\n%s", want, out)
		}
	}
}

func TestEveryNeverOverlaps(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(&syncBuffer{}, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	var mu sync.Mutex
	running, maxRunning := 0, 0
	job.Every(ctx, logger, "test", time.Millisecond, func(ctx context.Context) error {
		mu.Lock()
		running++
		maxRunning = max(maxRunning, running)
		mu.Unlock()
		time.Sleep(20 * time.Millisecond) // mais longo que o intervalo
		mu.Lock()
		running--
		mu.Unlock()
		return nil
	})

	if maxRunning != 1 {
		t.Fatalf("max concurrent runs = %d, want 1", maxRunning)
	}
}

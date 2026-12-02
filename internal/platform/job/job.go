// Package job executa tarefas periódicas do worker (expiração de pedidos e,
// depois, webhooks, reconciliação e e-mails).
package job

import (
	"context"
	"fmt"
	"log/slog"
	"time"
)

// Func é uma execução da tarefa. Deve respeitar o cancelamento de ctx.
type Func func(ctx context.Context) error

// Every executa fn imediatamente e, depois, espera interval entre o fim de uma
// execução e o início da próxima, até ctx ser cancelado. Execuções nunca se
// sobrepõem. Erros e panics de fn são registrados em logger e não interrompem
// as próximas execuções.
func Every(ctx context.Context, logger *slog.Logger, name string, interval time.Duration, fn Func) {
	logger = logger.With("job", name)
	logger.Info("job started", "interval", interval.String())
	for {
		run(ctx, logger, fn)

		timer := time.NewTimer(interval)
		select {
		case <-ctx.Done():
			timer.Stop()
			logger.Info("job stopped")
			return
		case <-timer.C:
		}
	}
}

func run(ctx context.Context, logger *slog.Logger, fn Func) {
	start := time.Now()
	err := safeCall(ctx, fn)
	duration := time.Since(start)
	if err != nil && ctx.Err() == nil {
		logger.Error("job run failed", "duration", duration.String(), "error", err)
		return
	}
	logger.Debug("job run finished", "duration", duration.String())
}

// safeCall transforma um panic de fn em erro, para o worker continuar no ar.
func safeCall(ctx context.Context, fn Func) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return fn(ctx)
}

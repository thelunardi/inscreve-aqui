// Command worker roda as tarefas em segundo plano (ADR-0001): por enquanto,
// a expiração de pedidos não pagos (ADR-0004). Depois virão o processamento de
// webhooks, a reconciliação e o envio de e-mails (ADR-0005).
//
// Variáveis de ambiente:
//
//	DATABASE_URL     conexão com o PostgreSQL (obrigatória)
//	EXPIRE_INTERVAL  intervalo entre rodadas de expiração (padrão 1m)
//	LOG_LEVEL        debug, info, warn ou error (padrão info)
//
// Vários workers podem rodar ao mesmo tempo: cada pedido é travado com
// SKIP LOCKED e expirado uma única vez.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/thelunardi/inscreve-aqui/internal/events"
	"github.com/thelunardi/inscreve-aqui/internal/orders"
	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/platform/job"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// expireBatch é o máximo de pedidos expirados por rodada.
const expireBatch = 100

func main() {
	logger, err := newLogger(os.Getenv("LOG_LEVEL"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "worker:", err)
		os.Exit(1)
	}
	if err := run(logger); err != nil {
		logger.Error("worker failed", "error", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL não definida")
	}
	interval, err := durationEnv("EXPIRE_INTERVAL", time.Minute)
	if err != nil {
		return err
	}

	// SIGTERM é o sinal de parada em contêineres; SIGINT é o Ctrl+C.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, dbURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Composição dos módulos (composition root, ADR-0008).
	ev := events.New(pool)
	regs := registrations.New(pool)
	ord := orders.New(pool, ev, regs)

	job.Every(ctx, logger, "expire_orders", interval, func(ctx context.Context) error {
		res, err := ord.ExpireDue(ctx, expireBatch)
		if res.Expired > 0 || res.Failed > 0 {
			logger.Info("orders expired", "job", "expire_orders", "expired", res.Expired, "failed", res.Failed)
		}
		return err
	})
	return nil
}

func newLogger(level string) (*slog.Logger, error) {
	var l slog.Level
	if level != "" {
		if err := l.UnmarshalText([]byte(level)); err != nil {
			return nil, fmt.Errorf("LOG_LEVEL inválido: %q", level)
		}
	}
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: l})), nil
}

func durationEnv(name string, fallback time.Duration) (time.Duration, error) {
	v := os.Getenv(name)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%s inválido: %q (use, por exemplo, 30s ou 1m)", name, v)
	}
	return d, nil
}

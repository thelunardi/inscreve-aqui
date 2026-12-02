package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/thelunardi/inscreve-aqui/internal/platform/db"
	"github.com/thelunardi/inscreve-aqui/internal/registrations"
)

// ActorExpirationJob identifica, no histórico, mudanças feitas pelo job de expiração.
const ActorExpirationJob = "expiration_job"

// ExpireResult resume uma rodada de expiração.
type ExpireResult struct {
	// Expired é o número de pedidos expirados.
	Expired int
	// Failed é o número de pedidos que não puderam ser expirados nesta rodada.
	Failed int
}

// ExpireDue expira até limit pedidos aguardando pagamento cujo prazo já
// passou, cada um em uma transação própria: marca o pedido como expirado,
// devolve as vagas e cancela as inscrições (ADR-0004).
//
// Vários workers podem rodar ExpireDue ao mesmo tempo: cada pedido é travado
// com SKIP LOCKED e expirado uma única vez. Um pedido que falha é pulado no
// resto da rodada, para não impedir a expiração dos outros, e o erro dele é
// devolvido junto com o resultado.
func (s *Service) ExpireDue(ctx context.Context, limit int) (ExpireResult, error) {
	var res ExpireResult
	var skip []int64
	var errs []error
	for res.Expired+res.Failed < limit {
		id, found, err := s.expireNext(ctx, skip)
		if !found {
			if err != nil {
				// Falha antes de travar um pedido, ex.: banco fora do ar.
				errs = append(errs, err)
			}
			break
		}
		if err != nil {
			res.Failed++
			skip = append(skip, id)
			errs = append(errs, fmt.Errorf("expire order %d: %w", id, err))
			continue
		}
		res.Expired++
	}
	return res, errors.Join(errs...)
}

// expireNext expira o próximo pedido vencido. found é false quando não há
// pedido vencido disponível; id é o pedido tentado, mesmo que tenha falhado.
func (s *Service) expireNext(ctx context.Context, skip []int64) (id int64, found bool, err error) {
	now := s.now()
	err = s.tx.WithinTx(ctx, func(ctx context.Context, tx db.Tx) error {
		order, ok, err := s.repo.LockNextDue(ctx, tx, now, skip)
		if err != nil || !ok {
			return err
		}
		id, found = order.ID, true

		from := order.Status
		if err := order.Expire(now); err != nil {
			return err
		}

		// Lê pela transação, nunca pelo pool: com o pool, cada worker seguraria
		// uma conexão e pediria outra, e vários workers juntos esgotariam o pool.
		regs, err := s.registrations.ListByOrderInTx(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		var categoryIDs []int64
		for _, r := range regs {
			if r.Status == registrations.StatusReserved {
				categoryIDs = append(categoryIDs, r.CategoryID)
			}
		}

		// Devolve as vagas ANTES de cancelar as inscrições. Na ordem inversa,
		// o cancelamento libera o CPF no índice único e a transação passa a
		// esperar a categoria; um checkout simultâneo com o mesmo CPF, que já
		// travou a categoria, ficaria esperando esse índice: deadlock.
		for _, r := range slotRequests(categoryIDs) {
			if err := s.events.ReleaseSlots(ctx, tx, r.categoryID, r.quantity); err != nil {
				return err
			}
		}

		canceled, err := s.registrations.CancelByOrder(ctx, tx, order.ID, ActorExpirationJob)
		if err != nil {
			return err
		}
		if len(canceled) != len(categoryIDs) {
			return fmt.Errorf("released %d slots but canceled %d registrations", len(categoryIDs), len(canceled))
		}

		return s.repo.UpdateStatus(ctx, tx, order, from, ActorExpirationJob)
	})
	return id, found, err
}

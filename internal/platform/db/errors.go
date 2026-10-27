package db

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// Códigos de erro do PostgreSQL usados pelos adaptadores.
const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
)

// IsUniqueViolation informa se err é uma violação da restrição única constraint.
// Os adaptadores postgres usam isso para traduzir o erro em um erro de domínio
// (CLAUDE.md, regra 9).
func IsUniqueViolation(err error, constraint string) bool {
	return isViolation(err, codeUniqueViolation, constraint)
}

// IsForeignKeyViolation informa se err é uma violação da chave estrangeira constraint.
func IsForeignKeyViolation(err error, constraint string) bool {
	return isViolation(err, codeForeignKeyViolation, constraint)
}

func isViolation(err error, code, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code && pgErr.ConstraintName == constraint
}

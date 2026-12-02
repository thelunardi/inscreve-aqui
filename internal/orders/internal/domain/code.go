package domain

import (
	"crypto/rand"
	"math/big"
	"strings"
)

// codeAlphabet exclui caracteres que se confundem ao ler ou ditar o código:
// 0 e O, 1, I e L.
const codeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

const codeLength = 8

// NewCode sorteia um código público de pedido no formato XXXX-XXXX. São 31^8
// (cerca de 850 bilhões) combinações; uma colisão é rejeitada pela restrição
// única do banco e o checkout tenta de novo.
func NewCode() (string, error) {
	var b strings.Builder
	alphabetSize := big.NewInt(int64(len(codeAlphabet)))
	for i := range codeLength {
		if i == codeLength/2 {
			b.WriteByte('-')
		}
		n, err := rand.Int(rand.Reader, alphabetSize)
		if err != nil {
			return "", err
		}
		b.WriteByte(codeAlphabet[n.Int64()])
	}
	return b.String(), nil
}

// NormalizeCode converte o código digitado pelo participante para o formato
// gravado: maiúsculas, com hífen. Devolve ErrInvalidCode se não for um código possível.
func NormalizeCode(s string) (string, error) {
	s = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(s), "-", ""))
	if len(s) != codeLength {
		return "", ErrInvalidCode
	}
	for _, r := range s {
		if !strings.ContainsRune(codeAlphabet, r) {
			return "", ErrInvalidCode
		}
	}
	return s[:codeLength/2] + "-" + s[codeLength/2:], nil
}

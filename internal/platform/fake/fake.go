// Package fake gera dados pessoais sintéticos para testes. Nenhum teste ou seed
// usa dados de pessoas reais (CLAUDE.md, LGPD).
package fake

import "fmt"

// CPF devolve um CPF sintético com dígitos verificadores válidos, gerado a
// partir de n (a base de 9 dígitos é n com zeros à esquerda).
// Ex.: CPF(1) == "00000000191". Números diferentes geram CPFs diferentes.
func CPF(n int) string {
	if n <= 0 || n > 999_999_999 {
		panic(fmt.Sprintf("fake.CPF: n must be between 1 and 999999999, got %d", n))
	}
	base := fmt.Sprintf("%09d", n)
	d1 := checkDigit(base)
	d2 := checkDigit(base + string(d1))
	return base + string(d1) + string(d2)
}

func checkDigit(prefix string) byte {
	sum := 0
	weight := len(prefix) + 1
	for i := range len(prefix) {
		sum += int(prefix[i]-'0') * (weight - i)
	}
	d := 11 - sum%11
	if d >= 10 {
		d = 0
	}
	return byte('0' + d)
}

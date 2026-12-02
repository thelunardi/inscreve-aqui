package domain

import "strings"

// CPF é um CPF válido, guardado só com os 11 dígitos.
//
// CPF é dado pessoal (LGPD): String devolve o número mascarado, para que um
// log ou mensagem de erro com %v não exponha o número completo. Use Digits
// apenas para gravar no banco.
type CPF struct {
	digits string
}

// ParseCPF aceita o CPF com ou sem pontuação ("000.000.001-91" ou
// "00000000191") e valida os dígitos verificadores.
func ParseCPF(s string) (CPF, error) {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '.' || r == '-' || r == ' ':
		default:
			return CPF{}, ErrInvalidCPF
		}
	}
	digits := b.String()
	if len(digits) != 11 || allEqual(digits) {
		return CPF{}, ErrInvalidCPF
	}
	if checkDigit(digits[:9]) != digits[9] || checkDigit(digits[:10]) != digits[10] {
		return CPF{}, ErrInvalidCPF
	}
	return CPF{digits: digits}, nil
}

// Digits devolve os 11 dígitos, para persistência.
func (c CPF) Digits() string { return c.digits }

// String devolve o CPF mascarado, mostrando só os três últimos dígitos.
func (c CPF) String() string {
	if len(c.digits) != 11 {
		return "<invalid cpf>"
	}
	return "***.***.**" + c.digits[8:9] + "-" + c.digits[9:]
}

// IsZero informa se o CPF não foi preenchido.
func (c CPF) IsZero() bool { return c.digits == "" }

// checkDigit calcula o próximo dígito verificador para a sequência prefix
// (9 dígitos para o primeiro, 10 para o segundo).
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

// allEqual rejeita sequências como 111.111.111-11, que passam no cálculo dos
// dígitos mas não são CPFs válidos.
func allEqual(s string) bool {
	return strings.Count(s, s[:1]) == len(s)
}

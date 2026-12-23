package firebird

import "strings"

const (
	// QueryCuponsPendentes retorna os cupons NFC-e em contingência pendentes de envio
	// a partir de uma data inicial (parâmetro posicionado "?").
	//
	// Colunas esperadas na ordem do SELECT:
	//   1. numero (inteiro ou texto)
	//   2. data   (DATE ou TIMESTAMP)
	//   3. valor  (NUMERIC / DECIMAL / DOUBLE PRECISION)
	//
	// TODO: substituir pelo SELECT definitivo (confirmar nomes das colunas de número, data e valor na tabela CUPOM).
	QueryCuponsPendentes = `
		SELECT NUMERO, DATA, VALOR
		FROM CUPOM
		WHERE STATUSSAT = 'P'
		  AND DATA >= ?
		ORDER BY DATA
	`
)

var mapaConsultas = map[string]string{
	"QueryCuponsPendentes": QueryCuponsPendentes,
}

// ObterConsulta retorna uma consulta SQL cadastrada pelo nome.
func ObterConsulta(nome string) (string, bool) {
	q, ok := mapaConsultas[nome]
	if !ok {
		return "", false
	}
	q = strings.TrimSpace(q)
	if q == "" {
		return "", false
	}
	return q, true
}

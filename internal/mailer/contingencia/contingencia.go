package contingencia

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"acw-agentes/internal/shared/config"
	"acw-agentes/internal/shared/firebird"
)

// Cupom representa um cupom NFC-e em contingência pendente de transmissão.
type Cupom struct {
	Numero string
	Data   time.Time
	Valor  float64
}

// Checker define a interface de consulta de cupons em contingência pendentes.
type Checker interface {
	Pendentes(ctx context.Context, desde time.Time) ([]Cupom, error)
}

// AbridorDB define a função usada para abrir uma conexão *sql.DB por execução.
type AbridorDB func(cfg config.FirebirdConfig) (*sql.DB, error)

// FirebirdChecker consulta cupons pendentes no banco Firebird em modo somente leitura,
// abrindo e fechando a conexão a cada chamada para evitar locks longos com o PDV.
type FirebirdChecker struct {
	cfg   config.FirebirdConfig
	query string
	abrir AbridorDB
}

// NovoFirebirdChecker cria um Checker configurado para o banco Firebird.
// Se query estiver vazia, utiliza firebird.QueryCuponsPendentes.
func NovoFirebirdChecker(cfg config.FirebirdConfig, query string) (*FirebirdChecker, error) {
	return novoFirebirdCheckerComAbridor(cfg, query, firebird.Abrir)
}

func novoFirebirdCheckerComAbridor(cfg config.FirebirdConfig, query string, abrir AbridorDB) (*FirebirdChecker, error) {
	if strings.TrimSpace(query) == "" {
		query = firebird.QueryCuponsPendentes
	}
	if err := firebird.ValidarConsultaSomenteLeitura(query); err != nil {
		return nil, fmt.Errorf("consulta de contingência inválida: %w", err)
	}
	if abrir == nil {
		abrir = firebird.Abrir
	}
	return &FirebirdChecker{
		cfg:   cfg,
		query: query,
		abrir: abrir,
	}, nil
}

// Pendentes executa a consulta somente leitura de cupons em contingência a partir da data 'desde'.
func (c *FirebirdChecker) Pendentes(ctx context.Context, desde time.Time) ([]Cupom, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	db, err := c.abrir(c.cfg)
	if err != nil {
		return nil, fmt.Errorf("erro ao abrir conexão Firebird: %w", err)
	}
	defer db.Close()

	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("erro ao iniciar transação somente leitura no Firebird: %w", err)
	}
	defer func() {
		_ = tx.Rollback()
	}()

	rows, err := tx.QueryContext(ctx, c.query, desde)
	if err != nil {
		return nil, fmt.Errorf("erro ao consultar cupons em contingência: %w", err)
	}
	defer rows.Close()

	var cupons []Cupom
	for rows.Next() {
		var rawNumero, rawData, rawValor any
		if err := rows.Scan(&rawNumero, &rawData, &rawValor); err != nil {
			return nil, fmt.Errorf("erro ao ler linha de cupom em contingência: %w", err)
		}

		numero, err := converterNumero(rawNumero)
		if err != nil {
			return nil, fmt.Errorf("erro ao converter número do cupom: %w", err)
		}
		data, err := converterData(rawData)
		if err != nil {
			return nil, fmt.Errorf("erro ao converter data do cupom %q: %w", numero, err)
		}
		valor, err := converterValor(rawValor)
		if err != nil {
			return nil, fmt.Errorf("erro ao converter valor do cupom %q: %w", numero, err)
		}

		cupons = append(cupons, Cupom{
			Numero: numero,
			Data:   data,
			Valor:  valor,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("erro durante iteração dos cupons em contingência: %w", err)
	}

	return cupons, nil
}

func converterNumero(v any) (string, error) {
	switch val := v.(type) {
	case nil:
		return "", nil
	case string:
		return strings.TrimSpace(val), nil
	case []byte:
		return strings.TrimSpace(string(val)), nil
	case int64:
		return strconv.FormatInt(val, 10), nil
	case int32:
		return strconv.FormatInt(int64(val), 10), nil
	case int:
		return strconv.Itoa(val), nil
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64), nil
	default:
		return strings.TrimSpace(fmt.Sprint(val)), nil
	}
}

func converterData(v any) (time.Time, error) {
	switch val := v.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return val, nil
	case []byte:
		return parseDataTexto(string(val))
	case string:
		return parseDataTexto(val)
	default:
		return time.Time{}, fmt.Errorf("tipo de data não suportado: %T", v)
	}
}

func parseDataTexto(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, nil
	}
	formatos := []string{
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02",
		"02/01/2006 15:04:05",
		"02/01/2006",
	}
	for _, layout := range formatos {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("formato de data desconhecido: %q", s)
}

func converterValor(v any) (float64, error) {
	switch val := v.(type) {
	case nil:
		return 0, nil
	case float64:
		return val, nil
	case float32:
		return float64(val), nil
	case int64:
		return float64(val), nil
	case int32:
		return float64(val), nil
	case int:
		return float64(val), nil
	case []byte:
		return parseValorTexto(string(val))
	case string:
		return parseValorTexto(val)
	default:
		return 0, fmt.Errorf("tipo de valor não suportado: %T", v)
	}
}

func parseValorTexto(s string) (float64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	s = strings.ReplaceAll(s, ",", ".")
	return strconv.ParseFloat(s, 64)
}

// FakeChecker é uma implementação em memória de Checker para uso em testes de etapas seguintes.
type FakeChecker struct {
	Cupons   []Cupom
	Err      error
	Chamadas []time.Time
}

// Pendentes registra a chamada e devolve os cupons ou erro configurados no fake.
func (f *FakeChecker) Pendentes(ctx context.Context, desde time.Time) ([]Cupom, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.Chamadas = append(f.Chamadas, desde)
	if f.Err != nil {
		return nil, f.Err
	}
	if len(f.Cupons) == 0 {
		return nil, nil
	}
	copia := make([]Cupom, len(f.Cupons))
	copy(copia, f.Cupons)
	return copia, nil
}

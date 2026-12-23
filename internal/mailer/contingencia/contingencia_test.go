package contingencia

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"acw-agentes/internal/shared/config"
)

// Driver SQL em memória para testar FirebirdChecker passando pelo database/sql real.
type estadoFakeDriver struct {
	mu          sync.Mutex
	linhas      [][]driver.Value
	errBegin    error
	errQuery    error
	readOnly    bool
	rollback    bool
	connFechada bool
	ultimoArg   any
}

type fakeConnector struct {
	estado *estadoFakeDriver
}

func (c *fakeConnector) Connect(context.Context) (driver.Conn, error) {
	return &fakeConn{estado: c.estado}, nil
}

func (c *fakeConnector) Driver() driver.Driver { return nil }

type fakeConn struct {
	estado *estadoFakeDriver
}

func (c *fakeConn) Prepare(string) (driver.Stmt, error) { return nil, errors.New("não usado") }
func (c *fakeConn) Begin() (driver.Tx, error)           { return nil, errors.New("use BeginTx") }

func (c *fakeConn) Close() error {
	c.estado.mu.Lock()
	c.estado.connFechada = true
	c.estado.mu.Unlock()
	return nil
}

func (c *fakeConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.estado.mu.Lock()
	c.estado.readOnly = opts.ReadOnly
	errBegin := c.estado.errBegin
	c.estado.mu.Unlock()
	if errBegin != nil {
		return nil, errBegin
	}
	return &fakeTx{estado: c.estado}, nil
}

func (c *fakeConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.estado.mu.Lock()
	if len(args) > 0 {
		c.estado.ultimoArg = args[0].Value
	}
	errQuery := c.estado.errQuery
	linhas := c.estado.linhas
	c.estado.mu.Unlock()
	if errQuery != nil {
		return nil, errQuery
	}
	return &fakeRows{linhas: linhas}, nil
}

type fakeTx struct {
	estado *estadoFakeDriver
}

func (t *fakeTx) Commit() error { return nil }
func (t *fakeTx) Rollback() error {
	t.estado.mu.Lock()
	t.estado.rollback = true
	t.estado.mu.Unlock()
	return nil
}

type fakeRows struct {
	linhas [][]driver.Value
	idx    int
}

func (r *fakeRows) Columns() []string { return []string{"NUMERO", "DATA", "VALOR"} }
func (r *fakeRows) Close() error      { return nil }
func (r *fakeRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.linhas) {
		return io.EOF
	}
	copy(dest, r.linhas[r.idx])
	r.idx++
	return nil
}

func novoCheckerFake(t *testing.T, est *estadoFakeDriver) *FirebirdChecker {
	t.Helper()
	checker, err := novoFirebirdCheckerComAbridor(
		config.FirebirdConfig{Host: "localhost", Porta: 3050, Banco: `C:\AcwPdv\acwcaixa.gdb`},
		"",
		func(config.FirebirdConfig) (*sql.DB, error) {
			return sql.OpenDB(&fakeConnector{estado: est}), nil
		},
	)
	if err != nil {
		t.Fatalf("erro ao criar checker fake: %v", err)
	}
	return checker
}

func TestFirebirdCheckerSemPendencias(t *testing.T) {
	est := &estadoFakeDriver{}
	checker := novoCheckerFake(t, est)

	desde := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	cupons, err := checker.Pendentes(context.Background(), desde)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(cupons) != 0 {
		t.Fatalf("esperava 0 cupons, obteve %d", len(cupons))
	}
	if !est.readOnly {
		t.Error("transação deveria ser iniciada com ReadOnly=true")
	}
	if !est.rollback {
		t.Error("transação somente leitura deveria encerrar com Rollback")
	}
	if !est.connFechada {
		t.Error("conexão deveria ser fechada após a consulta")
	}
	if argData, ok := est.ultimoArg.(time.Time); !ok || !argData.Equal(desde) {
		t.Errorf("parâmetro de data = %#v, esperado %v", est.ultimoArg, desde)
	}
}

func TestFirebirdCheckerComPendenciasETiposVariados(t *testing.T) {
	d1 := time.Date(2026, 11, 10, 14, 30, 0, 0, time.Local)
	d2 := time.Date(2026, 11, 12, 9, 15, 0, 0, time.Local)

	est := &estadoFakeDriver{
		linhas: [][]driver.Value{
			{int64(1024), d1, float64(59.90)},
			{"001025", d2, []byte("120.50")},
			{[]byte("1026"), "2026-11-15 18:00:00", int64(10)},
		},
	}
	checker := novoCheckerFake(t, est)

	cupons, err := checker.Pendentes(context.Background(), d1.AddDate(0, 0, -5))
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(cupons) != 3 {
		t.Fatalf("esperava 3 cupons, obteve %d", len(cupons))
	}

	if cupons[0].Numero != "1024" || !cupons[0].Data.Equal(d1) || cupons[0].Valor != 59.90 {
		t.Errorf("cupom[0] inesperado: %+v", cupons[0])
	}
	if cupons[1].Numero != "001025" || !cupons[1].Data.Equal(d2) || cupons[1].Valor != 120.50 {
		t.Errorf("cupom[1] inesperado: %+v", cupons[1])
	}
	if cupons[2].Numero != "1026" || cupons[2].Valor != 10 {
		t.Errorf("cupom[2] inesperado: %+v", cupons[2])
	}
}

func TestFirebirdCheckerErrosEContextoCancelado(t *testing.T) {
	t.Run("erro ao abrir conexao", func(t *testing.T) {
		checker, err := novoFirebirdCheckerComAbridor(
			config.FirebirdConfig{},
			"",
			func(config.FirebirdConfig) (*sql.DB, error) {
				return nil, errors.New("banco indisponível")
			},
		)
		if err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if _, err := checker.Pendentes(context.Background(), time.Now()); err == nil {
			t.Fatal("esperava erro ao abrir conexão")
		}
	})

	t.Run("erro na query", func(t *testing.T) {
		est := &estadoFakeDriver{errQuery: errors.New("coluna inválida")}
		checker := novoCheckerFake(t, est)
		if _, err := checker.Pendentes(context.Background(), time.Now()); err == nil {
			t.Fatal("esperava erro na consulta")
		}
		if !est.connFechada {
			t.Error("conexão deveria ser fechada mesmo em caso de erro")
		}
	})

	t.Run("contexto cancelado", func(t *testing.T) {
		est := &estadoFakeDriver{}
		checker := novoCheckerFake(t, est)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := checker.Pendentes(ctx, time.Now()); !errors.Is(err, context.Canceled) {
			t.Fatalf("esperava context.Canceled, obteve %v", err)
		}
	})

	t.Run("rejeita consulta de escrita", func(t *testing.T) {
		if _, err := NovoFirebirdChecker(config.FirebirdConfig{}, "UPDATE CUPOM SET STATUSSAT = 'E'"); err == nil {
			t.Fatal("esperava rejeição de consulta de escrita")
		}
	})
}

func TestFakeChecker(t *testing.T) {
	fake := &FakeChecker{
		Cupons: []Cupom{{Numero: "99", Data: time.Now(), Valor: 12.34}},
	}
	desde := time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local)
	cupons, err := fake.Pendentes(context.Background(), desde)
	if err != nil || len(cupons) != 1 || len(fake.Chamadas) != 1 || !fake.Chamadas[0].Equal(desde) {
		t.Fatalf("comportamento inesperado do FakeChecker: cupons=%+v err=%v chamadas=%v", cupons, err, fake.Chamadas)
	}
}

// TestIntegracaoFirebirdLocal permite testar manualmente contra um banco Firebird local
// definindo a variável de ambiente TESTE_FIREBIRD_CONFIG com o caminho do config.yaml.
func TestIntegracaoFirebirdLocal(t *testing.T) {
	caminhoCfg := os.Getenv("TESTE_FIREBIRD_CONFIG")
	if caminhoCfg == "" {
		t.Skip("defina TESTE_FIREBIRD_CONFIG para executar o teste manual contra o Firebird local")
	}

	cfg, err := config.Carregar(caminhoCfg)
	if err != nil {
		t.Fatalf("erro ao carregar config %q: %v", caminhoCfg, err)
	}

	checker, err := NovoFirebirdChecker(cfg.Firebird, "")
	if err != nil {
		t.Fatalf("erro ao criar FirebirdChecker: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	desde := time.Now().AddDate(0, 0, -cfg.Contingencia.JanelaDias)
	cupons, err := checker.Pendentes(ctx, desde)
	if err != nil {
		t.Fatalf("erro ao consultar Firebird local: %v", err)
	}

	t.Logf("Consulta concluída com sucesso: %d cupom(ns) pendente(s) desde %s", len(cupons), desde.Format("02/01/2006"))
	for i, c := range cupons {
		if i >= 10 {
			t.Logf("... e mais %d cupom(ns)", len(cupons)-10)
			break
		}
		t.Logf("  Cupom #%s | Data: %s | Valor: R$ %.2f", c.Numero, c.Data.Format("02/01/2006 15:04:05"), c.Valor)
	}
}

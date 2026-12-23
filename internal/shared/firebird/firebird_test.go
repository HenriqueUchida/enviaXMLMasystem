package firebird

import (
	"net/url"
	"strings"
	"testing"

	"acw-agentes/internal/shared/config"
)

func TestMontarDSN(t *testing.T) {
	cfg := config.FirebirdConfig{
		Host:    "localhost",
		Porta:   3050,
		Banco:   `C:\AcwPdv\acwcaixa.gdb`,
		Charset: "WIN1252",
	}

	dsn, err := MontarDSN(cfg)
	if err != nil {
		t.Fatalf("erro ao montar DSN: %v", err)
	}

	u, err := url.Parse("firebird://" + dsn)
	if err != nil {
		t.Fatalf("DSN gerado não é uma URL válida (%q): %v", dsn, err)
	}

	if u.User.Username() != UsuarioPadrao {
		t.Errorf("usuário = %q, esperado %q", u.User.Username(), UsuarioPadrao)
	}
	senha, ok := u.User.Password()
	if !ok || senha != SenhaPadrao {
		t.Errorf("senha no DSN não corresponde à senha padrão")
	}
	if u.Host != "localhost:3050" {
		t.Errorf("host = %q, esperado localhost:3050", u.Host)
	}
	if u.Path != "/C:/AcwPdv/acwcaixa.gdb" {
		t.Errorf("path = %q, esperado /C:/AcwPdv/acwcaixa.gdb", u.Path)
	}
	if got := u.Query().Get("wire_crypt"); got != "false" {
		t.Errorf("wire_crypt = %q, esperado false", got)
	}
	if got := u.Query().Get("charset"); got != "WIN1252" {
		t.Errorf("charset = %q, esperado WIN1252", got)
	}
}

func TestMontarDSNErrosEPadraoCharset(t *testing.T) {
	dsn, err := MontarDSN(config.FirebirdConfig{
		Host:  "127.0.0.1",
		Porta: 3051,
		Banco: `C:\Pasta Com Espaco\acwcaixa.gdb`,
	})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if !strings.Contains(dsn, "charset=WIN1252") || !strings.Contains(dsn, "wire_crypt=false") {
		t.Errorf("DSN sem parâmetros esperados: %q", dsn)
	}

	casosErro := []config.FirebirdConfig{
		{Host: "", Porta: 3050, Banco: `C:\a.gdb`},
		{Host: "localhost", Porta: 0, Banco: `C:\a.gdb`},
		{Host: "localhost", Porta: 70000, Banco: `C:\a.gdb`},
		{Host: "localhost", Porta: 3050, Banco: ""},
	}
	for _, cfg := range casosErro {
		if _, err := MontarDSN(cfg); err == nil {
			t.Errorf("esperava erro para config %+v", cfg)
		}
	}
}

func TestValidarConsultaSomenteLeitura(t *testing.T) {
	validas := []string{
		QueryCuponsPendentes,
		"SELECT 1 FROM RDB$DATABASE",
		`-- comentario com UPDATE e DELETE
		 WITH base AS (SELECT * FROM CUPOM WHERE OBS = 'DELETE')
		 SELECT * FROM base /* INSERT */`,
	}
	for _, q := range validas {
		if err := ValidarConsultaSomenteLeitura(q); err != nil {
			t.Errorf("consulta válida rejeitada (%v): %s", err, q)
		}
	}

	invalidas := []string{
		"",
		"   -- somente comentario",
		"UPDATE CUPOM SET STATUSSAT = 'E'",
		"DELETE FROM CUPOM",
		"INSERT INTO CUPOM VALUES (1)",
		"SELECT * FROM CUPOM; DROP TABLE CUPOM",
		"EXECUTE PROCEDURE SP_REENVIO",
	}
	for _, q := range invalidas {
		if err := ValidarConsultaSomenteLeitura(q); err == nil {
			t.Errorf("consulta proibida deveria ter sido rejeitada: %s", q)
		}
	}
}

func TestObterConsulta(t *testing.T) {
	q, ok := ObterConsulta("QueryCuponsPendentes")
	if !ok || q == "" {
		t.Fatal("esperava encontrar QueryCuponsPendentes em consultas.go")
	}
	if _, ok := ObterConsulta("Inexistente"); ok {
		t.Fatal("não esperava encontrar consulta inexistente")
	}
}

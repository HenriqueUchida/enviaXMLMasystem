package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"acw-agentes/internal/shared/config"
	"acw-agentes/internal/shared/secret"
)

func criarConfigTemporaria(t *testing.T, conteudo string) string {
	t.Helper()
	caminho := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(caminho, []byte(conteudo), 0o600); err != nil {
		t.Fatalf("erro ao criar config temporária: %v", err)
	}
	return caminho
}

func leitorSenhasFake(respostas ...string) func(string, io.Writer) (string, error) {
	i := 0
	return func(prompt string, out io.Writer) (string, error) {
		if i >= len(respostas) {
			return "", errors.New("sem mais entradas no leitor fake")
		}
		resp := respostas[i]
		i++
		return resp, nil
	}
}

const configValidaTeste = `
pdv:
  numero: "01"
  razao_social: "Loja Teste Ltda"
  pasta_xml: C:\acwpdv\Nfce\Cfe
firebird:
  host: localhost
  banco: C:\AcwPdv\acwcaixa.gdb
smtp:
  host: smtp.exemplo.com.br
  porta: 587
  tls: starttls
  usuario: envio@exemplo.com.br
  senha_cifrada: ""
  remetente: "PDV <envio@exemplo.com.br>"
destinatarios:
  contabilidade: [contador@escritorio.com.br]
  loja_suporte: [suporte@empresa.com.br]
contingencia:
  horario_checagem: "07:00"
envio:
  horario: "08:00"
  assunto: "XMLs NFC-e"
`

func TestRunCLI(t *testing.T) {
	cfgValida := criarConfigTemporaria(t, configValidaTeste)
	cfgInvalida := criarConfigTemporaria(t, "pdv:\n  numero: \"\"\n")
	cfgInexistente := filepath.Join(t.TempDir(), "nao-existe.yaml")

	casos := []struct {
		nome           string
		args           []string
		codigoEsperado int
		stdoutContem   string
		stderrContem   string
	}{
		{
			nome:           "sem argumentos inicia modo bandeja",
			args:           nil,
			codigoEsperado: exitOK,
			stdoutContem:   "Modo bandeja ainda não implementado",
		},
		{
			nome:           "modo bandeja com config",
			args:           []string{"--config", "config.dev.yaml"},
			codigoEsperado: exitOK,
			stdoutContem:   `config="config.dev.yaml"`,
		},
		{
			nome:           "ajuda com --help",
			args:           []string{"--help"},
			codigoEsperado: exitOK,
			stdoutContem:   "Uso:",
		},
		{
			nome:           "ajuda com help",
			args:           []string{"help"},
			codigoEsperado: exitOK,
			stdoutContem:   "CPEnviaXML",
		},
		{
			nome:           "subcomando run com config valida",
			args:           []string{"run", "--config", cfgValida},
			codigoEsperado: exitOK,
			stdoutContem:   "Configuração carregada (PDV 01 - Loja Teste Ltda). Rotina 'run' ainda não implementada (uma-vez=false).",
		},
		{
			nome:           "subcomando run --uma-vez com config valida",
			args:           []string{"run", "--uma-vez", "--config", cfgValida},
			codigoEsperado: exitOK,
			stdoutContem:   "Configuração carregada (PDV 01 - Loja Teste Ltda). Rotina 'run' ainda não implementada (uma-vez=true).",
		},
		{
			nome:           "subcomando run com config inexistente",
			args:           []string{"run", "--config", cfgInexistente},
			codigoEsperado: exitError,
			stderrContem:   "Erro ao carregar configuração",
		},
		{
			nome:           "subcomando run com config invalida",
			args:           []string{"run", "--config", cfgInvalida},
			codigoEsperado: exitError,
			stderrContem:   "configuração inválida",
		},
		{
			nome:           "subcomando run com flag invalida",
			args:           []string{"run", "--invalida"},
			codigoEsperado: exitUsage,
			stderrContem:   "flag provided but not defined",
		},
		{
			nome:           "subcomando run com argumento inesperado",
			args:           []string{"run", "extra"},
			codigoEsperado: exitUsage,
			stderrContem:   "Argumentos inesperados",
		},
		{
			nome:           "subcomando set-senha sem alvo",
			args:           []string{"set-senha"},
			codigoEsperado: exitUsage,
			stderrContem:   "Uso: CPEnviaXML set-senha",
		},
		{
			nome:           "subcomando set-senha com alvo invalido",
			args:           []string{"set-senha", "outro"},
			codigoEsperado: exitUsage,
			stderrContem:   "Alvo inválido",
		},
		{
			nome:           "subcomando set-senha com config inexistente",
			args:           []string{"set-senha", "--config", cfgInexistente, "smtp"},
			codigoEsperado: exitError,
			stderrContem:   "Erro ao carregar configuração",
		},
		{
			nome:           "subcomando desconhecido",
			args:           []string{"desconhecido"},
			codigoEsperado: exitUsage,
			stderrContem:   "Subcomando desconhecido",
		},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			codigo := run(tc.args, &stdout, &stderr)

			if codigo != tc.codigoEsperado {
				t.Fatalf("código de saída = %d, esperado %d (stdout=%q, stderr=%q)",
					codigo, tc.codigoEsperado, stdout.String(), stderr.String())
			}

			if tc.stdoutContem != "" && !strings.Contains(stdout.String(), tc.stdoutContem) {
				t.Errorf("stdout = %q, esperado conter %q", stdout.String(), tc.stdoutContem)
			}

			if tc.stderrContem != "" && !strings.Contains(stderr.String(), tc.stderrContem) {
				t.Errorf("stderr = %q, esperado conter %q", stderr.String(), tc.stderrContem)
			}
		})
	}
}

func TestSetSenhaSMTPEndToEnd(t *testing.T) {
	cfgPath := criarConfigTemporaria(t, configValidaTeste)
	const senhaEsperada = "S3nha#SMTP@2026!"

	var stdout, stderr bytes.Buffer
	codigo := runComDeps(
		[]string{"set-senha", "--config", cfgPath, "smtp"},
		&stdout,
		&stderr,
		depsCLI{lerSenha: leitorSenhasFake(senhaEsperada, senhaEsperada)},
	)
	if codigo != exitOK {
		t.Fatalf("código = %d, esperado 0 (stdout=%q, stderr=%q)", codigo, stdout.String(), stderr.String())
	}
	if strings.Contains(stdout.String(), senhaEsperada) || strings.Contains(stderr.String(), senhaEsperada) {
		t.Fatal("a senha em texto puro não deve aparecer na saída")
	}

	cfg, err := config.Carregar(cfgPath)
	if err != nil {
		t.Fatalf("erro ao recarregar config após set-senha: %v", err)
	}
	if !strings.HasPrefix(cfg.SMTP.SenhaCifrada, secret.PrefixoDPAPI) {
		t.Fatalf("senha salva sem prefixo DPAPI: %q", cfg.SMTP.SenhaCifrada)
	}

	decifrada, err := secret.Decifrar(cfg.SMTP.SenhaCifrada)
	if err != nil {
		t.Fatalf("erro ao decifrar senha salva: %v", err)
	}
	if decifrada != senhaEsperada {
		t.Fatalf("senha decifrada = %q, esperado %q", decifrada, senhaEsperada)
	}
}

func TestSetSenhaSMTPErrosValidacao(t *testing.T) {
	cfgPath := criarConfigTemporaria(t, configValidaTeste)

	t.Run("senha vazia", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		codigo := runComDeps(
			[]string{"set-senha", "--config", cfgPath, "smtp"},
			&stdout,
			&stderr,
			depsCLI{lerSenha: leitorSenhasFake("")},
		)
		if codigo != exitError || !strings.Contains(stderr.String(), "não pode ser vazia") {
			t.Fatalf("resultado inesperado: codigo=%d stderr=%q", codigo, stderr.String())
		}
	})

	t.Run("confirmacao divergente", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		codigo := runComDeps(
			[]string{"set-senha", "--config", cfgPath, "smtp"},
			&stdout,
			&stderr,
			depsCLI{lerSenha: leitorSenhasFake("senha1", "senha2")},
		)
		if codigo != exitError || !strings.Contains(stderr.String(), "não conferem") {
			t.Fatalf("resultado inesperado: codigo=%d stderr=%q", codigo, stderr.String())
		}
	})
}

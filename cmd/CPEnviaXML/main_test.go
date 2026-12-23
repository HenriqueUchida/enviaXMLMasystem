package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/mailer/email"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/ui"
	"acw-agentes/internal/mailer/xmls"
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

func TestModoBandejaInicializacaoERecargaConfig(t *testing.T) {
	cfgPath := criarConfigTemporaria(t, configValidaTeste)
	var opcoesRecebidas ui.OpcoesApp
	chamouBandeja := false

	var stdout, stderr bytes.Buffer
	codigo := runComDeps(
		[]string{"--config", cfgPath},
		&stdout,
		&stderr,
		depsCLI{
			criarMailer:  func(config.SMTPConfig) (email.Mailer, error) { return &email.FakeMailer{}, nil },
			criarChecker: func(config.FirebirdConfig) (contingencia.Checker, error) { return &contingencia.FakeChecker{}, nil },
			criarColetor: func(*config.Config) (xmls.Coletor, error) { return &xmls.FakeColetor{}, nil },
			executarBandeja: func(op ui.OpcoesApp) error {
				chamouBandeja = true
				opcoesRecebidas = op
				if op.ObterConfig() == nil {
					return errors.New("esperava configuração carregada")
				}
				// Testa salvar nova configuração pela tela e recarregar o agendador.
				nova := *op.ObterConfig()
				nova.PDV.RazaoSocial = "Loja Atualizada Pela Tela"
				return op.SalvarConfig(&nova)
			},
		},
	)

	if codigo != exitOK || !chamouBandeja {
		t.Fatalf("modo bandeja falhou: codigo=%d chamou=%t stderr=%q", codigo, chamouBandeja, stderr.String())
	}
	if opcoesRecebidas.AbrirConfigInicio {
		t.Error("não deveria abrir tela de configuração no início quando config é válida")
	}

	recarregada, err := config.Carregar(cfgPath)
	if err != nil {
		t.Fatalf("erro ao recarregar config salva: %v", err)
	}
	if recarregada.PDV.RazaoSocial != "Loja Atualizada Pela Tela" {
		t.Errorf("RazaoSocial = %q, esperado Loja Atualizada Pela Tela", recarregada.PDV.RazaoSocial)
	}
}

func TestModoBandejaSemConfigAbreConfigInicio(t *testing.T) {
	cfgInexistente := filepath.Join(t.TempDir(), "novo-config.yaml")
	abriuConfig := false

	var stdout, stderr bytes.Buffer
	codigo := runComDeps(
		[]string{"--config", cfgInexistente},
		&stdout,
		&stderr,
		depsCLI{
			executarBandeja: func(op ui.OpcoesApp) error {
				abriuConfig = op.AbrirConfigInicio
				return nil
			},
		},
	)
	if codigo != exitOK || !abriuConfig {
		t.Fatalf("esperava AbrirConfigInicio=true quando config não existe: codigo=%d abriu=%t", codigo, abriuConfig)
	}
}

func TestRunUmaVezExecutaCicloCompleto(t *testing.T) {
	cfgPath := criarConfigTemporaria(t, configValidaTeste)
	loc := time.FixedZone("BRT", -3*3600)
	agora := time.Date(2026, 12, 10, 7, 30, 0, 0, loc)

	fakeChecker := &contingencia.FakeChecker{
		Cupons: []contingencia.Cupom{
			{Numero: "123", Data: agora.Add(-time.Hour), Valor: 42.50},
		},
	}
	fakeMailer := &email.FakeMailer{}

	var stdout, stderr bytes.Buffer
	codigo := runComDeps(
		[]string{"run", "--uma-vez", "--config", cfgPath},
		&stdout,
		&stderr,
		depsCLI{
			criarMailer:  func(config.SMTPConfig) (email.Mailer, error) { return fakeMailer, nil },
			criarChecker: func(config.FirebirdConfig) (contingencia.Checker, error) { return fakeChecker, nil },
			criarColetor: func(*config.Config) (xmls.Coletor, error) { return &xmls.FakeColetor{}, nil },
			clock:        &scheduler.FakeClock{Atual: agora},
		},
	)

	if codigo != exitOK {
		t.Fatalf("código = %d, esperado 0 (stdout=%q, stderr=%q)", codigo, stdout.String(), stderr.String())
	}
	if len(fakeChecker.Chamadas) != 2 {
		t.Fatalf("esperava 2 checagens (diária + mensal), obteve %d", len(fakeChecker.Chamadas))
	}
	if len(fakeMailer.Enviadas) != 1 {
		t.Fatalf("esperava 1 alerta enviado (mensal respeita reenviar_a_cada após alerta diário), obteve %d", len(fakeMailer.Enviadas))
	}
	if !strings.Contains(stdout.String(), "alerta de contingência pendente enviado") {
		t.Errorf("log de console esperado não encontrado: %q", stdout.String())
	}

	pastaDados := filepath.Join(filepath.Dir(cfgPath), "dados")
	if _, err := os.Stat(filepath.Join(pastaDados, "state.json")); err != nil {
		t.Errorf("state.json deveria ter sido criado em %s: %v", pastaDados, err)
	}
	if _, err := os.Stat(filepath.Join(pastaDados, "logs", "cpenviaxml.log")); err != nil {
		t.Errorf("arquivo de log deveria ter sido criado em %s: %v", pastaDados, err)
	}
}

func TestRunTesteEmail(t *testing.T) {
	cfgPath := criarConfigTemporaria(t, configValidaTeste)

	t.Run("sucesso", func(t *testing.T) {
		fake := &email.FakeMailer{}
		var stdout, stderr bytes.Buffer
		codigo := runComDeps(
			[]string{"run", "--uma-vez", "--teste-email", "--config", cfgPath},
			&stdout,
			&stderr,
			depsCLI{
				criarMailer: func(config.SMTPConfig) (email.Mailer, error) { return fake, nil },
			},
		)
		if codigo != exitOK {
			t.Fatalf("código = %d, esperado 0 (stderr=%q)", codigo, stderr.String())
		}
		if len(fake.Enviadas) != 1 {
			t.Fatalf("esperava 1 e-mail enviado, obteve %d", len(fake.Enviadas))
		}
		if !strings.Contains(fake.Enviadas[0].Assunto, "[TESTE] CPEnviaXML - PDV 01") {
			t.Errorf("assunto inesperado: %q", fake.Enviadas[0].Assunto)
		}
		if !strings.Contains(stdout.String(), "E-mail de teste enviado com sucesso") {
			t.Errorf("stdout inesperado: %q", stdout.String())
		}
	})

	t.Run("erro no envio", func(t *testing.T) {
		fake := &email.FakeMailer{Err: errors.New("falha smtp")}
		var stdout, stderr bytes.Buffer
		codigo := runComDeps(
			[]string{"run", "--uma-vez", "--teste-email", "--config", cfgPath},
			&stdout,
			&stderr,
			depsCLI{
				criarMailer: func(config.SMTPConfig) (email.Mailer, error) { return fake, nil },
			},
		)
		if codigo != exitError || !strings.Contains(stderr.String(), "Erro ao enviar e-mail de teste") {
			t.Fatalf("resultado inesperado: codigo=%d stderr=%q", codigo, stderr.String())
		}
	})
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

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const yamlMinimoValido = `
pdv:
  numero: "01"
  razao_social: "Loja Exemplo Ltda"
  pasta_xml: C:\acwpdv\Nfce\Cfe

firebird:
  host: localhost
  banco: C:\AcwPdv\acwcaixa.gdb

smtp:
  host: smtp.exemplo.com.br
  porta: 587
  tls: starttls
  usuario: envio@exemplo.com.br
  remetente: "PDV <envio@exemplo.com.br>"

destinatarios:
  contabilidade:
    - contador@escritorio.com.br
  loja_suporte:
    - suporte@empresa.com.br

contingencia:
  horario_checagem: "07:00"

envio:
  horario: "08:30"
  assunto: "XMLs NFC-e"
`

func TestCarregarExampleYAML(t *testing.T) {
	caminho := filepath.Join("..", "..", "..", "configs", "config.example.yaml")
	cfg, err := Carregar(caminho)
	if err != nil {
		t.Fatalf("erro ao carregar configs/config.example.yaml: %v", err)
	}

	if cfg.PDV.Numero != "01" {
		t.Errorf("PDV.Numero = %q, esperado %q", cfg.PDV.Numero, "01")
	}
	if cfg.PDV.RazaoSocial != "Minha Loja Ltda" {
		t.Errorf("PDV.RazaoSocial = %q, esperado %q", cfg.PDV.RazaoSocial, "Minha Loja Ltda")
	}
	if cfg.Firebird.Porta != 3050 {
		t.Errorf("Firebird.Porta = %d, esperado 3050", cfg.Firebird.Porta)
	}
	if cfg.Contingencia.HorarioChecagem.String() != "07:00" {
		t.Errorf("HorarioChecagem = %q, esperado 07:00", cfg.Contingencia.HorarioChecagem.String())
	}
	if cfg.Envio.Horario.String() != "08:00" {
		t.Errorf("Envio.Horario = %q, esperado 08:00", cfg.Envio.Horario.String())
	}
}

func TestCarregarBytesPadroes(t *testing.T) {
	baseDir := `C:\CPEnviaXML`
	cfg, err := CarregarBytes([]byte(yamlMinimoValido), baseDir)
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}

	if cfg.Firebird.Porta != 3050 {
		t.Errorf("Firebird.Porta = %d, esperado 3050", cfg.Firebird.Porta)
	}
	if cfg.Firebird.Charset != "WIN1252" {
		t.Errorf("Firebird.Charset = %q, esperado WIN1252", cfg.Firebird.Charset)
	}
	if cfg.Contingencia.JanelaDias != 30 {
		t.Errorf("Contingencia.JanelaDias = %d, esperado 30", cfg.Contingencia.JanelaDias)
	}
	if cfg.AlertaContingencia.ReenviarACada != 24*time.Hour {
		t.Errorf("AlertaContingencia.ReenviarACada = %v, esperado 24h", cfg.AlertaContingencia.ReenviarACada)
	}
	if cfg.Envio.DiaMes != 1 {
		t.Errorf("Envio.DiaMes = %d, esperado 1", cfg.Envio.DiaMes)
	}
	if cfg.Envio.SufixoParte != " (parte {n} de {total})" {
		t.Errorf("Envio.SufixoParte = %q, esperado padrão", cfg.Envio.SufixoParte)
	}
	if cfg.Envio.LimiteEmailMB != 20 {
		t.Errorf("Envio.LimiteEmailMB = %d, esperado 20", cfg.Envio.LimiteEmailMB)
	}
	if cfg.Envio.SemMovimento != SemMovimentoAvisar {
		t.Errorf("Envio.SemMovimento = %q, esperado %q", cfg.Envio.SemMovimento, SemMovimentoAvisar)
	}
	if cfg.Servico.IntervaloVerificacao != 30*time.Minute {
		t.Errorf("Servico.IntervaloVerificacao = %v, esperado 30m", cfg.Servico.IntervaloVerificacao)
	}
	esperadoDados := filepath.Join(baseDir, "dados")
	if cfg.Servico.PastaDados != esperadoDados {
		t.Errorf("Servico.PastaDados = %q, esperado %q", cfg.Servico.PastaDados, esperadoDados)
	}
}

func TestCarregarBytesErrosValidacao(t *testing.T) {
	casos := []struct {
		nome       string
		substituir func(string) string
		erroContem string
	}{
		{
			nome:       "arquivo vazio",
			substituir: func(string) string { return "   \n  " },
			erroContem: "arquivo de configuração vazio",
		},
		{
			nome:       "somente comentarios",
			substituir: func(string) string { return "# apenas comentario\n" },
			erroContem: "arquivo de configuração vazio",
		},
		{
			nome:       "chave desconhecida no YAML",
			substituir: func(s string) string { return s + "\ncampo_inexistente: 123\n" },
			erroContem: "campo_inexistente",
		},
		{
			nome:       "pdv.numero vazio",
			substituir: func(s string) string { return strings.Replace(s, `numero: "01"`, `numero: ""`, 1) },
			erroContem: "pdv.numero é obrigatório",
		},
		{
			nome:       "pdv.razao_social vazio",
			substituir: func(s string) string { return strings.Replace(s, `razao_social: "Loja Exemplo Ltda"`, `razao_social: ""`, 1) },
			erroContem: "pdv.razao_social é obrigatório",
		},
		{
			nome:       "pdv.pasta_xml vazio",
			substituir: func(s string) string { return strings.Replace(s, `pasta_xml: C:\acwpdv\Nfce\Cfe`, `pasta_xml: ""`, 1) },
			erroContem: "pdv.pasta_xml é obrigatório",
		},
		{
			nome:       "firebird.porta invalida",
			substituir: func(s string) string { return strings.Replace(s, "host: localhost", "host: localhost\n  porta: 70000", 1) },
			erroContem: "firebird.porta inválida",
		},
		{
			nome:       "smtp.porta zero",
			substituir: func(s string) string { return strings.Replace(s, "porta: 587", "porta: 0", 1) },
			erroContem: "smtp.porta inválida",
		},
		{
			nome:       "smtp.tls invalido",
			substituir: func(s string) string { return strings.Replace(s, "tls: starttls", "tls: tls13", 1) },
			erroContem: "smtp.tls inválido",
		},
		{
			nome:       "smtp.remetente invalido",
			substituir: func(s string) string { return strings.Replace(s, `remetente: "PDV <envio@exemplo.com.br>"`, `remetente: "invalido"`, 1) },
			erroContem: "smtp.remetente inválido",
		},
		{
			nome:       "destinatarios.contabilidade invalido",
			substituir: func(s string) string { return strings.Replace(s, "contador@escritorio.com.br", "sem-arroba", 1) },
			erroContem: "destinatarios.contabilidade contém e-mail inválido",
		},
		{
			nome:       "destinatarios.loja_suporte vazio",
			substituir: func(s string) string { return strings.Replace(s, "  loja_suporte:\n    - suporte@empresa.com.br", "  loja_suporte: []", 1) },
			erroContem: "destinatarios.loja_suporte deve conter ao menos um endereço",
		},
		{
			nome:       "horario_checagem hora invalida",
			substituir: func(s string) string { return strings.Replace(s, `"07:00"`, `"25:00"`, 1) },
			erroContem: "hora deve estar entre 00 e 23",
		},
		{
			nome:       "horario_checagem formato curto",
			substituir: func(s string) string { return strings.Replace(s, `"07:00"`, `"7:00"`, 1) },
			erroContem: "use o formato HH:MM",
		},
		{
			nome:       "janela_dias zero explicito",
			substituir: func(s string) string { return strings.Replace(s, `horario_checagem: "07:00"`, "horario_checagem: \"07:00\"\n  janela_dias: 0", 1) },
			erroContem: "contingencia.janela_dias inválido",
		},
		{
			nome:       "reenviar_a_cada negativo",
			substituir: func(s string) string { return s + "\nalerta_contingencia:\n  reenviar_a_cada: -1h\n" },
			erroContem: "alerta_contingencia.reenviar_a_cada inválido",
		},
		{
			nome:       "dia_mes zero explicito",
			substituir: func(s string) string { return strings.Replace(s, `horario: "08:30"`, "dia_mes: 0\n  horario: \"08:30\"", 1) },
			erroContem: "envio.dia_mes inválido",
		},
		{
			nome:       "dia_mes maior que 28",
			substituir: func(s string) string { return strings.Replace(s, `horario: "08:30"`, "dia_mes: 29\n  horario: \"08:30\"", 1) },
			erroContem: "envio.dia_mes inválido",
		},
		{
			nome:       "envio.assunto vazio",
			substituir: func(s string) string { return strings.Replace(s, `assunto: "XMLs NFC-e"`, `assunto: ""`, 1) },
			erroContem: "envio.assunto é obrigatório",
		},
		{
			nome:       "envio.sufixo_parte sem placeholders",
			substituir: func(s string) string { return strings.Replace(s, `assunto: "XMLs NFC-e"`, "assunto: \"XMLs NFC-e\"\n  sufixo_parte: \" parte\"", 1) },
			erroContem: "envio.sufixo_parte deve conter os marcadores {n} e {total}",
		},
		{
			nome:       "envio.sem_movimento invalido",
			substituir: func(s string) string { return strings.Replace(s, `assunto: "XMLs NFC-e"`, "assunto: \"XMLs NFC-e\"\n  sem_movimento: pular", 1) },
			erroContem: "envio.sem_movimento inválido",
		},
		{
			nome:       "envio.limite_email_mb zero",
			substituir: func(s string) string { return strings.Replace(s, `assunto: "XMLs NFC-e"`, "assunto: \"XMLs NFC-e\"\n  limite_email_mb: 0", 1) },
			erroContem: "envio.limite_email_mb inválido",
		},
		{
			nome:       "servico.intervalo_verificacao zero",
			substituir: func(s string) string { return s + "\nservico:\n  intervalo_verificacao: 0s\n" },
			erroContem: "servico.intervalo_verificacao inválido",
		},
		{
			nome:       "servico.pasta_dados vazia explicita",
			substituir: func(s string) string { return s + "\nservico:\n  pasta_dados: \"\"\n" },
			erroContem: "servico.pasta_dados é obrigatório",
		},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			conteudo := tc.substituir(yamlMinimoValido)
			_, err := CarregarBytes([]byte(conteudo), `C:\app`)
			if err == nil {
				t.Fatalf("esperava erro contendo %q, mas carregou sem erro", tc.erroContem)
			}
			if !strings.Contains(err.Error(), tc.erroContem) {
				t.Errorf("erro = %q, esperado conter %q", err.Error(), tc.erroContem)
			}
		})
	}
}

func TestResolverCaminhoEPastaDados(t *testing.T) {
	if got := ResolverCaminhoComBase("", `C:\CPEnviaXML`); got != `C:\CPEnviaXML\config.yaml` {
		t.Errorf("ResolverCaminhoComBase vazio = %q, esperado %q", got, `C:\CPEnviaXML\config.yaml`)
	}
	if got := ResolverCaminhoComBase(`D:\configs\loja.yaml`, `C:\CPEnviaXML`); got != `D:\configs\loja.yaml` {
		t.Errorf("ResolverCaminhoComBase informado = %q, esperado %q", got, `D:\configs\loja.yaml`)
	}
	if got := ResolverPastaDados(`.\dados`, `C:\CPEnviaXML`); got != `C:\CPEnviaXML\dados` {
		t.Errorf("ResolverPastaDados relativo = %q, esperado %q", got, `C:\CPEnviaXML\dados`)
	}
	if got := ResolverPastaDados(`D:\DadosACW`, `C:\CPEnviaXML`); got != `D:\DadosACW` {
		t.Errorf("ResolverPastaDados absoluto = %q, esperado %q", got, `D:\DadosACW`)
	}
}

func TestCarregarArquivoInexistente(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "nao-existe.yaml")
	if _, err := Carregar(caminho); err == nil {
		t.Fatal("esperava erro ao carregar arquivo inexistente")
	}
}

func TestCarregarDoDiscoEHorarioNoDia(t *testing.T) {
	dir := t.TempDir()
	caminho := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(caminho, []byte(yamlMinimoValido), 0o600); err != nil {
		t.Fatalf("erro ao gravar config temporária: %v", err)
	}

	cfg, err := Carregar(caminho)
	if err != nil {
		t.Fatalf("erro ao carregar config temporária: %v", err)
	}

	esperadoDados := filepath.Join(dir, "dados")
	if cfg.Servico.PastaDados != esperadoDados {
		t.Errorf("PastaDados = %q, esperado %q", cfg.Servico.PastaDados, esperadoDados)
	}

	loc := time.FixedZone("BRT", -3*3600)
	base := time.Date(2026, 12, 1, 15, 45, 0, 0, loc)
	got := cfg.Envio.Horario.NoDia(base)
	esperado := time.Date(2026, 12, 1, 8, 30, 0, 0, loc)
	if !got.Equal(esperado) {
		t.Errorf("NoDia = %v, esperado %v", got, esperado)
	}
}

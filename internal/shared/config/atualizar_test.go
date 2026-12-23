package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAtualizarSenhaSMTPPreservaComentarios(t *testing.T) {
	dir := t.TempDir()
	caminho := filepath.Join(dir, "config.yaml")

	original := `# Comentário inicial do cliente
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
  senha_cifrada: "" # comentário na linha da senha
  remetente: "PDV <envio@exemplo.com.br>"

destinatarios:
  contabilidade:
    - contador@escritorio.com.br
  loja_suporte:
    - suporte@empresa.com.br

contingencia:
  horario_checagem: "07:00"

envio:
  horario: "08:00"
  assunto: "XMLs NFC-e"
`

	if err := os.WriteFile(caminho, []byte(original), 0o600); err != nil {
		t.Fatalf("erro ao gravar config inicial: %v", err)
	}

	cifrada := "dpapi:QUJDREVGRw=="
	if err := AtualizarSenhaSMTP(caminho, cifrada); err != nil {
		t.Fatalf("erro ao atualizar senha SMTP: %v", err)
	}

	atualizadoBytes, err := os.ReadFile(caminho)
	if err != nil {
		t.Fatalf("erro ao reler config atualizada: %v", err)
	}
	atualizado := string(atualizadoBytes)

	if !strings.Contains(atualizado, "# Comentário inicial do cliente") {
		t.Errorf("comentário inicial foi perdido:\n%s", atualizado)
	}
	if !strings.Contains(atualizado, "# comentário na linha da senha") {
		t.Errorf("comentário da linha da senha foi perdido:\n%s", atualizado)
	}

	cfg, err := Carregar(caminho)
	if err != nil {
		t.Fatalf("config atualizada não carrega: %v", err)
	}
	if cfg.SMTP.SenhaCifrada != cifrada {
		t.Errorf("SMTP.SenhaCifrada = %q, esperado %q", cfg.SMTP.SenhaCifrada, cifrada)
	}

	// Garante ausência de arquivos temporários residuais.
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("erro ao listar pasta: %v", err)
	}
	for _, e := range entradas {
		if strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("arquivo temporário residual encontrado: %s", e.Name())
		}
	}
}

func TestAtualizarSenhaSMTPInsereChaveQuandoAusente(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(caminho, []byte(yamlMinimoValido), 0o600); err != nil {
		t.Fatalf("erro ao gravar config: %v", err)
	}

	cifrada := "dpapi:MTIzNDU2"
	if err := AtualizarSenhaSMTP(caminho, cifrada); err != nil {
		t.Fatalf("erro ao inserir senha_cifrada: %v", err)
	}

	cfg, err := Carregar(caminho)
	if err != nil {
		t.Fatalf("erro ao recarregar config: %v", err)
	}
	if cfg.SMTP.SenhaCifrada != cifrada {
		t.Errorf("SMTP.SenhaCifrada = %q, esperado %q", cfg.SMTP.SenhaCifrada, cifrada)
	}
}

func TestAtualizarSenhaSMTPErros(t *testing.T) {
	if err := AtualizarSenhaSMTP("", "dpapi:abc"); err == nil {
		t.Error("esperava erro para caminho vazio")
	}
	if err := AtualizarSenhaSMTP("config.yaml", ""); err == nil {
		t.Error("esperava erro para senha cifrada vazia")
	}
	if err := AtualizarSenhaSMTP(filepath.Join(t.TempDir(), "inexistente.yaml"), "dpapi:abc"); err == nil {
		t.Error("esperava erro para arquivo inexistente")
	}

	semSMTP := filepath.Join(t.TempDir(), "sem-smtp.yaml")
	if err := os.WriteFile(semSMTP, []byte("pdv:\n  numero: \"01\"\n"), 0o600); err != nil {
		t.Fatalf("erro ao criar arquivo: %v", err)
	}
	if err := AtualizarSenhaSMTP(semSMTP, "dpapi:abc"); err == nil {
		t.Error("esperava erro para arquivo sem seção smtp")
	}
}

func TestSalvarConfigCompletaERecarregar(t *testing.T) {
	dir := t.TempDir()
	caminho := filepath.Join(dir, "sub", "config.yaml")

	cfg := PadraoInicial()
	cfg.PDV.Numero = "05"
	cfg.PDV.RazaoSocial = "Supermercado Central"
	cfg.SMTP.Host = "smtp.central.com.br"
	cfg.SMTP.Usuario = "xml@central.com.br"
	cfg.SMTP.SenhaCifrada = "dpapi:QUJD"
	cfg.SMTP.Remetente = "PDV 05 <xml@central.com.br>"
	cfg.Destinatarios.Contabilidade = []string{"contabil@escritorio.com.br"}
	cfg.Destinatarios.LojaSuporte = []string{"suporte@central.com.br"}

	if err := Salvar(caminho, cfg); err != nil {
		t.Fatalf("erro ao salvar config completa: %v", err)
	}

	recarregada, err := Carregar(caminho)
	if err != nil {
		t.Fatalf("erro ao recarregar config salva: %v", err)
	}
	if recarregada.PDV.Numero != "05" || recarregada.PDV.RazaoSocial != "Supermercado Central" {
		t.Errorf("PDV inesperado após recarga: %+v", recarregada.PDV)
	}
	if recarregada.SMTP.SenhaCifrada != "dpapi:QUJD" {
		t.Errorf("SenhaCifrada = %q, esperado dpapi:QUJD", recarregada.SMTP.SenhaCifrada)
	}

	// Config inválida deve ser rejeitada sem gravar.
	cfgInvalida := PadraoInicial()
	if err := Salvar(filepath.Join(dir, "invalida.yaml"), cfgInvalida); err == nil {
		t.Error("esperava erro ao salvar config incompleta/inválida")
	}
}

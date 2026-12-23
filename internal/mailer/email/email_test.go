package email

import (
	"bufio"
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/shared/config"
)

func configExemploTeste() *config.Config {
	return &config.Config{
		PDV: config.PDVConfig{
			Numero:      "01",
			RazaoSocial: "Supermercado Sol & Lua Ltda",
		},
		Destinatarios: config.DestinatariosConfig{
			Contabilidade: []string{"contador@escritorio.com.br"},
			LojaSuporte:   []string{"gerente@loja.com.br", "suporte@empresa.com.br"},
		},
		Envio: config.EnvioConfig{
			Assunto:     "XMLs NFC-e",
			SufixoParte: " (parte {n} de {total})",
		},
	}
}

func TestFormatarValorBRL(t *testing.T) {
	casos := []struct {
		valor    float64
		esperado string
	}{
		{0, "R$ 0,00"},
		{5.5, "R$ 5,50"},
		{59.9, "R$ 59,90"},
		{1234.56, "R$ 1.234,56"},
		{1000000.05, "R$ 1.000.000,05"},
		{-12.3, "-R$ 12,30"},
	}

	for _, tc := range casos {
		if got := FormatarValorBRL(tc.valor); got != tc.esperado {
			t.Errorf("FormatarValorBRL(%v) = %q, esperado %q", tc.valor, got, tc.esperado)
		}
	}
}

func TestFormatarAssuntoEnvio(t *testing.T) {
	gotUnico := FormatarAssuntoEnvio("XMLs NFC-e", "202611", " (parte {n} de {total})", 1, 1)
	if gotUnico != "XMLs NFC-e - 11/2026" {
		t.Errorf("assunto parte única = %q, esperado %q", gotUnico, "XMLs NFC-e - 11/2026")
	}

	gotMultiplo := FormatarAssuntoEnvio("XMLs NFC-e", "202611", " (parte {n} de {total})", 2, 3)
	if gotMultiplo != "XMLs NFC-e - 11/2026 (parte 2 de 3)" {
		t.Errorf("assunto múltiplas partes = %q, esperado %q", gotMultiplo, "XMLs NFC-e - 11/2026 (parte 2 de 3)")
	}
}

func TestMontarAlertaContingencia(t *testing.T) {
	cfg := configExemploTeste()
	loc := time.FixedZone("BRT", -3*3600)
	cupons := []contingencia.Cupom{
		{Numero: "1001", Data: time.Date(2026, 11, 20, 10, 15, 30, 0, loc), Valor: 1234.56},
		{Numero: "1002", Data: time.Date(2026, 11, 21, 18, 5, 0, 0, loc), Valor: 45.00},
	}

	msgDiaria, err := MontarAlertaContingencia(cfg, DadosAlertaContingencia{
		Cupons: cupons,
		Desde:  time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
	})
	if err != nil {
		t.Fatalf("erro ao montar alerta diário: %v", err)
	}

	if msgDiaria.Assunto != "[ALERTA] Contingência pendente - PDV 01 - Supermercado Sol & Lua Ltda" {
		t.Errorf("assunto inesperado: %q", msgDiaria.Assunto)
	}
	if len(msgDiaria.Para) != 2 {
		t.Errorf("esperava 2 destinatários, obteve %v", msgDiaria.Para)
	}
	for _, trecho := range []string{
		"Supermercado Sol &amp; Lua Ltda", // escape HTML do '&'
		"1001",
		"20/11/2026 10:15:30",
		"R$ 1.234,56",
		"1002",
		"R$ 45,00",
	} {
		if !strings.Contains(msgDiaria.CorpoHTML, trecho) {
			t.Errorf("alerta diário não contém %q", trecho)
		}
	}
	if strings.Contains(msgDiaria.CorpoHTML, "Envio mensal bloqueado") {
		t.Error("alerta diário não deveria conter aviso de envio mensal bloqueado")
	}

	msgMensal, err := MontarAlertaContingencia(cfg, DadosAlertaContingencia{
		Cupons:              cupons,
		Desde:               time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
		BloqueouEnvioMensal: true,
		PeriodoBloqueado:    "202611",
	})
	if err != nil {
		t.Fatalf("erro ao montar alerta mensal: %v", err)
	}
	if !strings.Contains(msgMensal.CorpoHTML, "Envio mensal bloqueado") || !strings.Contains(msgMensal.CorpoHTML, "11/2026") {
		t.Errorf("alerta mensal deveria informar bloqueio do período 11/2026")
	}
}

func TestMontarEnvioMensalESemMovimento(t *testing.T) {
	cfg := configExemploTeste()

	msgParte, err := MontarEnvioMensal(cfg, DadosEnvioMensal{
		Periodo:        "202611",
		TotalXMLs:      240,
		XMLsNestaParte: 120,
		Parte:          2,
		TotalPartes:    3,
		Anexo:          Anexo{Caminho: `C:\tmp\parte2.zip`, NomeArquivo: "NFCe_PDV01_202611_parte2de3.zip"},
	})
	if err != nil {
		t.Fatalf("erro ao montar envio mensal: %v", err)
	}
	if msgParte.Assunto != "XMLs NFC-e - 11/2026 (parte 2 de 3)" {
		t.Errorf("assunto = %q", msgParte.Assunto)
	}
	for _, trecho := range []string{"11/2026", "240", "120", "Parte 2 de 3", "completo e independente"} {
		if !strings.Contains(msgParte.CorpoHTML, trecho) {
			t.Errorf("corpo mensal não contém %q", trecho)
		}
	}
	if len(msgParte.Anexos) != 1 || msgParte.Anexos[0].NomeArquivo != "NFCe_PDV01_202611_parte2de3.zip" {
		t.Errorf("anexos inesperados: %+v", msgParte.Anexos)
	}

	msgSemMov, err := MontarSemMovimento(cfg, DadosSemMovimento{Periodo: "202611"})
	if err != nil {
		t.Fatalf("erro ao montar sem movimento: %v", err)
	}
	if msgSemMov.Assunto != "XMLs NFC-e - 11/2026 - Sem movimento" {
		t.Errorf("assunto sem movimento = %q", msgSemMov.Assunto)
	}
	if !strings.Contains(msgSemMov.CorpoHTML, "11/2026") || !strings.Contains(msgSemMov.CorpoHTML, "PDV 01") {
		t.Errorf("corpo sem movimento incompleto")
	}
}

// servidorSMTPMock recebe uma mensagem SMTP simples em 127.0.0.1 para validar o SMTPMailer real.
type servidorSMTPMock struct {
	ln       net.Listener
	mu       sync.Mutex
	mailFrom string
	rcptTo   []string
	dados    string
}

func iniciarSMTPMock(t *testing.T) (*servidorSMTPMock, string, int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("erro ao abrir porta mock SMTP: %v", err)
	}
	srv := &servidorSMTPMock{ln: ln}
	go srv.servir()
	t.Cleanup(func() { _ = ln.Close() })

	addr := ln.Addr().(*net.TCPAddr)
	return srv, addr.IP.String(), addr.Port
}

func (s *servidorSMTPMock) servir() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.tratarConexao(conn)
	}
}

func (s *servidorSMTPMock) tratarConexao(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)

	responder := func(linha string) {
		_, _ = w.WriteString(linha + "\r\n")
		_ = w.Flush()
	}

	responder("220 localhost ESMTP mock")

	emDados := false
	var corpo strings.Builder

	for {
		linha, err := r.ReadString('\n')
		if err != nil {
			return
		}
		linhaLimpa := strings.TrimRight(linha, "\r\n")

		if emDados {
			if linhaLimpa == "." {
				s.mu.Lock()
				s.dados = corpo.String()
				s.mu.Unlock()
				emDados = false
				responder("250 OK")
				continue
			}
			corpo.WriteString(linha)
			continue
		}

		upper := strings.ToUpper(linhaLimpa)
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			responder("250-localhost")
			responder("250 SIZE 35882577")
		case strings.HasPrefix(upper, "MAIL FROM:"):
			s.mu.Lock()
			s.mailFrom = linhaLimpa
			s.mu.Unlock()
			responder("250 OK")
		case strings.HasPrefix(upper, "RCPT TO:"):
			s.mu.Lock()
			s.rcptTo = append(s.rcptTo, linhaLimpa)
			s.mu.Unlock()
			responder("250 OK")
		case upper == "DATA":
			emDados = true
			responder("354 Start mail input")
		case upper == "QUIT":
			responder("221 Bye")
			return
		case upper == "RSET", upper == "NOOP":
			responder("250 OK")
		default:
			responder("250 OK")
		}
	}
}

func TestSMTPMailerEnvioComAnexoContraServidorLocal(t *testing.T) {
	srv, host, porta := iniciarSMTPMock(t)

	anexoPath := filepath.Join(t.TempDir(), "arquivo_tmp.zip")
	if err := os.WriteFile(anexoPath, []byte("conteudo-zip-teste"), 0o600); err != nil {
		t.Fatalf("erro ao criar anexo temporário: %v", err)
	}

	mailer, err := NovoSMTPMailer(config.SMTPConfig{
		Host:      host,
		Porta:     porta,
		TLS:       config.TLSNenhum,
		Remetente: "PDV 01 <envio@exemplo.com.br>",
	}, "")
	if err != nil {
		t.Fatalf("erro ao criar SMTPMailer: %v", err)
	}

	msg := Mensagem{
		Para:      []string{"contador@escritorio.com.br"},
		Assunto:   "XMLs NFC-e - 11/2026",
		CorpoHTML: "<p>Envio de teste</p>",
		Anexos: []Anexo{
			{Caminho: anexoPath, NomeArquivo: "NFCe_PDV01_202611.zip"},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := mailer.Enviar(ctx, msg); err != nil {
		t.Fatalf("erro ao enviar e-mail para mock local: %v", err)
	}

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if !strings.Contains(srv.mailFrom, "envio@exemplo.com.br") {
		t.Errorf("MAIL FROM inesperado: %q", srv.mailFrom)
	}
	if len(srv.rcptTo) != 1 || !strings.Contains(srv.rcptTo[0], "contador@escritorio.com.br") {
		t.Errorf("RCPT TO inesperado: %v", srv.rcptTo)
	}
	if !strings.Contains(srv.dados, "NFCe_PDV01_202611.zip") {
		t.Errorf("dados MIME não contêm o nome do anexo esperado")
	}
	if !strings.Contains(srv.dados, "XMLs NFC-e - 11/2026") {
		t.Errorf("dados MIME não contêm o assunto esperado")
	}
}

func TestNovoSMTPMailerComDPAPIErros(t *testing.T) {
	base := config.SMTPConfig{
		Host:      "smtp.exemplo.com.br",
		Porta:     587,
		TLS:       config.TLSStartTLS,
		Usuario:   "envio@exemplo.com.br",
		Remetente: "envio@exemplo.com.br",
	}

	if _, err := NovoSMTPMailerComDPAPI(base, func(string) (string, error) { return "ok", nil }); err == nil {
		t.Error("esperava erro quando usuario está preenchido e senha_cifrada está vazia")
	}

	base.SenhaCifrada = "dpapi:xxx"
	if _, err := NovoSMTPMailerComDPAPI(base, func(string) (string, error) { return "", errors.New("falha dpapi") }); err == nil {
		t.Error("esperava erro quando decifragem DPAPI falha")
	}

	m, err := NovoSMTPMailerComDPAPI(base, func(string) (string, error) { return "segredo", nil })
	if err != nil || m == nil {
		t.Fatalf("esperava sucesso na criação do SMTPMailer: err=%v", err)
	}
}

func TestFakeMailer(t *testing.T) {
	fake := &FakeMailer{}
	msg := Mensagem{
		Para:      []string{"a@b.com"},
		Assunto:   "Teste",
		CorpoHTML: "<p>Oi</p>",
	}
	if err := fake.Enviar(context.Background(), msg); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(fake.Enviadas) != 1 || fake.Enviadas[0].Assunto != "Teste" {
		t.Fatalf("mensagens registradas inesperadas: %+v", fake.Enviadas)
	}
}

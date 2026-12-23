package ui

import (
	"strings"
	"testing"
	"time"

	"acw-agentes/internal/mailer/job"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/shared/config"
)

func TestMontarResumoStatusSemHistoricoEComHistorico(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	agora := time.Date(2026, 12, 15, 10, 0, 0, 0, loc)

	vazio := MontarResumoStatus(nil, nil, agora)
	if vazio.Configurada || vazio.UltimoPeriodoSugerido != "11/2026" {
		t.Errorf("resumo vazio inesperado: %+v", vazio)
	}
	if !strings.Contains(vazio.UltimoEmailData, "Nenhum e-mail") {
		t.Errorf("UltimoEmailData = %q", vazio.UltimoEmailData)
	}

	cfg := config.PadraoInicial()
	cfg.PDV.Numero = "02"
	cfg.PDV.RazaoSocial = "Mercado Bom Preço"

	est := state.NovoEstado()
	est.MarcarChecagemDiaria(agora)
	est.ConcluirPeriodo("202611", 2, 180, false, false, time.Date(2026, 12, 1, 8, 12, 0, 0, loc))
	est.RegistrarEmailEnviado(state.RegistroEmail{
		EnviadoEm:     time.Date(2026, 12, 1, 8, 12, 30, 0, loc),
		Tipo:          state.TipoEmailEnvioMensal,
		Periodo:       "202611",
		Destinatarios: []string{"contador@escritorio.com.br"},
		Resumo:        "Parte 2 de 2 (80 XMLs)",
	})

	res := MontarResumoStatus(est, cfg, agora)
	if !res.Configurada || res.PDVTexto != "PDV 02 — Mercado Bom Preço" {
		t.Errorf("PDVTexto inesperado: %q", res.PDVTexto)
	}
	if res.UltimoEmailData != "01/12/2026 08:12:30" || res.UltimoEmailTipo != "Envio mensal de XMLs" || res.UltimoEmailPeriodo != "11/2026" {
		t.Errorf("dados do último e-mail inesperados: %+v", res)
	}
	if !strings.Contains(res.UltimoPeriodoTexto, "11/2026") || !strings.Contains(res.UltimoPeriodoTexto, "180 XML(s)") {
		t.Errorf("UltimoPeriodoTexto inesperado: %q", res.UltimoPeriodoTexto)
	}
	if res.UltimaChecagemTexto != "15/12/2026" {
		t.Errorf("UltimaChecagemTexto = %q, esperado 15/12/2026", res.UltimaChecagemTexto)
	}
}

func TestFormularioConfigIdaEVoltaEPreservacaoSenha(t *testing.T) {
	cfgOrig := config.PadraoInicial()
	cfgOrig.PDV.Numero = "01"
	cfgOrig.PDV.RazaoSocial = "Loja Modelo"
	cfgOrig.SMTP.Host = "smtp.modelo.com.br"
	cfgOrig.SMTP.Usuario = "envio@modelo.com.br"
	cfgOrig.SMTP.SenhaCifrada = "dpapi:SENHA_ANTIGA"
	cfgOrig.SMTP.Remetente = "PDV <envio@modelo.com.br>"
	cfgOrig.Destinatarios.Contabilidade = []string{"contabil@modelo.com.br"}
	cfgOrig.Destinatarios.LojaSuporte = []string{"gerente@modelo.com.br", "suporte@modelo.com.br"}

	form := FormularioDeConfig(cfgOrig)

	// 1. Sem digitar nova senha -> preserva senha cifrada anterior.
	cfgSemTroca, err := form.ParaConfig(func(string) (string, error) {
		t.Fatal("não deveria chamar cifrarSenha quando SMTPNovaSenha está vazia")
		return "", nil
	})
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if cfgSemTroca.SMTP.SenhaCifrada != "dpapi:SENHA_ANTIGA" {
		t.Errorf("senha antiga não preservada: %q", cfgSemTroca.SMTP.SenhaCifrada)
	}

	// 2. Digitando nova senha e destinatários separados por ';' -> cifra e separa corretamente.
	form.SMTPNovaSenha = "NovaSenha2026!"
	form.DestLojaSuporte = "a@loja.com.br; b@loja.com.br"
	cfgComTroca, err := form.ParaConfig(func(s string) (string, error) {
		return "dpapi:CIFRADA_" + s, nil
	})
	if err != nil {
		t.Fatalf("erro inesperado com troca de senha: %v", err)
	}
	if cfgComTroca.SMTP.SenhaCifrada != "dpapi:CIFRADA_NovaSenha2026!" {
		t.Errorf("nova senha cifrada inesperada: %q", cfgComTroca.SMTP.SenhaCifrada)
	}
	if len(cfgComTroca.Destinatarios.LojaSuporte) != 2 || cfgComTroca.Destinatarios.LojaSuporte[1] != "b@loja.com.br" {
		t.Errorf("destinatários loja_suporte inesperados: %v", cfgComTroca.Destinatarios.LojaSuporte)
	}

	// 3. Erro em campo inválido.
	formInvalido := form
	formInvalido.DiaMesEnvio = "35"
	if _, err := formInvalido.ParaConfig(func(s string) (string, error) { return "dpapi:x", nil }); err == nil {
		t.Error("esperava erro para dia_mes=35")
	}
}

func TestValidarPeriodoReenvioEFormatarResultado(t *testing.T) {
	p, err := ValidarPeriodoReenvio("11/2026")
	if err != nil || p.AAAAMM() != "202611" {
		t.Fatalf("ValidarPeriodoReenvio(11/2026) falhou: %+v err=%v", p, err)
	}
	if _, err := ValidarPeriodoReenvio(""); err == nil {
		t.Error("esperava erro para período vazio")
	}
	if _, err := ValidarPeriodoReenvio("99/2026"); err == nil {
		t.Error("esperava erro para mês 99")
	}

	txt := FormatarResultadoReenvio(job.ResultadoEnvio{
		Periodo:     scheduler.Periodo{Ano: 2026, Mes: time.November},
		TotalPartes: 2,
		TotalXMLs:   120,
		Manual:      true,
	})
	if !strings.Contains(txt, "11/2026") || !strings.Contains(txt, "120") {
		t.Errorf("texto de resultado inesperado: %q", txt)
	}
}

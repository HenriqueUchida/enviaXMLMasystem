package ui

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"acw-agentes/internal/mailer/job"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/shared/config"
)

// VersaoPadrao pode ser sobrescrita em tempo de compilação via -ldflags "-X ...".
var VersaoPadrao = "1.0.0"

// OpcoesApp concentra os callbacks entre a interface Win32 e o núcleo do CPEnviaXML.
type OpcoesApp struct {
	Versao            string
	CaminhoConfig     string
	CaminhoIcone      string
	ObterConfig       func() *config.Config
	ObterEstado       func() (*state.Estado, error)
	ReenviarUltimo    func(ctx context.Context) (job.ResultadoEnvio, error)
	ReenviarPeriodo   func(ctx context.Context, periodo scheduler.Periodo) (job.ResultadoEnvio, error)
	SalvarConfig      func(cfg *config.Config) error
	CifrarSenha       func(textoPlano string) (string, error)
	AutostartAtivo    func() (bool, error)
	DefinirAutostart  func(ativo bool) error
	AoEncerrar        func()
	AbrirConfigInicio bool
}

// ResumoStatus consolida as informações exibidas na aba Status da janela principal.
type ResumoStatus struct {
	PDVTexto               string
	AgendadorTexto         string
	UltimoEmailData        string
	UltimoEmailTipo        string
	UltimoEmailPeriodo     string
	UltimoEmailDestino     string
	UltimoEmailResumo      string
	UltimoPeriodoTexto     string
	UltimaChecagemTexto    string
	UltimoPeriodoSugerido  string
	Configurada            bool
}

// MontarResumoStatus formata o estado persistido e a configuração para exibição amigável na tela.
func MontarResumoStatus(est *state.Estado, cfg *config.Config, agora time.Time) ResumoStatus {
	res := ResumoStatus{
		PDVTexto:              "Não configurado (clique em ⚙ Configuração)",
		AgendadorTexto:        "Aguardando configuração válida",
		UltimoEmailData:       "Nenhum e-mail enviado até o momento",
		UltimoEmailTipo:       "-",
		UltimoEmailPeriodo:    "-",
		UltimoEmailDestino:    "-",
		UltimoEmailResumo:     "-",
		UltimoPeriodoTexto:    "Nenhum período mensal enviado até o momento",
		UltimaChecagemTexto:   "Nenhuma checagem diária registrada",
		UltimoPeriodoSugerido: scheduler.PeriodoAnterior(agora).MMAAAA(),
	}

	if cfg != nil {
		res.Configurada = true
		res.PDVTexto = fmt.Sprintf("PDV %s — %s", cfg.PDV.Numero, cfg.PDV.RazaoSocial)
		res.AgendadorTexto = fmt.Sprintf(
			"Ativo (verificação a cada %s | diária %s | mensal dia %02d às %s)",
			cfg.Servico.IntervaloVerificacao,
			cfg.Contingencia.HorarioChecagem.String(),
			cfg.Envio.DiaMes,
			cfg.Envio.Horario.String(),
		)
	}

	if est == nil {
		return res
	}

	if est.UltimoEmail != nil {
		res.UltimoEmailData = est.UltimoEmail.EnviadoEm.Format("02/01/2006 15:04:05")
		res.UltimoEmailTipo = nomeAmigavelTipoEmail(est.UltimoEmail.Tipo)
		if est.UltimoEmail.Periodo != "" {
			if p, err := scheduler.ParsePeriodo(est.UltimoEmail.Periodo); err == nil {
				res.UltimoEmailPeriodo = p.MMAAAA()
			} else {
				res.UltimoEmailPeriodo = est.UltimoEmail.Periodo
			}
		}
		if len(est.UltimoEmail.Destinatarios) > 0 {
			res.UltimoEmailDestino = strings.Join(est.UltimoEmail.Destinatarios, ", ")
		}
		if est.UltimoEmail.Resumo != "" {
			res.UltimoEmailResumo = est.UltimoEmail.Resumo
		}
	}

	if periodo, envio, ok := est.UltimoPeriodoEnviado(); ok {
		periodoExib := periodo
		if p, err := scheduler.ParsePeriodo(periodo); err == nil {
			periodoExib = p.MMAAAA()
		}
		detalhe := fmt.Sprintf("%d parte(s), %d XML(s)", envio.TotalPartes, envio.TotalXMLs)
		if envio.SemMovimento {
			detalhe = "Sem movimento"
		}
		if envio.Manual {
			detalhe += " [manual]"
		}
		res.UltimoPeriodoTexto = fmt.Sprintf("%s em %s (%s)", periodoExib, envio.EnviadoEm.Format("02/01/2006 15:04"), detalhe)
	}

	if est.UltimaChecagemDiaria != "" {
		if t, err := time.Parse("2006-01-02", est.UltimaChecagemDiaria); err == nil {
			res.UltimaChecagemTexto = t.Format("02/01/2006")
		} else {
			res.UltimaChecagemTexto = est.UltimaChecagemDiaria
		}
	}

	return res
}

func nomeAmigavelTipoEmail(tipo string) string {
	switch tipo {
	case state.TipoEmailEnvioMensal:
		return "Envio mensal de XMLs"
	case state.TipoEmailReenvioManual:
		return "Reenvio manual de XMLs"
	case state.TipoEmailAlertaContingencia:
		return "Alerta de contingência pendente"
	case state.TipoEmailSemMovimento:
		return "Aviso de sem movimento"
	default:
		if strings.TrimSpace(tipo) == "" {
			return "-"
		}
		return tipo
	}
}

// ValidarPeriodoReenvio valida o campo digitado na aba Reenvio (aceita MM/AAAA ou AAAAMM).
func ValidarPeriodoReenvio(texto string) (scheduler.Periodo, error) {
	texto = strings.TrimSpace(texto)
	if texto == "" {
		return scheduler.Periodo{}, errors.New("informe o período desejado no formato MM/AAAA (ex.: 11/2026) ou AAAAMM (ex.: 202611)")
	}
	p, err := scheduler.ParsePeriodo(texto)
	if err != nil {
		return scheduler.Periodo{}, fmt.Errorf("período %q inválido. Use MM/AAAA (ex.: 11/2026) ou AAAAMM (ex.: 202611)", texto)
	}
	return p, nil
}

// FormatarResultadoReenvio monta o texto amigável exibido ao usuário após concluir um reenvio manual.
func FormatarResultadoReenvio(res job.ResultadoEnvio) string {
	if res.SemMovimento {
		if res.AvisadoSemMovimento {
			return fmt.Sprintf("Período %s sem arquivos XML.\nUm aviso de 'Sem movimento' foi enviado à contabilidade.", res.Periodo.MMAAAA())
		}
		return fmt.Sprintf("Período %s sem arquivos XML.\nNenhum e-mail enviado (configurado como 'ignorar').", res.Periodo.MMAAAA())
	}
	return fmt.Sprintf(
		"Reenvio do período %s concluído com sucesso!\n\nPartes enviadas: %d\nTotal de XMLs: %d",
		res.Periodo.MMAAAA(),
		res.TotalPartes,
		res.TotalXMLs,
	)
}

// FormularioConfig representa os campos editáveis na janela ⚙ Configuração.
type FormularioConfig struct {
	PDVNumero      string
	PDVRazaoSocial string
	PDVPastaXML    string

	FirebirdHost    string
	FirebirdPorta   string
	FirebirdBanco   string
	FirebirdCharset string

	SMTPHost            string
	SMTPPorta           string
	SMTPTLS             string
	SMTPUsuario         string
	SMTPNovaSenha       string // em branco = mantém SenhaCifradaAtual
	SMTPSenhaCifradaAnt string
	SMTPRemetente       string

	DestContabilidade string // separados por vírgula ou ponto-e-vírgula
	DestLojaSuporte   string // separados por vírgula ou ponto-e-vírgula

	HorarioChecagem      string
	JanelaDias           string
	ReenviarAlertaACada  string
	DiaMesEnvio          string
	HorarioEnvio         string
	AssuntoEnvio         string
	SufixoParte          string
	LimiteEmailMB        string
	SemMovimento         string
	IntervaloVerificacao string
	PastaDados           string
}

// FormularioDeConfig converte uma *config.Config em campos de texto para edição em tela.
func FormularioDeConfig(cfg *config.Config) FormularioConfig {
	if cfg == nil {
		cfg = config.PadraoInicial()
	}
	return FormularioConfig{
		PDVNumero:            cfg.PDV.Numero,
		PDVRazaoSocial:       cfg.PDV.RazaoSocial,
		PDVPastaXML:          cfg.PDV.PastaXML,
		FirebirdHost:         cfg.Firebird.Host,
		FirebirdPorta:        strconv.Itoa(cfg.Firebird.Porta),
		FirebirdBanco:        cfg.Firebird.Banco,
		FirebirdCharset:      cfg.Firebird.Charset,
		SMTPHost:             cfg.SMTP.Host,
		SMTPPorta:            strconv.Itoa(cfg.SMTP.Porta),
		SMTPTLS:              cfg.SMTP.TLS,
		SMTPUsuario:          cfg.SMTP.Usuario,
		SMTPSenhaCifradaAnt:  cfg.SMTP.SenhaCifrada,
		SMTPRemetente:        cfg.SMTP.Remetente,
		DestContabilidade:    strings.Join(cfg.Destinatarios.Contabilidade, ", "),
		DestLojaSuporte:      strings.Join(cfg.Destinatarios.LojaSuporte, ", "),
		HorarioChecagem:      cfg.Contingencia.HorarioChecagem.String(),
		JanelaDias:           strconv.Itoa(cfg.Contingencia.JanelaDias),
		ReenviarAlertaACada:  cfg.AlertaContingencia.ReenviarACada.String(),
		DiaMesEnvio:          strconv.Itoa(cfg.Envio.DiaMes),
		HorarioEnvio:         cfg.Envio.Horario.String(),
		AssuntoEnvio:         cfg.Envio.Assunto,
		SufixoParte:          cfg.Envio.SufixoParte,
		LimiteEmailMB:        strconv.Itoa(cfg.Envio.LimiteEmailMB),
		SemMovimento:         cfg.Envio.SemMovimento,
		IntervaloVerificacao: cfg.Servico.IntervaloVerificacao.String(),
		PastaDados:           cfg.Servico.PastaDados,
	}
}

// ParaConfig valida os campos do formulário, cifra a nova senha SMTP (se informada) e devolve *config.Config pronta para salvar.
func (f FormularioConfig) ParaConfig(cifrarSenha func(string) (string, error)) (*config.Config, error) {
	portaFB, err := parseInteiroCampo("Porta Firebird", f.FirebirdPorta)
	if err != nil {
		return nil, err
	}
	portaSMTP, err := parseInteiroCampo("Porta SMTP", f.SMTPPorta)
	if err != nil {
		return nil, err
	}
	janelaDias, err := parseInteiroCampo("Janela de contingência (dias)", f.JanelaDias)
	if err != nil {
		return nil, err
	}
	diaMes, err := parseInteiroCampo("Dia do mês para envio", f.DiaMesEnvio)
	if err != nil {
		return nil, err
	}
	limiteMB, err := parseInteiroCampo("Limite por e-mail (MB)", f.LimiteEmailMB)
	if err != nil {
		return nil, err
	}

	horChec, err := config.ParseHorario(f.HorarioChecagem)
	if err != nil {
		return nil, fmt.Errorf("Horário de checagem: %w", err)
	}
	horEnvio, err := config.ParseHorario(f.HorarioEnvio)
	if err != nil {
		return nil, fmt.Errorf("Horário de envio mensal: %w", err)
	}

	reenviarACada, err := time.ParseDuration(strings.TrimSpace(f.ReenviarAlertaACada))
	if err != nil {
		return nil, fmt.Errorf("Reenviar alerta a cada (%q) inválido (ex.: 24h, 6h): %w", f.ReenviarAlertaACada, err)
	}
	intervaloVerif, err := time.ParseDuration(strings.TrimSpace(f.IntervaloVerificacao))
	if err != nil {
		return nil, fmt.Errorf("Intervalo de verificação (%q) inválido (ex.: 30m, 1h): %w", f.IntervaloVerificacao, err)
	}

	senhaCifrada := strings.TrimSpace(f.SMTPSenhaCifradaAnt)
	if f.SMTPNovaSenha != "" {
		if cifrarSenha == nil {
			return nil, errors.New("função de cifragem DPAPI não configurada")
		}
		senhaCifrada, err = cifrarSenha(f.SMTPNovaSenha)
		if err != nil {
			return nil, fmt.Errorf("erro ao cifrar nova senha SMTP: %w", err)
		}
	}

	cfg := &config.Config{
		PDV: config.PDVConfig{
			Numero:      strings.TrimSpace(f.PDVNumero),
			RazaoSocial: strings.TrimSpace(f.PDVRazaoSocial),
			PastaXML:    strings.TrimSpace(f.PDVPastaXML),
		},
		Firebird: config.FirebirdConfig{
			Host:    strings.TrimSpace(f.FirebirdHost),
			Porta:   portaFB,
			Banco:   strings.TrimSpace(f.FirebirdBanco),
			Charset: strings.TrimSpace(f.FirebirdCharset),
		},
		SMTP: config.SMTPConfig{
			Host:         strings.TrimSpace(f.SMTPHost),
			Porta:        portaSMTP,
			TLS:          strings.ToLower(strings.TrimSpace(f.SMTPTLS)),
			Usuario:      strings.TrimSpace(f.SMTPUsuario),
			SenhaCifrada: senhaCifrada,
			Remetente:    strings.TrimSpace(f.SMTPRemetente),
		},
		Destinatarios: config.DestinatariosConfig{
			Contabilidade: quebrarListaEmails(f.DestContabilidade),
			LojaSuporte:   quebrarListaEmails(f.DestLojaSuporte),
		},
		Contingencia: config.ContingenciaConfig{
			HorarioChecagem: horChec,
			JanelaDias:      janelaDias,
		},
		AlertaContingencia: config.AlertaContingenciaConfig{
			ReenviarACada: reenviarACada,
		},
		Envio: config.EnvioConfig{
			DiaMes:        diaMes,
			Horario:       horEnvio,
			Assunto:       strings.TrimSpace(f.AssuntoEnvio),
			SufixoParte:   f.SufixoParte,
			LimiteEmailMB: limiteMB,
			SemMovimento:  strings.ToLower(strings.TrimSpace(f.SemMovimento)),
		},
		Servico: config.ServicoConfig{
			IntervaloVerificacao: intervaloVerif,
			PastaDados:           strings.TrimSpace(f.PastaDados),
		},
	}

	if err := cfg.Validar(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func parseInteiroCampo(nome, valor string) (int, error) {
	v, err := strconv.Atoi(strings.TrimSpace(valor))
	if err != nil {
		return 0, fmt.Errorf("%s inválido (%q): informe um número inteiro", nome, valor)
	}
	return v, nil
}

func quebrarListaEmails(raw string) []string {
	raw = strings.ReplaceAll(raw, ";", ",")
	partes := strings.Split(raw, ",")
	var out []string
	for _, p := range partes {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

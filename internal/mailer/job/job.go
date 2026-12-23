package job

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/mailer/email"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/mailer/xmls"
	"acw-agentes/internal/shared/config"
)

// ErroContingenciaPendente é retornado quando o envio de XMLs é bloqueado por cupons pendentes.
type ErroContingenciaPendente struct {
	Periodo scheduler.Periodo
	Cupons  []contingencia.Cupom
}

func (e *ErroContingenciaPendente) Error() string {
	return fmt.Sprintf(
		"envio do período %s bloqueado: existem %d cupom(ns) em contingência pendente(s) de transmissão",
		e.Periodo.MMAAAA(),
		len(e.Cupons),
	)
}

// ResultadoEnvio resume o desfecho de um envio mensal ou reenvio manual.
type ResultadoEnvio struct {
	Periodo             scheduler.Periodo
	TotalPartes         int
	TotalXMLs           int
	SemMovimento        bool
	AvisadoSemMovimento bool
	Manual              bool
}

// Deps reúne as dependências injetáveis do Runner.
type Deps struct {
	Config  *config.Config
	Clock   scheduler.Clock
	Checker contingencia.Checker
	Coletor xmls.Coletor
	Mailer  email.Mailer
	Store   *state.Store
	Logger  *slog.Logger
}

// Runner orquestra a execução das rotinas diária, mensal e de reenvio manual do CPEnviaXML.
type Runner struct {
	mu      sync.Mutex
	cfg     *config.Config
	clock   scheduler.Clock
	checker contingencia.Checker
	coletor xmls.Coletor
	mailer  email.Mailer
	store   *state.Store
	logger  *slog.Logger
}

// NovoRunner valida as dependências obrigatórias e cria um Runner.
func NovoRunner(deps Deps) (*Runner, error) {
	if deps.Config == nil {
		return nil, errors.New("configuração não informada para o Runner")
	}
	if deps.Checker == nil {
		return nil, errors.New("checker de contingência não informado para o Runner")
	}
	if deps.Coletor == nil {
		return nil, errors.New("coletor de XMLs não informado para o Runner")
	}
	if deps.Mailer == nil {
		return nil, errors.New("mailer não informado para o Runner")
	}
	if deps.Store == nil {
		return nil, errors.New("store de estado não informado para o Runner")
	}
	clk := deps.Clock
	if clk == nil {
		clk = scheduler.SistemaClock{}
	}
	logger := deps.Logger
	if logger == nil {
		logger = slog.Default()
	}

	return &Runner{
		cfg:     deps.Config,
		clock:   clk,
		checker: deps.Checker,
		coletor: deps.Coletor,
		mailer:  deps.Mailer,
		store:   deps.Store,
		logger:  logger,
	}, nil
}

// ExecutarCiclo roda as rotinas elegíveis no instante atual, registrando erros sem encerrar o serviço.
func (r *Runner) ExecutarCiclo(ctx context.Context) {
	if err := r.ExecutarDiaria(ctx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			r.logger.Info("rotina diária interrompida pelo cancelamento do contexto")
			return
		}
		r.logger.Error("falha na rotina diária de contingência; será tentada novamente no próximo ciclo", "erro", err)
	}

	if err := r.ExecutarMensal(ctx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			r.logger.Info("rotina mensal interrompida pelo cancelamento do contexto")
			return
		}
		r.logger.Error("falha na rotina mensal de envio de XMLs; será tentada novamente no próximo ciclo", "erro", err)
	}
}

// ExecutarDiaria verifica se a checagem diária de contingência deve rodar e, em caso positivo,
// consulta o banco, envia alerta se houver pendências e marca o dia como concluído no state.json.
func (r *Runner) ExecutarDiaria(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	est, err := r.store.Carregar()
	if err != nil {
		return fmt.Errorf("erro ao carregar estado na rotina diária: %w", err)
	}

	agora := r.clock.Now()
	if !scheduler.DeveExecutarDiaria(agora, r.cfg, est) {
		r.logger.Debug("checagem diária de contingência não elegível neste ciclo",
			"agora", agora.Format("2006-01-02 15:04:05"),
			"ultima_checagem", est.UltimaChecagemDiaria,
		)
		return nil
	}

	desde := scheduler.DataInicialDiaria(agora, r.cfg.Contingencia.JanelaDias)
	r.logger.Info("iniciando checagem diária de contingência",
		"pdv", r.cfg.PDV.Numero,
		"desde", desde.Format("2006-01-02"),
	)

	cupons, err := r.checker.Pendentes(ctx, desde)
	if err != nil {
		return fmt.Errorf("erro ao consultar contingências pendentes: %w", err)
	}

	if len(cupons) > 0 {
		msg, err := email.MontarAlertaContingencia(r.cfg, email.DadosAlertaContingencia{
			Cupons:              cupons,
			Desde:               desde,
			BloqueouEnvioMensal: false,
		})
		if err != nil {
			return fmt.Errorf("erro ao montar e-mail de alerta de contingência: %w", err)
		}

		if err := r.mailer.Enviar(ctx, msg); err != nil {
			return fmt.Errorf("erro ao enviar e-mail de alerta de contingência: %w", err)
		}

		est.RegistrarAlertaContingencia(agora)
		est.RegistrarEmailEnviado(state.RegistroEmail{
			EnviadoEm:     agora,
			Tipo:          state.TipoEmailAlertaContingencia,
			Destinatarios: msg.Para,
			Resumo:        fmt.Sprintf("%d cupom(ns) em contingência pendente(s)", len(cupons)),
		})
		r.logger.Warn("alerta de contingência pendente enviado",
			"quantidade_cupons", len(cupons),
			"destinatarios", len(msg.Para),
		)
	} else {
		r.logger.Info("checagem diária concluída sem cupons em contingência pendentes")
	}

	est.MarcarChecagemDiaria(agora)
	if err := r.store.Salvar(est); err != nil {
		return fmt.Errorf("erro ao salvar estado após checagem diária: %w", err)
	}

	return nil
}

// ExecutarMensal verifica se o envio do mês anterior é elegível e executa a coleta,
// validação de contingência, envio em partes (com retomada) e conclusão do período.
func (r *Runner) ExecutarMensal(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	est, err := r.store.Carregar()
	if err != nil {
		return fmt.Errorf("erro ao carregar estado na rotina mensal: %w", err)
	}

	agora := r.clock.Now()
	periodo, deveRodar := scheduler.DeveExecutarMensal(agora, r.cfg, est)
	if !deveRodar {
		r.logger.Debug("rotina mensal não elegível neste ciclo",
			"agora", agora.Format("2006-01-02 15:04:05"),
			"periodo_anterior", periodo.AAAAMM(),
		)
		return nil
	}

	r.logger.Info("iniciando rotina mensal de envio de XMLs",
		"pdv", r.cfg.PDV.Numero,
		"periodo", periodo.AAAAMM(),
	)

	_, err = r.executarEnvioPeriodo(ctx, est, periodo, false)
	if err == nil {
		return nil
	}

	var errCont *ErroContingenciaPendente
	if errors.As(err, &errCont) {
		return r.tratarBloqueioMensalPorContingencia(ctx, est, periodo, errCont.Cupons)
	}
	return err
}

// ReenviarUltimoPeriodo dispara o reenvio manual do mês anterior, respeitando a trava de contingência.
func (r *Runner) ReenviarUltimoPeriodo(ctx context.Context) (ResultadoEnvio, error) {
	periodo := scheduler.PeriodoAnterior(r.clock.Now())
	return r.ReenviarPeriodo(ctx, periodo)
}

// ReenviarPeriodo dispara o reenvio manual de um período específico (AAAAMM),
// ignorando a idempotência do state.json, mas mantendo o bloqueio por contingência pendente.
func (r *Runner) ReenviarPeriodo(ctx context.Context, periodo scheduler.Periodo) (ResultadoEnvio, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	est, err := r.store.Carregar()
	if err != nil {
		return ResultadoEnvio{}, fmt.Errorf("erro ao carregar estado no reenvio manual: %w", err)
	}

	r.logger.Info("iniciando reenvio manual de XMLs",
		"pdv", r.cfg.PDV.Numero,
		"periodo", periodo.AAAAMM(),
	)

	return r.executarEnvioPeriodo(ctx, est, periodo, true)
}

func (r *Runner) tratarBloqueioMensalPorContingencia(ctx context.Context, est *state.Estado, periodo scheduler.Periodo, cupons []contingencia.Cupom) error {
	agora := r.clock.Now()
	if !scheduler.PodeEnviarAlertaContingencia(agora, est, r.cfg.AlertaContingencia.ReenviarACada) {
		r.logger.Warn("envio mensal segue bloqueado por contingência pendente; alerta já enviado recentemente",
			"periodo", periodo.AAAAMM(),
			"quantidade_cupons", len(cupons),
		)
		return nil
	}

	desde := scheduler.DataInicialMensal(agora, r.cfg.Contingencia.JanelaDias, periodo)
	msg, err := email.MontarAlertaContingencia(r.cfg, email.DadosAlertaContingencia{
		Cupons:              cupons,
		Desde:               desde,
		BloqueouEnvioMensal: true,
		PeriodoBloqueado:    periodo.AAAAMM(),
	})
	if err != nil {
		return fmt.Errorf("erro ao montar alerta de bloqueio mensal: %w", err)
	}

	if err := r.mailer.Enviar(ctx, msg); err != nil {
		return fmt.Errorf("erro ao enviar alerta de bloqueio mensal: %w", err)
	}

	est.RegistrarAlertaContingencia(agora)
	est.RegistrarEmailEnviado(state.RegistroEmail{
		EnviadoEm:     agora,
		Tipo:          state.TipoEmailAlertaContingencia,
		Periodo:       periodo.AAAAMM(),
		Destinatarios: msg.Para,
		Resumo:        fmt.Sprintf("Envio %s bloqueado: %d cupom(ns) pendente(s)", periodo.MMAAAA(), len(cupons)),
	})
	if err := r.store.Salvar(est); err != nil {
		return fmt.Errorf("erro ao salvar estado após alerta de bloqueio mensal: %w", err)
	}

	r.logger.Warn("envio mensal bloqueado por contingência pendente; alerta enviado",
		"periodo", periodo.AAAAMM(),
		"quantidade_cupons", len(cupons),
	)
	return nil
}

func (r *Runner) executarEnvioPeriodo(ctx context.Context, est *state.Estado, periodo scheduler.Periodo, manual bool) (ResultadoEnvio, error) {
	agora := r.clock.Now()
	desde := scheduler.DataInicialMensal(agora, r.cfg.Contingencia.JanelaDias, periodo)

	cupons, err := r.checker.Pendentes(ctx, desde)
	if err != nil {
		return ResultadoEnvio{}, fmt.Errorf("erro ao verificar contingências antes do envio de %s: %w", periodo.MMAAAA(), err)
	}
	if len(cupons) > 0 {
		return ResultadoEnvio{}, &ErroContingenciaPendente{
			Periodo: periodo,
			Cupons:  cupons,
		}
	}

	chavePeriodo := periodo.AAAAMM()
	pastaDestino := filepath.Join(r.cfg.Servico.PastaDados, "envios", chavePeriodo)

	var partes []xmls.Parte
	var totalXMLs int
	retomado := false

	if parcial, existe := est.EnviosEmAndamento[chavePeriodo]; existe {
		if pRetomadas, totalRetomado, ok := tentarRetomarPartes(parcial); ok {
			partes = pRetomadas
			totalXMLs = totalRetomado
			pastaDestino = parcial.PastaPartes
			retomado = true
			r.logger.Info("retomando envio parcial de XMLs sem regerar arquivos .zip",
				"periodo", chavePeriodo,
				"partes_ja_enviadas", len(parcial.PartesEnviadas),
				"total_partes", parcial.TotalPartes,
			)
		}
	}

	if !retomado {
		_ = os.RemoveAll(pastaDestino)
		geradas, err := r.coletor.GerarPartes(ctx, periodo, pastaDestino)
		if err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao gerar partes .zip de %s: %w", periodo.MMAAAA(), err)
		}
		if len(geradas) == 0 {
			return r.tratarSemMovimento(ctx, est, periodo, manual)
		}

		partes = geradas
		partesMeta := make([]state.ParteParcial, 0, len(partes))
		for _, p := range partes {
			totalXMLs += p.QtdXMLs
			partesMeta = append(partesMeta, state.ParteParcial{
				Numero:      p.Numero,
				NomeArquivo: p.NomeArquivo,
				QtdXMLs:     p.QtdXMLs,
			})
		}

		est.IniciarEnvioParcial(chavePeriodo, len(partes), totalXMLs, pastaDestino, partesMeta, r.clock.Now())
		if err := r.store.Salvar(est); err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao registrar início do envio parcial de %s: %w", periodo.MMAAAA(), err)
		}
	}

	tipoEmail := state.TipoEmailEnvioMensal
	if manual {
		tipoEmail = state.TipoEmailReenvioManual
	}

	totalPartes := len(partes)
	for _, p := range partes {
		if est.ParteJaEnviada(chavePeriodo, p.Numero) {
			r.logger.Info("parte já enviada anteriormente; pulando na retomada",
				"periodo", chavePeriodo,
				"parte", p.Numero,
				"total_partes", totalPartes,
			)
			continue
		}

		msg, err := email.MontarEnvioMensal(r.cfg, email.DadosEnvioMensal{
			Periodo:        chavePeriodo,
			TotalXMLs:      totalXMLs,
			XMLsNestaParte: p.QtdXMLs,
			Parte:          p.Numero,
			TotalPartes:    totalPartes,
			Anexo: email.Anexo{
				Caminho:     p.Caminho,
				NomeArquivo: p.NomeArquivo,
			},
		})
		if err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao montar e-mail da parte %d/%d de %s: %w", p.Numero, totalPartes, periodo.MMAAAA(), err)
		}

		if err := r.mailer.Enviar(ctx, msg); err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao enviar parte %d/%d de %s: %w", p.Numero, totalPartes, periodo.MMAAAA(), err)
		}

		instante := r.clock.Now()
		est.MarcarParteEnviada(chavePeriodo, p.Numero, totalPartes, totalXMLs, pastaDestino, instante)
		est.RegistrarEmailEnviado(state.RegistroEmail{
			EnviadoEm:     instante,
			Tipo:          tipoEmail,
			Periodo:       chavePeriodo,
			Destinatarios: msg.Para,
			Resumo:        fmt.Sprintf("Parte %d de %d (%d XMLs)", p.Numero, totalPartes, p.QtdXMLs),
		})
		if err := r.store.Salvar(est); err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao persistir progresso após envio da parte %d/%d: %w", p.Numero, totalPartes, err)
		}

		r.logger.Info("parte de XMLs enviada com sucesso",
			"periodo", chavePeriodo,
			"parte", p.Numero,
			"total_partes", totalPartes,
			"xmls_parte", p.QtdXMLs,
			"manual", manual,
		)
	}

	est.ConcluirPeriodo(chavePeriodo, totalPartes, totalXMLs, false, manual, r.clock.Now())
	if err := r.store.Salvar(est); err != nil {
		return ResultadoEnvio{}, fmt.Errorf("erro ao concluir período %s no estado: %w", periodo.MMAAAA(), err)
	}

	if err := os.RemoveAll(pastaDestino); err != nil {
		r.logger.Warn("envio concluído, mas houve falha ao remover pasta temporária de partes",
			"pasta", pastaDestino,
			"erro", err,
		)
	}

	r.logger.Info("envio de XMLs concluído com sucesso",
		"periodo", chavePeriodo,
		"total_partes", totalPartes,
		"total_xmls", totalXMLs,
		"manual", manual,
	)

	return ResultadoEnvio{
		Periodo:     periodo,
		TotalPartes: totalPartes,
		TotalXMLs:   totalXMLs,
		Manual:      manual,
	}, nil
}

func (r *Runner) tratarSemMovimento(ctx context.Context, est *state.Estado, periodo scheduler.Periodo, manual bool) (ResultadoEnvio, error) {
	chavePeriodo := periodo.AAAAMM()
	agora := r.clock.Now()
	avisado := false

	if r.cfg.Envio.SemMovimento == config.SemMovimentoAvisar {
		msg, err := email.MontarSemMovimento(r.cfg, email.DadosSemMovimento{Periodo: chavePeriodo})
		if err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao montar e-mail de sem movimento para %s: %w", periodo.MMAAAA(), err)
		}
		if err := r.mailer.Enviar(ctx, msg); err != nil {
			return ResultadoEnvio{}, fmt.Errorf("erro ao enviar e-mail de sem movimento para %s: %w", periodo.MMAAAA(), err)
		}
		est.RegistrarEmailEnviado(state.RegistroEmail{
			EnviadoEm:     agora,
			Tipo:          state.TipoEmailSemMovimento,
			Periodo:       chavePeriodo,
			Destinatarios: msg.Para,
			Resumo:        fmt.Sprintf("Sem movimento em %s", periodo.MMAAAA()),
		})
		avisado = true
		r.logger.Info("aviso de período sem movimento enviado à contabilidade", "periodo", chavePeriodo, "manual", manual)
	} else {
		r.logger.Info("período sem movimento ignorado conforme configuração", "periodo", chavePeriodo, "manual", manual)
	}

	est.ConcluirPeriodo(chavePeriodo, 0, 0, true, manual, agora)
	if err := r.store.Salvar(est); err != nil {
		return ResultadoEnvio{}, fmt.Errorf("erro ao concluir período sem movimento %s: %w", periodo.MMAAAA(), err)
	}

	return ResultadoEnvio{
		Periodo:             periodo,
		SemMovimento:        true,
		AvisadoSemMovimento: avisado,
		Manual:              manual,
	}, nil
}

func tentarRetomarPartes(parcial state.EnvioParcial) ([]xmls.Parte, int, bool) {
	if parcial.TotalPartes <= 0 || parcial.PastaPartes == "" || len(parcial.Partes) != parcial.TotalPartes {
		return nil, 0, false
	}

	partes := make([]xmls.Parte, 0, parcial.TotalPartes)
	for _, meta := range parcial.Partes {
		caminho := filepath.Join(parcial.PastaPartes, meta.NomeArquivo)
		info, err := os.Stat(caminho)
		if err != nil || info.IsDir() {
			return nil, 0, false
		}
		partes = append(partes, xmls.Parte{
			Numero:       meta.Numero,
			TotalPartes:  parcial.TotalPartes,
			Caminho:      caminho,
			NomeArquivo:  meta.NomeArquivo,
			QtdXMLs:      meta.QtdXMLs,
			TamanhoBytes: info.Size(),
		})
	}
	return partes, parcial.TotalXMLs, true
}

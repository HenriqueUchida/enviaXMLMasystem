package job

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/mailer/email"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/mailer/xmls"
	"acw-agentes/internal/shared/config"
)

func cfgJobTeste(pastaDados string) *config.Config {
	return &config.Config{
		PDV: config.PDVConfig{
			Numero:      "01",
			RazaoSocial: "Loja Exemplo Ltda",
		},
		Destinatarios: config.DestinatariosConfig{
			Contabilidade: []string{"contador@escritorio.com.br"},
			LojaSuporte:   []string{"gerente@loja.com.br", "suporte@empresa.com.br"},
		},
		Contingencia: config.ContingenciaConfig{
			HorarioChecagem: config.Horario{Hora: 7, Minuto: 0, Definido: true},
			JanelaDias:      30,
		},
		AlertaContingencia: config.AlertaContingenciaConfig{
			ReenviarACada: 24 * time.Hour,
		},
		Envio: config.EnvioConfig{
			DiaMes:        1,
			Horario:       config.Horario{Hora: 8, Minuto: 0, Definido: true},
			Assunto:       "XMLs NFC-e",
			SufixoParte:   " (parte {n} de {total})",
			LimiteEmailMB: 20,
			SemMovimento:  config.SemMovimentoAvisar,
		},
		Servico: config.ServicoConfig{
			IntervaloVerificacao: 30 * time.Minute,
			PastaDados:           pastaDados,
		},
	}
}

func loggerDescartado() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// coletorFakeComArquivos cria arquivos .zip reais na pasta destino para validar retomada e limpeza em disco.
type coletorFakeComArquivos struct {
	qtdPartes    int
	xmlsPorParte int
	chamadas     int
	err          error
}

func (c *coletorFakeComArquivos) GerarPartes(ctx context.Context, periodo scheduler.Periodo, destino string) ([]xmls.Parte, error) {
	c.chamadas++
	if c.err != nil {
		return nil, c.err
	}
	if c.qtdPartes == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(destino, 0o755); err != nil {
		return nil, err
	}
	partes := make([]xmls.Parte, 0, c.qtdPartes)
	for i := 1; i <= c.qtdPartes; i++ {
		nome := xmls.NomeArquivoParte("01", periodo.AAAAMM(), i, c.qtdPartes)
		caminho := filepath.Join(destino, nome)
		dados := []byte(fmt.Sprintf("zip-fake-parte-%d", i))
		if err := os.WriteFile(caminho, dados, 0o600); err != nil {
			return nil, err
		}
		partes = append(partes, xmls.Parte{
			Numero:       i,
			TotalPartes:  c.qtdPartes,
			Caminho:      caminho,
			NomeArquivo:  nome,
			QtdXMLs:      c.xmlsPorParte,
			TamanhoBytes: int64(len(dados)),
		})
	}
	return partes, nil
}

func TestExecutarDiariaAntesDoHorarioNaoConsultaBanco(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	clk := &scheduler.FakeClock{Atual: time.Date(2026, 12, 10, 6, 30, 0, 0, loc)}
	checker := &contingencia.FakeChecker{}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: &xmls.FakeColetor{},
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	if err := runner.ExecutarDiaria(context.Background()); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(checker.Chamadas) != 0 {
		t.Errorf("não deveria consultar banco antes do horário; chamadas=%d", len(checker.Chamadas))
	}
	if len(mailer.Enviadas) != 0 {
		t.Errorf("não deveria enviar e-mail antes do horário")
	}
}

func TestExecutarDiariaSemPendenciasMarcaDiaESemEmail(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	agora := time.Date(2026, 12, 10, 7, 15, 0, 0, loc)
	clk := &scheduler.FakeClock{Atual: agora}
	checker := &contingencia.FakeChecker{}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: &xmls.FakeColetor{},
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	if err := runner.ExecutarDiaria(context.Background()); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(checker.Chamadas) != 1 {
		t.Fatalf("esperava 1 consulta, obteve %d", len(checker.Chamadas))
	}
	esperadoDesde := time.Date(2026, 11, 10, 0, 0, 0, 0, loc)
	if !checker.Chamadas[0].Equal(esperadoDesde) {
		t.Errorf("data inicial = %v, esperado %v", checker.Chamadas[0], esperadoDesde)
	}
	if len(mailer.Enviadas) != 0 {
		t.Errorf("não deveria enviar e-mail sem pendências")
	}

	est, err := store.Carregar()
	if err != nil {
		t.Fatalf("erro ao carregar estado: %v", err)
	}
	if !est.ChecagemDiariaFeitaEm(agora) {
		t.Error("dia deveria estar marcado como checado no state.json")
	}

	// Segunda chamada no mesmo dia não deve consultar novamente.
	clk.Atual = agora.Add(2 * time.Hour)
	if err := runner.ExecutarDiaria(context.Background()); err != nil {
		t.Fatalf("erro na segunda chamada: %v", err)
	}
	if len(checker.Chamadas) != 1 {
		t.Errorf("não deveria consultar novamente no mesmo dia; chamadas=%d", len(checker.Chamadas))
	}
}

func TestExecutarDiariaComPendenciasEnviaAlertaERegistraEstado(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	agora := time.Date(2026, 12, 10, 7, 5, 0, 0, loc)
	clk := &scheduler.FakeClock{Atual: agora}
	checker := &contingencia.FakeChecker{
		Cupons: []contingencia.Cupom{
			{Numero: "501", Data: time.Date(2026, 12, 9, 19, 0, 0, 0, loc), Valor: 89.90},
			{Numero: "502", Data: time.Date(2026, 12, 9, 20, 15, 0, 0, loc), Valor: 15.00},
		},
	}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: &xmls.FakeColetor{},
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	if err := runner.ExecutarDiaria(context.Background()); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if len(mailer.Enviadas) != 1 {
		t.Fatalf("esperava 1 alerta enviado, obteve %d", len(mailer.Enviadas))
	}
	msg := mailer.Enviadas[0]
	if !strings.Contains(msg.Assunto, "[ALERTA] Contingência pendente - PDV 01") {
		t.Errorf("assunto inesperado: %q", msg.Assunto)
	}
	if !strings.Contains(msg.CorpoHTML, "501") || !strings.Contains(msg.CorpoHTML, "R$ 89,90") {
		t.Errorf("corpo não contém dados esperados dos cupons")
	}

	est, err := store.Carregar()
	if err != nil {
		t.Fatalf("erro ao ler estado: %v", err)
	}
	if !est.ChecagemDiariaFeitaEm(agora) {
		t.Error("dia deveria estar marcado como checado")
	}
	if est.UltimoAlertaContingencia == nil || !est.UltimoAlertaContingencia.Equal(agora) {
		t.Errorf("UltimoAlertaContingencia inesperado: %v", est.UltimoAlertaContingencia)
	}
	if est.UltimoEmail == nil || est.UltimoEmail.Tipo != state.TipoEmailAlertaContingencia {
		t.Errorf("UltimoEmail inesperado: %+v", est.UltimoEmail)
	}
}

func TestExecutarDiariaFalhaNaoMarcaDiaEPermiteRetentativa(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	agora := time.Date(2026, 12, 10, 7, 5, 0, 0, loc)
	clk := &scheduler.FakeClock{Atual: agora}
	checker := &contingencia.FakeChecker{
		Err: errors.New("firebird offline"),
	}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))
	// Marca período anterior como já enviado para isolar o teste da rotina diária.
	estInit := state.NovoEstado()
	estInit.ConcluirPeriodo("202611", 1, 10, false, false, agora.AddDate(0, 0, -9))
	_ = store.Salvar(estInit)

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: &xmls.FakeColetor{},
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	runner.ExecutarCiclo(context.Background())
	est, _ := store.Carregar()
	if est.ChecagemDiariaFeitaEm(agora) {
		t.Fatal("não deveria marcar o dia após falha no banco")
	}

	checker.Err = nil
	checker.Cupons = []contingencia.Cupom{{Numero: "700", Data: agora, Valor: 10}}
	mailer.Err = errors.New("smtp fora do ar")
	clk.Atual = agora.Add(30 * time.Minute)

	runner.ExecutarCiclo(context.Background())
	est, _ = store.Carregar()
	if est.ChecagemDiariaFeitaEm(clk.Atual) {
		t.Fatal("não deveria marcar o dia após falha no envio do alerta")
	}

	mailer.Err = nil
	clk.Atual = agora.Add(60 * time.Minute)
	runner.ExecutarCiclo(context.Background())

	est, _ = store.Carregar()
	if !est.ChecagemDiariaFeitaEm(clk.Atual) {
		t.Fatal("deveria marcar o dia após envio bem-sucedido na retentativa")
	}
	if len(mailer.Enviadas) != 1 {
		t.Fatalf("esperava exatamente 1 alerta enviado, obteve %d", len(mailer.Enviadas))
	}
}

func TestExecutarMensalBloqueioPorContingenciaEReenvioEspacado(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	agora := time.Date(2026, 12, 1, 8, 5, 0, 0, loc)
	clk := &scheduler.FakeClock{Atual: agora}
	checker := &contingencia.FakeChecker{
		Cupons: []contingencia.Cupom{
			{Numero: "901", Data: time.Date(2026, 11, 29, 12, 0, 0, 0, loc), Valor: 33.40},
		},
	}
	coletor := &coletorFakeComArquivos{qtdPartes: 2, xmlsPorParte: 50}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: coletor,
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	// 1ª tentativa: bloqueada -> envia 1 alerta informando bloqueio mensal, sem chamar coletor.
	if err := runner.ExecutarMensal(context.Background()); err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if coletor.chamadas != 0 {
		t.Fatalf("coletor não deveria ser chamado com contingência pendente; chamadas=%d", coletor.chamadas)
	}
	if len(mailer.Enviadas) != 1 {
		t.Fatalf("esperava 1 alerta enviado, obteve %d", len(mailer.Enviadas))
	}
	if !strings.Contains(mailer.Enviadas[0].CorpoHTML, "Envio mensal bloqueado") || !strings.Contains(mailer.Enviadas[0].CorpoHTML, "11/2026") {
		t.Errorf("alerta deveria mencionar bloqueio do envio mensal de 11/2026")
	}

	// 2ª tentativa 2 horas depois: ainda bloqueada, NÃO reenvia alerta (reenviar_a_cada = 24h).
	clk.Atual = agora.Add(2 * time.Hour)
	if err := runner.ExecutarMensal(context.Background()); err != nil {
		t.Fatalf("erro inesperado na 2ª tentativa: %v", err)
	}
	if len(mailer.Enviadas) != 1 {
		t.Fatalf("não deveria reenviar alerta antes de 24h; total=%d", len(mailer.Enviadas))
	}

	// 3ª tentativa 24 horas depois: reenvia o alerta.
	clk.Atual = agora.Add(24 * time.Hour)
	if err := runner.ExecutarMensal(context.Background()); err != nil {
		t.Fatalf("erro inesperado na 3ª tentativa: %v", err)
	}
	if len(mailer.Enviadas) != 2 {
		t.Fatalf("deveria reenviar alerta após 24h; total=%d", len(mailer.Enviadas))
	}
}

func TestExecutarMensalEnvioEmPartesRetomadaELimpeza(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	// Simula recuperação no dia 05 (máquina estava desligada no dia 01).
	agora := time.Date(2026, 12, 5, 9, 0, 0, 0, loc)
	clk := &scheduler.FakeClock{Atual: agora}
	checker := &contingencia.FakeChecker{}
	coletor := &coletorFakeComArquivos{qtdPartes: 3, xmlsPorParte: 40}

	falharNaParte2 := true
	mailer := &email.FakeMailer{
		OnEnviar: func(msg email.Mensagem) error {
			if falharNaParte2 && strings.Contains(msg.Assunto, "(parte 2 de 3)") {
				return errors.New("falha temporária SMTP na parte 2")
			}
			return nil
		},
	}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   clk,
		Checker: checker,
		Coletor: coletor,
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	// Rodada 1: gera 3 partes, envia parte 1, falha na parte 2.
	if err := runner.ExecutarMensal(context.Background()); err == nil {
		t.Fatal("esperava erro simulado na parte 2")
	}
	if coletor.chamadas != 1 {
		t.Fatalf("esperava 1 chamada ao coletor, obteve %d", coletor.chamadas)
	}
	if len(mailer.Enviadas) != 1 || !strings.Contains(mailer.Enviadas[0].Assunto, "(parte 1 de 3)") {
		t.Fatalf("apenas parte 1 deveria ter sido enviada: %+v", mailer.Enviadas)
	}

	pastaEnvio := filepath.Join(dir, "envios", "202611")
	if _, err := os.Stat(pastaEnvio); err != nil {
		t.Fatalf("pasta de envio deveria permanecer intacta para retomada: %v", err)
	}

	// Rodada 2: retoma a partir da parte 2 sem chamar coletor novamente e sem reenviar parte 1.
	falharNaParte2 = false
	clk.Atual = agora.Add(30 * time.Minute)
	if err := runner.ExecutarMensal(context.Background()); err != nil {
		t.Fatalf("erro inesperado na retomada: %v", err)
	}
	if coletor.chamadas != 1 {
		t.Fatalf("coletor NÃO deveria ser chamado novamente na retomada; chamadas=%d", coletor.chamadas)
	}
	if len(mailer.Enviadas) != 3 {
		t.Fatalf("esperava exatamente 3 envios no total (1 + 2 + 3), obteve %d", len(mailer.Enviadas))
	}
	if !strings.Contains(mailer.Enviadas[1].Assunto, "(parte 2 de 3)") || !strings.Contains(mailer.Enviadas[2].Assunto, "(parte 3 de 3)") {
		t.Errorf("ordem/assuntos na retomada inesperados: %q, %q", mailer.Enviadas[1].Assunto, mailer.Enviadas[2].Assunto)
	}

	// Pasta temporária deve ter sido apagada e período concluído.
	if _, err := os.Stat(pastaEnvio); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("pasta %s deveria ter sido removida após conclusão", pastaEnvio)
	}

	est, err := store.Carregar()
	if err != nil {
		t.Fatalf("erro ao ler estado final: %v", err)
	}
	if !est.PeriodoJaEnviado("202611") {
		t.Error("período 202611 deveria constar como concluído")
	}
	if len(est.EnviosEmAndamento) != 0 {
		t.Errorf("EnviosEmAndamento deveria estar vazio: %+v", est.EnviosEmAndamento)
	}
	if est.UltimoEmail == nil || est.UltimoEmail.Tipo != state.TipoEmailEnvioMensal {
		t.Errorf("UltimoEmail inesperado: %+v", est.UltimoEmail)
	}

	// Rodada 3: idempotência — período já enviado nunca é reenviado automaticamente.
	clk.Atual = agora.Add(60 * time.Minute)
	if err := runner.ExecutarMensal(context.Background()); err != nil {
		t.Fatalf("erro inesperado na rodada idempotente: %v", err)
	}
	if len(mailer.Enviadas) != 3 {
		t.Fatalf("período concluído não deveria ser reenviado automaticamente; total=%d", len(mailer.Enviadas))
	}
}

func TestExecutarMensalSemMovimento(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	agora := time.Date(2026, 12, 1, 8, 5, 0, 0, loc)

	t.Run("avisar envia email sem movimento", func(t *testing.T) {
		dir := t.TempDir()
		cfg := cfgJobTeste(dir)
		cfg.Envio.SemMovimento = config.SemMovimentoAvisar

		mailer := &email.FakeMailer{}
		store := state.NovoStore(state.CaminhoPadrao(dir))
		runner, _ := NovoRunner(Deps{
			Config:  cfg,
			Clock:   &scheduler.FakeClock{Atual: agora},
			Checker: &contingencia.FakeChecker{},
			Coletor: &coletorFakeComArquivos{qtdPartes: 0},
			Mailer:  mailer,
			Store:   store,
			Logger:  loggerDescartado(),
		})

		if err := runner.ExecutarMensal(context.Background()); err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if len(mailer.Enviadas) != 1 || !strings.Contains(mailer.Enviadas[0].Assunto, "Sem movimento") {
			t.Fatalf("esperava 1 e-mail de sem movimento, obteve %+v", mailer.Enviadas)
		}
		est, _ := store.Carregar()
		if !est.PeriodoJaEnviado("202611") || !est.PeriodosEnviados["202611"].SemMovimento {
			t.Errorf("período sem movimento não marcado corretamente: %+v", est.PeriodosEnviados)
		}
	})

	t.Run("ignorar conclui sem enviar email", func(t *testing.T) {
		dir := t.TempDir()
		cfg := cfgJobTeste(dir)
		cfg.Envio.SemMovimento = config.SemMovimentoIgnorar

		mailer := &email.FakeMailer{}
		store := state.NovoStore(state.CaminhoPadrao(dir))
		runner, _ := NovoRunner(Deps{
			Config:  cfg,
			Clock:   &scheduler.FakeClock{Atual: agora},
			Checker: &contingencia.FakeChecker{},
			Coletor: &coletorFakeComArquivos{qtdPartes: 0},
			Mailer:  mailer,
			Store:   store,
			Logger:  loggerDescartado(),
		})

		if err := runner.ExecutarMensal(context.Background()); err != nil {
			t.Fatalf("erro inesperado: %v", err)
		}
		if len(mailer.Enviadas) != 0 {
			t.Fatalf("não deveria enviar e-mail quando sem_movimento=ignorar; enviadas=%d", len(mailer.Enviadas))
		}
		est, _ := store.Carregar()
		if !est.PeriodoJaEnviado("202611") {
			t.Error("período deveria ser marcado como concluído mesmo quando ignorado")
		}
	})
}

func TestReenvioManualUltimoPeriodoEEspecificoComTravaContingencia(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	dir := t.TempDir()
	agora := time.Date(2026, 12, 15, 10, 0, 0, 0, loc)

	checker := &contingencia.FakeChecker{}
	coletor := &coletorFakeComArquivos{qtdPartes: 1, xmlsPorParte: 25}
	mailer := &email.FakeMailer{}
	store := state.NovoStore(state.CaminhoPadrao(dir))

	// Simula que 202611 já havia sido enviado automaticamente.
	estInicial := state.NovoEstado()
	estInicial.ConcluirPeriodo("202611", 1, 25, false, false, agora.AddDate(0, 0, -14))
	_ = store.Salvar(estInicial)

	runner, err := NovoRunner(Deps{
		Config:  cfgJobTeste(dir),
		Clock:   &scheduler.FakeClock{Atual: agora},
		Checker: checker,
		Coletor: coletor,
		Mailer:  mailer,
		Store:   store,
		Logger:  loggerDescartado(),
	})
	if err != nil {
		t.Fatalf("erro ao criar runner: %v", err)
	}

	// Reenvio manual do último período (mesmo já enviado) deve funcionar quando não há contingência.
	res, err := runner.ReenviarUltimoPeriodo(context.Background())
	if err != nil {
		t.Fatalf("erro no reenvio manual do último período: %v", err)
	}
	if res.Periodo.AAAAMM() != "202611" || !res.Manual || res.TotalPartes != 1 || res.TotalXMLs != 25 {
		t.Errorf("resultado inesperado: %+v", res)
	}
	if len(mailer.Enviadas) != 1 || mailer.Enviadas[0].Assunto != "XMLs NFC-e - 11/2026" {
		t.Errorf("envio manual inesperado: %+v", mailer.Enviadas)
	}

	est, _ := store.Carregar()
	if est.UltimoEmail == nil || est.UltimoEmail.Tipo != state.TipoEmailReenvioManual {
		t.Errorf("UltimoEmail deveria registrar reenvio_manual: %+v", est.UltimoEmail)
	}

	// Com contingência pendente, reenvio manual de período específico deve bloquear com ErroContingenciaPendente.
	checker.Cupons = []contingencia.Cupom{{Numero: "888", Data: agora.AddDate(0, 0, -2), Valor: 19.90}}
	_, err = runner.ReenviarPeriodo(context.Background(), scheduler.Periodo{Ano: 2026, Mes: time.October})
	var errCont *ErroContingenciaPendente
	if !errors.As(err, &errCont) {
		t.Fatalf("esperava *ErroContingenciaPendente, obteve: %v", err)
	}
	if len(errCont.Cupons) != 1 || errCont.Periodo.AAAAMM() != "202610" {
		t.Errorf("detalhes de ErroContingenciaPendente inesperados: %+v", errCont)
	}
	if len(mailer.Enviadas) != 1 {
		t.Errorf("nenhum novo e-mail deveria ser enviado quando bloqueado por contingência")
	}
}

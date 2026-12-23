package scheduler

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/shared/config"
)

func cfgSchedulerTeste() *config.Config {
	return &config.Config{
		Contingencia: config.ContingenciaConfig{
			HorarioChecagem: config.Horario{Hora: 7, Minuto: 0, Definido: true},
			JanelaDias:      30,
		},
		AlertaContingencia: config.AlertaContingenciaConfig{
			ReenviarACada: 24 * time.Hour,
		},
		Envio: config.EnvioConfig{
			DiaMes:  1,
			Horario: config.Horario{Hora: 8, Minuto: 0, Definido: true},
		},
	}
}

func TestDeveExecutarDiaria(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	cfg := cfgSchedulerTeste()

	estadoJaFeitoHoje := state.NovoEstado()
	estadoJaFeitoHoje.MarcarChecagemDiaria(time.Date(2026, 12, 10, 7, 15, 0, 0, loc))

	estadoFeitoOntem := state.NovoEstado()
	estadoFeitoOntem.MarcarChecagemDiaria(time.Date(2026, 12, 9, 7, 15, 0, 0, loc))

	casos := []struct {
		nome     string
		agora    time.Time
		est      *state.Estado
		esperado bool
	}{
		{
			nome:     "antes do horario configurado",
			agora:    time.Date(2026, 12, 10, 6, 59, 59, 0, loc),
			est:      state.NovoEstado(),
			esperado: false,
		},
		{
			nome:     "no horario exato",
			agora:    time.Date(2026, 12, 10, 7, 0, 0, 0, loc),
			est:      state.NovoEstado(),
			esperado: true,
		},
		{
			nome:     "depois do horario sem execucao previa",
			agora:    time.Date(2026, 12, 10, 14, 30, 0, 0, loc),
			est:      state.NovoEstado(),
			esperado: true,
		},
		{
			nome:     "ja executada hoje",
			agora:    time.Date(2026, 12, 10, 14, 30, 0, 0, loc),
			est:      estadoJaFeitoHoje,
			esperado: false,
		},
		{
			nome:     "executada ontem roda novamente hoje",
			agora:    time.Date(2026, 12, 10, 7, 5, 0, 0, loc),
			est:      estadoFeitoOntem,
			esperado: true,
		},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			if got := DeveExecutarDiaria(tc.agora, cfg, tc.est); got != tc.esperado {
				t.Errorf("DeveExecutarDiaria(%v) = %t, esperado %t", tc.agora, got, tc.esperado)
			}
		})
	}
}

func TestPeriodoAnteriorEDeveExecutarMensal(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	cfg := cfgSchedulerTeste()

	estadoEnviadoNov := state.NovoEstado()
	estadoEnviadoNov.ConcluirPeriodo("202611", 1, 100, false, false, time.Date(2026, 12, 1, 8, 5, 0, 0, loc))

	casos := []struct {
		nome            string
		agora           time.Time
		est             *state.Estado
		periodoEsperado string
		deveRodar       bool
	}{
		{
			nome:            "virada de ano 01/01 antes do horario",
			agora:           time.Date(2027, 1, 1, 7, 59, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202612",
			deveRodar:       false,
		},
		{
			nome:            "virada de ano 01/01 no horario exato",
			agora:           time.Date(2027, 1, 1, 8, 0, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202612",
			deveRodar:       true,
		},
		{
			nome:            "mes anterior fevereiro nao bissexto (28 dias) em 31/03",
			agora:           time.Date(2026, 3, 31, 9, 0, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202602",
			deveRodar:       true,
		},
		{
			nome:            "mes anterior fevereiro bissexto (29 dias) em 01/03",
			agora:           time.Date(2028, 3, 1, 8, 0, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202802",
			deveRodar:       true,
		},
		{
			nome:            "mes anterior 30 dias (abril) em 01/05",
			agora:           time.Date(2026, 5, 1, 8, 30, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202604",
			deveRodar:       true,
		},
		{
			nome:            "mes anterior 31 dias (julho) em 01/08",
			agora:           time.Date(2026, 8, 1, 8, 0, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202607",
			deveRodar:       true,
		},
		{
			nome:            "maquina desligada no dia 01 e ligada no dia 05 as 06h",
			agora:           time.Date(2026, 12, 5, 6, 0, 0, 0, loc),
			est:             state.NovoEstado(),
			periodoEsperado: "202611",
			deveRodar:       true,
		},
		{
			nome:            "periodo ja enviado nao reenvia automaticamente",
			agora:           time.Date(2026, 12, 5, 10, 0, 0, 0, loc),
			est:             estadoEnviadoNov,
			periodoEsperado: "202611",
			deveRodar:       false,
		},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			periodo, rodar := DeveExecutarMensal(tc.agora, cfg, tc.est)
			if periodo.AAAAMM() != tc.periodoEsperado {
				t.Errorf("período = %q, esperado %q", periodo.AAAAMM(), tc.periodoEsperado)
			}
			if rodar != tc.deveRodar {
				t.Errorf("deveRodar = %t, esperado %t", rodar, tc.deveRodar)
			}
		})
	}
}

func TestDataInicialMensalEDiaria(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)

	casos := []struct {
		nome       string
		agora      time.Time
		janelaDias int
		periodo    Periodo
		esperado   time.Time
	}{
		{
			nome:       "mes anterior com 31 dias e janela de 30 dias cobre desde dia 1",
			agora:      time.Date(2026, 8, 1, 8, 0, 0, 0, loc),
			janelaDias: 30,
			periodo:    Periodo{Ano: 2026, Mes: time.July},
			esperado:   time.Date(2026, 7, 1, 0, 0, 0, 0, loc),
		},
		{
			nome:       "mes anterior fevereiro 28 dias e janela de 30 dias usa janela mais antiga",
			agora:      time.Date(2026, 3, 1, 8, 0, 0, 0, loc),
			janelaDias: 30,
			periodo:    Periodo{Ano: 2026, Mes: time.February},
			esperado:   time.Date(2026, 1, 30, 0, 0, 0, 0, loc),
		},
		{
			nome:       "mes anterior fevereiro bissexto 29 dias e janela 30 dias",
			agora:      time.Date(2028, 3, 1, 8, 0, 0, 0, loc),
			janelaDias: 30,
			periodo:    Periodo{Ano: 2028, Mes: time.February},
			esperado:   time.Date(2028, 1, 31, 0, 0, 0, 0, loc),
		},
		{
			nome:       "recuperacao no dia 10 ainda cobre desde dia 1 do mes anterior",
			agora:      time.Date(2026, 12, 10, 11, 0, 0, 0, loc),
			janelaDias: 30,
			periodo:    Periodo{Ano: 2026, Mes: time.November},
			esperado:   time.Date(2026, 11, 1, 0, 0, 0, 0, loc),
		},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			got := DataInicialMensal(tc.agora, tc.janelaDias, tc.periodo)
			if !got.Equal(tc.esperado) {
				t.Errorf("DataInicialMensal = %v, esperado %v", got, tc.esperado)
			}
		})
	}
}

func TestPodeEnviarAlertaContingencia(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, loc)

	est := state.NovoEstado()
	if !PodeEnviarAlertaContingencia(base, est, 24*time.Hour) {
		t.Fatal("sem alerta prévio deveria permitir envio")
	}

	est.RegistrarAlertaContingencia(base)
	if PodeEnviarAlertaContingencia(base.Add(23*time.Hour+59*time.Minute), est, 24*time.Hour) {
		t.Error("não deveria reenviar alerta antes do intervalo configurado")
	}
	if !PodeEnviarAlertaContingencia(base.Add(24*time.Hour), est, 24*time.Hour) {
		t.Error("deveria permitir reenvio exatamente após o intervalo configurado")
	}
}

func TestParsePeriodo(t *testing.T) {
	p1, err := ParsePeriodo("202611")
	if err != nil || p1.AAAAMM() != "202611" || p1.MMAAAA() != "11/2026" {
		t.Fatalf("ParsePeriodo(202611) inesperado: %+v err=%v", p1, err)
	}
	p2, err := ParsePeriodo("02/2028")
	if err != nil || p2.AAAAMM() != "202802" {
		t.Fatalf("ParsePeriodo(02/2028) inesperado: %+v err=%v", p2, err)
	}
	for _, inv := range []string{"", "2026", "202613", "202600", "13/2026", "abc"} {
		if _, err := ParsePeriodo(inv); err == nil {
			t.Errorf("esperava erro para período %q", inv)
		}
	}
}

func TestExecutarLoopCancelaPorContexto(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var chamadas atomic.Int32

	ExecutarLoop(ctx, 5*time.Millisecond, func(context.Context) {
		if chamadas.Add(1) >= 2 {
			cancel()
		}
	})

	if chamadas.Load() < 2 {
		t.Fatalf("esperava ao menos 2 execuções no loop, obteve %d", chamadas.Load())
	}
}

package scheduler

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/shared/config"
)

// Clock fornece o instante atual de forma injetável para testes determinísticos.
type Clock interface {
	Now() time.Time
}

// SistemaClock retorna o relógio local do sistema operacional.
type SistemaClock struct{}

func (SistemaClock) Now() time.Time {
	return time.Now()
}

// FakeClock permite fixar ou avançar a data/hora em testes unitários.
type FakeClock struct {
	Atual time.Time
}

func (f *FakeClock) Now() time.Time {
	return f.Atual
}

// Periodo identifica um mês de competência (ano + mês).
type Periodo struct {
	Ano int
	Mes time.Month
}

// AAAAMM retorna o período no formato usado nas pastas do PDV e no state.json (ex.: "202611").
func (p Periodo) AAAAMM() string {
	return fmt.Sprintf("%04d%02d", p.Ano, int(p.Mes))
}

// MMAAAA retorna o período no formato de exibição em e-mails e telas (ex.: "11/2026").
func (p Periodo) MMAAAA() string {
	return fmt.Sprintf("%02d/%04d", int(p.Mes), p.Ano)
}

// PrimeiroDia retorna 00:00:00 do dia 1º deste período no fuso informado.
func (p Periodo) PrimeiroDia(loc *time.Location) time.Time {
	if loc == nil {
		loc = time.Local
	}
	return time.Date(p.Ano, p.Mes, 1, 0, 0, 0, 0, loc)
}

// PeriodoAnterior retorna o mês imediatamente anterior à data informada,
// evitando distorções em dias 29/30/31 ao normalizar primeiro para o dia 1º.
func PeriodoAnterior(agora time.Time) Periodo {
	primeiroDoMes := time.Date(agora.Year(), agora.Month(), 1, 0, 0, 0, 0, agora.Location())
	anterior := primeiroDoMes.AddDate(0, -1, 0)
	return Periodo{
		Ano: anterior.Year(),
		Mes: anterior.Month(),
	}
}

// ParsePeriodo interpreta um período nos formatos "AAAAMM" ou "MM/AAAA".
func ParsePeriodo(valor string) (Periodo, error) {
	valor = strings.TrimSpace(valor)
	var anoStr, mesStr string

	switch {
	case len(valor) == 6 && !strings.Contains(valor, "/"):
		anoStr, mesStr = valor[0:4], valor[4:6]
	case len(valor) == 7 && valor[2] == '/':
		mesStr, anoStr = valor[0:2], valor[3:7]
	default:
		return Periodo{}, fmt.Errorf("período %q inválido: use AAAAMM ou MM/AAAA", valor)
	}

	ano, err := strconv.Atoi(anoStr)
	if err != nil || ano < 2000 || ano > 9999 {
		return Periodo{}, fmt.Errorf("ano inválido no período %q", valor)
	}
	mes, err := strconv.Atoi(mesStr)
	if err != nil || mes < 1 || mes > 12 {
		return Periodo{}, fmt.Errorf("mês inválido no período %q", valor)
	}

	return Periodo{Ano: ano, Mes: time.Month(mes)}, nil
}

// InicioDoDia retorna 00:00:00 da data informada no mesmo fuso horário.
func InicioDoDia(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// Decisao resume quais rotinas devem ser executadas num ciclo.
type Decisao struct {
	ExecutarDiaria bool
	ExecutarMensal bool
	PeriodoMensal  Periodo
}

// Decidir avalia conjuntamente se as rotinas diária e mensal devem rodar em 'agora'.
func Decidir(agora time.Time, cfg *config.Config, est *state.Estado) Decisao {
	periodo, mensal := DeveExecutarMensal(agora, cfg, est)
	return Decisao{
		ExecutarDiaria: DeveExecutarDiaria(agora, cfg, est),
		ExecutarMensal: mensal,
		PeriodoMensal:  periodo,
	}
}

// DeveExecutarDiaria indica se a checagem diária de contingência deve rodar em 'agora'.
func DeveExecutarDiaria(agora time.Time, cfg *config.Config, est *state.Estado) bool {
	if est != nil && est.ChecagemDiariaFeitaEm(agora) {
		return false
	}
	horarioAlvo := cfg.Contingencia.HorarioChecagem.NoDia(agora)
	return !agora.Before(horarioAlvo)
}

// DataInicialDiaria retorna o início do dia (00:00:00) de 'hoje - janela_dias'.
func DataInicialDiaria(agora time.Time, janelaDias int) time.Time {
	return InicioDoDia(agora).AddDate(0, 0, -janelaDias)
}

// DeveExecutarMensal indica se o envio mensal do mês anterior deve rodar em 'agora'.
// Recupera automaticamente caso a máquina estivesse desligada no dia configurado.
func DeveExecutarMensal(agora time.Time, cfg *config.Config, est *state.Estado) (Periodo, bool) {
	periodo := PeriodoAnterior(agora)
	if est != nil && est.PeriodoJaEnviado(periodo.AAAAMM()) {
		return periodo, false
	}

	alvo := time.Date(
		agora.Year(),
		agora.Month(),
		cfg.Envio.DiaMes,
		cfg.Envio.Horario.Hora,
		cfg.Envio.Horario.Minuto,
		0, 0,
		agora.Location(),
	)
	return periodo, !agora.Before(alvo)
}

// DataInicialMensal retorna a data mais antiga entre 'hoje - janela_dias' e o dia 1º do período enviado,
// garantindo cobertura total inclusive para meses de 31 dias.
func DataInicialMensal(agora time.Time, janelaDias int, periodo Periodo) time.Time {
	pelaJanela := DataInicialDiaria(agora, janelaDias)
	inicioPeriodo := periodo.PrimeiroDia(agora.Location())
	if inicioPeriodo.Before(pelaJanela) {
		return inicioPeriodo
	}
	return pelaJanela
}

// PodeEnviarAlertaContingencia verifica se já decorreu o intervalo mínimo para reenviar alerta.
func PodeEnviarAlertaContingencia(agora time.Time, est *state.Estado, intervalo time.Duration) bool {
	if est == nil || est.UltimoAlertaContingencia == nil {
		return true
	}
	return agora.Sub(*est.UltimoAlertaContingencia) >= intervalo
}

// ExecutarLoop roda 'tick' imediatamente e depois a cada 'intervalo' até que ctx seja cancelado.
func ExecutarLoop(ctx context.Context, intervalo time.Duration, tick func(context.Context)) {
	if ctx.Err() != nil {
		return
	}
	tick(ctx)

	if intervalo <= 0 {
		intervalo = 30 * time.Minute
	}

	ticker := time.NewTicker(intervalo)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			tick(ctx)
		}
	}
}

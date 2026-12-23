package email

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"math"
	"strconv"
	"strings"
	"time"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/shared/config"
)

//go:embed templates/*.html
var templatesFS embed.FS

var modelos = template.Must(template.ParseFS(templatesFS, "templates/*.html"))

// DadosAlertaContingencia contém as informações para montar o e-mail de alerta de contingência.
type DadosAlertaContingencia struct {
	Cupons              []contingencia.Cupom
	Desde               time.Time
	BloqueouEnvioMensal bool
	PeriodoBloqueado    string // AAAAMM ou MM/AAAA
}

// DadosEnvioMensal contém as informações para montar uma parte do e-mail mensal de XMLs.
type DadosEnvioMensal struct {
	Periodo        string // AAAAMM ou MM/AAAA
	TotalXMLs      int
	XMLsNestaParte int
	Parte          int
	TotalPartes    int
	Anexo          Anexo
}

// DadosSemMovimento contém as informações para montar o aviso de período sem XMLs.
type DadosSemMovimento struct {
	Periodo string // AAAAMM ou MM/AAAA
}

type linhaCupomTemplate struct {
	Numero         string
	DataFormatada  string
	ValorFormatado string
}

type contextoAlerta struct {
	NumeroPDV           string
	RazaoSocial         string
	TotalPendentes      int
	DesdeFormatado      string
	BloqueouEnvioMensal bool
	PeriodoBloqueado    string
	Cupons              []linhaCupomTemplate
}

type contextoEnvioMensal struct {
	NumeroPDV        string
	RazaoSocial      string
	PeriodoFormatado string
	TotalXMLs        int
	XMLsNestaParte   int
	Parte            int
	TotalPartes      int
}

type contextoSemMovimento struct {
	NumeroPDV        string
	RazaoSocial      string
	PeriodoFormatado string
}

// FormatarPeriodoExibicao converte "AAAAMM" em "MM/AAAA". Outros formatos são devolvidos como estão.
func FormatarPeriodoExibicao(periodo string) string {
	periodo = strings.TrimSpace(periodo)
	if len(periodo) == 6 && !strings.Contains(periodo, "/") {
		return periodo[4:6] + "/" + periodo[0:4]
	}
	return periodo
}

// FormatarAssuntoEnvio monta o assunto do envio mensal, aplicando sufixoParte apenas quando totalPartes > 1.
func FormatarAssuntoEnvio(assuntoBase, periodo, sufixoParte string, parte, totalPartes int) string {
	base := fmt.Sprintf("%s - %s", strings.TrimSpace(assuntoBase), FormatarPeriodoExibicao(periodo))
	if totalPartes <= 1 {
		return base
	}
	sufixo := strings.ReplaceAll(sufixoParte, "{n}", strconv.Itoa(parte))
	sufixo = strings.ReplaceAll(sufixo, "{total}", strconv.Itoa(totalPartes))
	return base + sufixo
}

// FormatarValorBRL formata um valor monetário no padrão brasileiro (ex.: "R$ 1.234,56").
func FormatarValorBRL(valor float64) string {
	negativo := valor < 0
	absVal := math.Abs(valor)

	centavos := int64(math.Round(absVal * 100))
	reais := centavos / 100
	resto := centavos % 100

	intStr := strconv.FormatInt(reais, 10)
	var comMilhar strings.Builder
	for i, ch := range intStr {
		if i > 0 && (len(intStr)-i)%3 == 0 {
			comMilhar.WriteByte('.')
		}
		comMilhar.WriteRune(ch)
	}

	prefixo := "R$ "
	if negativo {
		prefixo = "-R$ "
	}
	return fmt.Sprintf("%s%s,%02d", prefixo, comMilhar.String(), resto)
}

// MontarAlertaContingencia renderiza o e-mail de alerta para destinatarios.loja_suporte.
func MontarAlertaContingencia(cfg *config.Config, dados DadosAlertaContingencia) (Mensagem, error) {
	linhas := make([]linhaCupomTemplate, 0, len(dados.Cupons))
	for _, c := range dados.Cupons {
		dataFmt := "-"
		if !c.Data.IsZero() {
			dataFmt = c.Data.Format("02/01/2006 15:04:05")
		}
		linhas = append(linhas, linhaCupomTemplate{
			Numero:         c.Numero,
			DataFormatada:  dataFmt,
			ValorFormatado: FormatarValorBRL(c.Valor),
		})
	}

	desdeFmt := "-"
	if !dados.Desde.IsZero() {
		desdeFmt = dados.Desde.Format("02/01/2006")
	}

	ctx := contextoAlerta{
		NumeroPDV:           cfg.PDV.Numero,
		RazaoSocial:         cfg.PDV.RazaoSocial,
		TotalPendentes:      len(dados.Cupons),
		DesdeFormatado:      desdeFmt,
		BloqueouEnvioMensal: dados.BloqueouEnvioMensal,
		PeriodoBloqueado:    FormatarPeriodoExibicao(dados.PeriodoBloqueado),
		Cupons:              linhas,
	}

	corpo, err := renderizarTemplate("alerta_contingencia.html", ctx)
	if err != nil {
		return Mensagem{}, err
	}

	assunto := fmt.Sprintf("[ALERTA] Contingência pendente - PDV %s - %s", cfg.PDV.Numero, cfg.PDV.RazaoSocial)
	return Mensagem{
		Para:      append([]string(nil), cfg.Destinatarios.LojaSuporte...),
		Assunto:   assunto,
		CorpoHTML: corpo,
	}, nil
}

// MontarEnvioMensal renderiza o e-mail de uma parte do envio mensal de XMLs para destinatarios.contabilidade.
func MontarEnvioMensal(cfg *config.Config, dados DadosEnvioMensal) (Mensagem, error) {
	parte := dados.Parte
	if parte < 1 {
		parte = 1
	}
	totalPartes := dados.TotalPartes
	if totalPartes < 1 {
		totalPartes = 1
	}

	periodoFmt := FormatarPeriodoExibicao(dados.Periodo)
	ctx := contextoEnvioMensal{
		NumeroPDV:        cfg.PDV.Numero,
		RazaoSocial:      cfg.PDV.RazaoSocial,
		PeriodoFormatado: periodoFmt,
		TotalXMLs:        dados.TotalXMLs,
		XMLsNestaParte:   dados.XMLsNestaParte,
		Parte:            parte,
		TotalPartes:      totalPartes,
	}

	corpo, err := renderizarTemplate("envio_mensal.html", ctx)
	if err != nil {
		return Mensagem{}, err
	}

	assunto := FormatarAssuntoEnvio(cfg.Envio.Assunto, periodoFmt, cfg.Envio.SufixoParte, parte, totalPartes)

	var anexos []Anexo
	if strings.TrimSpace(dados.Anexo.Caminho) != "" {
		anexos = append(anexos, dados.Anexo)
	}

	return Mensagem{
		Para:      append([]string(nil), cfg.Destinatarios.Contabilidade...),
		Assunto:   assunto,
		CorpoHTML: corpo,
		Anexos:    anexos,
	}, nil
}

// MontarSemMovimento renderiza o aviso de período sem XMLs para destinatarios.contabilidade.
func MontarSemMovimento(cfg *config.Config, dados DadosSemMovimento) (Mensagem, error) {
	periodoFmt := FormatarPeriodoExibicao(dados.Periodo)
	ctx := contextoSemMovimento{
		NumeroPDV:        cfg.PDV.Numero,
		RazaoSocial:      cfg.PDV.RazaoSocial,
		PeriodoFormatado: periodoFmt,
	}

	corpo, err := renderizarTemplate("sem_movimento.html", ctx)
	if err != nil {
		return Mensagem{}, err
	}

	assunto := fmt.Sprintf("%s - %s - Sem movimento", strings.TrimSpace(cfg.Envio.Assunto), periodoFmt)
	return Mensagem{
		Para:      append([]string(nil), cfg.Destinatarios.Contabilidade...),
		Assunto:   assunto,
		CorpoHTML: corpo,
	}, nil
}

// MontarTesteSMTP monta uma mensagem simples de verificação de conectividade SMTP para loja_suporte.
func MontarTesteSMTP(cfg *config.Config, agora time.Time) Mensagem {
	assunto := fmt.Sprintf("[TESTE] CPEnviaXML - PDV %s - %s", cfg.PDV.Numero, cfg.PDV.RazaoSocial)
	corpo := fmt.Sprintf(
		`<!DOCTYPE html><html lang="pt-BR"><body style="font-family:'Segoe UI',Arial,sans-serif;color:#222;">`+
			`<h3>Teste de envio SMTP — CPEnviaXML</h3>`+
			`<p>Configuração SMTP validada com sucesso para o <strong>PDV %s</strong> (%s).</p>`+
			`<p>Data/hora do envio: <strong>%s</strong></p>`+
			`</body></html>`,
		template.HTMLEscapeString(cfg.PDV.Numero),
		template.HTMLEscapeString(cfg.PDV.RazaoSocial),
		agora.Format("02/01/2006 15:04:05"),
	)

	return Mensagem{
		Para:      append([]string(nil), cfg.Destinatarios.LojaSuporte...),
		Assunto:   assunto,
		CorpoHTML: corpo,
	}
}

func renderizarTemplate(nome string, dados any) (string, error) {
	var buf bytes.Buffer
	if err := modelos.ExecuteTemplate(&buf, nome, dados); err != nil {
		return "", fmt.Errorf("erro ao renderizar template %q: %w", nome, err)
	}
	return buf.String(), nil
}

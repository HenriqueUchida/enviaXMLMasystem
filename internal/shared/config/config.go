package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	NomeArquivoPadrao = "config.yaml"

	TLSStartTLS = "starttls"
	TLSSSL      = "ssl"
	TLSNenhum   = "nenhum"

	SemMovimentoAvisar  = "avisar"
	SemMovimentoIgnorar = "ignorar"
)

// Config representa a configuração completa do CPEnviaXML.
type Config struct {
	PDV                PDVConfig                `yaml:"pdv"`
	Firebird           FirebirdConfig           `yaml:"firebird"`
	SMTP               SMTPConfig               `yaml:"smtp"`
	Destinatarios      DestinatariosConfig      `yaml:"destinatarios"`
	Contingencia       ContingenciaConfig       `yaml:"contingencia"`
	AlertaContingencia AlertaContingenciaConfig `yaml:"alerta_contingencia"`
	Envio              EnvioConfig              `yaml:"envio"`
	Servico            ServicoConfig            `yaml:"servico"`
}

type PDVConfig struct {
	Numero      string `yaml:"numero"`
	RazaoSocial string `yaml:"razao_social"`
	PastaXML    string `yaml:"pasta_xml"`
}

type FirebirdConfig struct {
	Host    string `yaml:"host"`
	Porta   int    `yaml:"porta"`
	Banco   string `yaml:"banco"`
	Charset string `yaml:"charset"`
}

type SMTPConfig struct {
	Host         string `yaml:"host"`
	Porta        int    `yaml:"porta"`
	TLS          string `yaml:"tls"`
	Usuario      string `yaml:"usuario"`
	SenhaCifrada string `yaml:"senha_cifrada"`
	Remetente    string `yaml:"remetente"`
}

type DestinatariosConfig struct {
	Contabilidade []string `yaml:"contabilidade"`
	LojaSuporte   []string `yaml:"loja_suporte"`
}

type ContingenciaConfig struct {
	HorarioChecagem Horario `yaml:"horario_checagem"`
	JanelaDias      int     `yaml:"janela_dias"`
}

type AlertaContingenciaConfig struct {
	ReenviarACada time.Duration `yaml:"reenviar_a_cada"`
}

type EnvioConfig struct {
	DiaMes        int     `yaml:"dia_mes"`
	Horario       Horario `yaml:"horario"`
	Assunto       string  `yaml:"assunto"`
	SufixoParte   string  `yaml:"sufixo_parte"`
	LimiteEmailMB int     `yaml:"limite_email_mb"`
	SemMovimento  string  `yaml:"sem_movimento"`
}

type ServicoConfig struct {
	IntervaloVerificacao time.Duration `yaml:"intervalo_verificacao"`
	PastaDados           string        `yaml:"pasta_dados"`
}

// Horario representa um horário diário no formato HH:MM (00:00 a 23:59).
type Horario struct {
	Hora     int
	Minuto   int
	Definido bool
}

// ParseHorario converte uma string estritamente no formato HH:MM.
func ParseHorario(valor string) (Horario, error) {
	valor = strings.TrimSpace(valor)
	if len(valor) != 5 || valor[2] != ':' {
		return Horario{}, fmt.Errorf("horário %q inválido: use o formato HH:MM (ex.: 07:00)", valor)
	}

	if !ehDigitoASCII(valor[0]) || !ehDigitoASCII(valor[1]) || !ehDigitoASCII(valor[3]) || !ehDigitoASCII(valor[4]) {
		return Horario{}, fmt.Errorf("horário %q inválido: use apenas dígitos no formato HH:MM", valor)
	}

	hora, err := strconv.Atoi(valor[0:2])
	if err != nil || hora < 0 || hora > 23 {
		return Horario{}, fmt.Errorf("horário %q inválido: hora deve estar entre 00 e 23", valor)
	}

	minuto, err := strconv.Atoi(valor[3:5])
	if err != nil || minuto < 0 || minuto > 59 {
		return Horario{}, fmt.Errorf("horário %q inválido: minuto deve estar entre 00 e 59", valor)
	}

	return Horario{Hora: hora, Minuto: minuto, Definido: true}, nil
}

func ehDigitoASCII(b byte) bool {
	return b >= '0' && b <= '9'
}

func (h Horario) String() string {
	if !h.Definido {
		return ""
	}
	return fmt.Sprintf("%02d:%02d", h.Hora, h.Minuto)
}

// NoDia devolve o instante correspondente a este horário na data informada.
func (h Horario) NoDia(data time.Time) time.Time {
	return time.Date(data.Year(), data.Month(), data.Day(), h.Hora, h.Minuto, 0, 0, data.Location())
}

func (h *Horario) UnmarshalYAML(value *yaml.Node) error {
	var raw string
	if err := value.Decode(&raw); err != nil {
		return fmt.Errorf("horário inválido: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		*h = Horario{}
		return nil
	}
	parsed, err := ParseHorario(raw)
	if err != nil {
		return err
	}
	*h = parsed
	return nil
}

func (h Horario) MarshalYAML() (any, error) {
	return h.String(), nil
}

func padrao() Config {
	return Config{
		Firebird: FirebirdConfig{
			Porta:   3050,
			Charset: "WIN1252",
		},
		Contingencia: ContingenciaConfig{
			JanelaDias: 30,
		},
		AlertaContingencia: AlertaContingenciaConfig{
			ReenviarACada: 24 * time.Hour,
		},
		Envio: EnvioConfig{
			DiaMes:        1,
			SufixoParte:   " (parte {n} de {total})",
			LimiteEmailMB: 20,
			SemMovimento:  SemMovimentoAvisar,
		},
		Servico: ServicoConfig{
			IntervaloVerificacao: 30 * time.Minute,
			PastaDados:           `.\dados`,
		},
	}
}

// ResolverCaminho retorna o caminho informado ou, se vazio, config.yaml ao lado do executável.
func ResolverCaminho(caminhoInformado string) (string, error) {
	caminhoInformado = strings.TrimSpace(caminhoInformado)
	if caminhoInformado != "" {
		return caminhoInformado, nil
	}

	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("não foi possível localizar o executável para resolver %s: %w", NomeArquivoPadrao, err)
	}
	return ResolverCaminhoComBase("", filepath.Dir(exe)), nil
}

// ResolverCaminhoComBase resolve o caminho do arquivo de configuração usando dirBase quando caminhoInformado está vazio.
func ResolverCaminhoComBase(caminhoInformado, dirBase string) string {
	caminhoInformado = strings.TrimSpace(caminhoInformado)
	if caminhoInformado != "" {
		return caminhoInformado
	}
	return filepath.Join(dirBase, NomeArquivoPadrao)
}

// Carregar lê, decodifica e valida o arquivo config.yaml a partir do disco.
func Carregar(caminho string) (*Config, error) {
	dados, err := os.ReadFile(caminho)
	if err != nil {
		return nil, fmt.Errorf("erro ao ler arquivo de configuração %q: %w", caminho, err)
	}

	baseDir := filepath.Dir(caminho)
	return CarregarBytes(dados, baseDir)
}

// CarregarBytes decodifica e valida um YAML em memória, resolvendo caminhos relativos a partir de baseDir.
func CarregarBytes(dados []byte, baseDir string) (*Config, error) {
	if len(bytes.TrimSpace(dados)) == 0 {
		return nil, errors.New("arquivo de configuração vazio")
	}

	cfg := padrao()
	dec := yaml.NewDecoder(bytes.NewReader(dados))
	dec.KnownFields(true)

	if err := dec.Decode(&cfg); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("arquivo de configuração vazio")
		}
		return nil, fmt.Errorf("erro ao interpretar YAML de configuração: %w", err)
	}

	cfg.normalizar()
	if err := cfg.Validar(); err != nil {
		return nil, err
	}

	cfg.Servico.PastaDados = ResolverPastaDados(cfg.Servico.PastaDados, baseDir)
	return &cfg, nil
}

// ResolverPastaDados resolve pastaDados em relação a baseDir quando for um caminho relativo.
func ResolverPastaDados(pastaDados, baseDir string) string {
	pastaDados = strings.TrimSpace(pastaDados)
	if pastaDados == "" || filepath.IsAbs(pastaDados) || strings.TrimSpace(baseDir) == "" {
		return filepath.Clean(pastaDados)
	}
	return filepath.Clean(filepath.Join(baseDir, pastaDados))
}

func (c *Config) normalizar() {
	c.PDV.Numero = strings.TrimSpace(c.PDV.Numero)
	c.PDV.RazaoSocial = strings.TrimSpace(c.PDV.RazaoSocial)
	c.PDV.PastaXML = strings.TrimSpace(c.PDV.PastaXML)

	c.Firebird.Host = strings.TrimSpace(c.Firebird.Host)
	c.Firebird.Banco = strings.TrimSpace(c.Firebird.Banco)
	c.Firebird.Charset = strings.TrimSpace(c.Firebird.Charset)

	c.SMTP.Host = strings.TrimSpace(c.SMTP.Host)
	c.SMTP.TLS = strings.ToLower(strings.TrimSpace(c.SMTP.TLS))
	c.SMTP.Usuario = strings.TrimSpace(c.SMTP.Usuario)
	c.SMTP.SenhaCifrada = strings.TrimSpace(c.SMTP.SenhaCifrada)
	c.SMTP.Remetente = strings.TrimSpace(c.SMTP.Remetente)

	c.Destinatarios.Contabilidade = limparLista(c.Destinatarios.Contabilidade)
	c.Destinatarios.LojaSuporte = limparLista(c.Destinatarios.LojaSuporte)

	c.Envio.Assunto = strings.TrimSpace(c.Envio.Assunto)
	c.Envio.SemMovimento = strings.ToLower(strings.TrimSpace(c.Envio.SemMovimento))

	c.Servico.PastaDados = strings.TrimSpace(c.Servico.PastaDados)
}

func limparLista(itens []string) []string {
	if len(itens) == 0 {
		return nil
	}
	out := make([]string, 0, len(itens))
	for _, item := range itens {
		out = append(out, strings.TrimSpace(item))
	}
	return out
}

// Validar verifica todos os campos obrigatórios e faixas permitidas da configuração.
func (c *Config) Validar() error {
	var erros []string

	// PDV
	if c.PDV.Numero == "" {
		erros = append(erros, "pdv.numero é obrigatório")
	}
	if c.PDV.RazaoSocial == "" {
		erros = append(erros, "pdv.razao_social é obrigatório")
	}
	if c.PDV.PastaXML == "" {
		erros = append(erros, "pdv.pasta_xml é obrigatório")
	}

	// Firebird
	if c.Firebird.Host == "" {
		erros = append(erros, "firebird.host é obrigatório")
	}
	if c.Firebird.Porta < 1 || c.Firebird.Porta > 65535 {
		erros = append(erros, fmt.Sprintf("firebird.porta inválida (%d): deve estar entre 1 e 65535", c.Firebird.Porta))
	}
	if c.Firebird.Banco == "" {
		erros = append(erros, "firebird.banco é obrigatório")
	}
	if c.Firebird.Charset == "" {
		erros = append(erros, "firebird.charset não pode ser vazio")
	}

	// SMTP
	if c.SMTP.Host == "" {
		erros = append(erros, "smtp.host é obrigatório")
	}
	if c.SMTP.Porta < 1 || c.SMTP.Porta > 65535 {
		erros = append(erros, fmt.Sprintf("smtp.porta inválida (%d): deve estar entre 1 e 65535", c.SMTP.Porta))
	}
	switch c.SMTP.TLS {
	case TLSStartTLS, TLSSSL, TLSNenhum:
	default:
		erros = append(erros, fmt.Sprintf("smtp.tls inválido (%q): use starttls, ssl ou nenhum", c.SMTP.TLS))
	}
	if c.SMTP.Remetente == "" {
		erros = append(erros, "smtp.remetente é obrigatório")
	} else if !emailValido(c.SMTP.Remetente) {
		erros = append(erros, fmt.Sprintf("smtp.remetente inválido (%q)", c.SMTP.Remetente))
	}

	// Destinatários
	validarDestinatarios(&erros, "destinatarios.contabilidade", c.Destinatarios.Contabilidade)
	validarDestinatarios(&erros, "destinatarios.loja_suporte", c.Destinatarios.LojaSuporte)

	// Contingência
	if !c.Contingencia.HorarioChecagem.Definido {
		erros = append(erros, "contingencia.horario_checagem é obrigatório (formato HH:MM)")
	}
	if c.Contingencia.JanelaDias < 1 {
		erros = append(erros, fmt.Sprintf("contingencia.janela_dias inválido (%d): deve ser maior ou igual a 1", c.Contingencia.JanelaDias))
	}

	// Alerta de contingência
	if c.AlertaContingencia.ReenviarACada <= 0 {
		erros = append(erros, fmt.Sprintf("alerta_contingencia.reenviar_a_cada inválido (%s): deve ser maior que zero", c.AlertaContingencia.ReenviarACada))
	}

	// Envio mensal
	if c.Envio.DiaMes < 1 || c.Envio.DiaMes > 28 {
		erros = append(erros, fmt.Sprintf("envio.dia_mes inválido (%d): deve estar entre 1 e 28", c.Envio.DiaMes))
	}
	if !c.Envio.Horario.Definido {
		erros = append(erros, "envio.horario é obrigatório (formato HH:MM)")
	}
	if c.Envio.Assunto == "" {
		erros = append(erros, "envio.assunto é obrigatório")
	}
	if strings.TrimSpace(c.Envio.SufixoParte) == "" {
		erros = append(erros, "envio.sufixo_parte não pode ser vazio")
	} else if !strings.Contains(c.Envio.SufixoParte, "{n}") || !strings.Contains(c.Envio.SufixoParte, "{total}") {
		erros = append(erros, "envio.sufixo_parte deve conter os marcadores {n} e {total}")
	}
	if c.Envio.LimiteEmailMB < 1 {
		erros = append(erros, fmt.Sprintf("envio.limite_email_mb inválido (%d): deve ser maior ou igual a 1", c.Envio.LimiteEmailMB))
	}
	switch c.Envio.SemMovimento {
	case SemMovimentoAvisar, SemMovimentoIgnorar:
	default:
		erros = append(erros, fmt.Sprintf("envio.sem_movimento inválido (%q): use avisar ou ignorar", c.Envio.SemMovimento))
	}

	// Serviço
	if c.Servico.IntervaloVerificacao <= 0 {
		erros = append(erros, fmt.Sprintf("servico.intervalo_verificacao inválido (%s): deve ser maior que zero", c.Servico.IntervaloVerificacao))
	}
	if c.Servico.PastaDados == "" {
		erros = append(erros, "servico.pasta_dados é obrigatório")
	}

	if len(erros) > 0 {
		return fmt.Errorf("configuração inválida: %s", strings.Join(erros, "; "))
	}
	return nil
}

func validarDestinatarios(erros *[]string, campo string, lista []string) {
	if len(lista) == 0 {
		*erros = append(*erros, campo+" deve conter ao menos um endereço de e-mail")
		return
	}
	for _, end := range lista {
		if !emailValido(end) {
			*erros = append(*erros, fmt.Sprintf("%s contém e-mail inválido (%q)", campo, end))
		}
	}
}

func emailValido(valor string) bool {
	parsed, err := mail.ParseAddress(valor)
	if err != nil {
		return false
	}
	partes := strings.Split(parsed.Address, "@")
	if len(partes) != 2 || partes[0] == "" || partes[1] == "" {
		return false
	}
	return strings.Contains(partes[1], ".") && !strings.HasPrefix(partes[1], ".") && !strings.HasSuffix(partes[1], ".")
}

package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	NomeArquivoPadrao = "state.json"

	TipoEmailEnvioMensal        = "envio_mensal"
	TipoEmailReenvioManual      = "reenvio_manual"
	TipoEmailAlertaContingencia = "alerta_contingencia"
	TipoEmailSemMovimento       = "sem_movimento"

	formatoDataDia = "2006-01-02"
)

// Estado guarda o histórico persistido entre execuções do CPEnviaXML.
type Estado struct {
	UltimaChecagemDiaria     string                    `json:"ultima_checagem_diaria,omitempty"`
	UltimoAlertaContingencia *time.Time                `json:"ultimo_alerta_contingencia,omitempty"`
	PeriodosEnviados         map[string]EnvioConcluido `json:"periodos_enviados"`
	EnviosEmAndamento        map[string]EnvioParcial   `json:"envios_em_andamento,omitempty"`
	UltimoEmail              *RegistroEmail            `json:"ultimo_email,omitempty"`
}

// EnvioConcluido registra um período mensal (AAAAMM) finalizado com sucesso.
type EnvioConcluido struct {
	EnviadoEm    time.Time `json:"enviado_em"`
	TotalPartes  int       `json:"total_partes"`
	TotalXMLs    int       `json:"total_xmls"`
	SemMovimento bool      `json:"sem_movimento,omitempty"`
	Manual       bool      `json:"manual,omitempty"`
}

// ParteParcial armazena os metadados de cada .zip gerado para permitir retomada sem regerar arquivos.
type ParteParcial struct {
	Numero      int    `json:"numero"`
	NomeArquivo string `json:"nome_arquivo"`
	QtdXMLs     int    `json:"qtd_xmls"`
}

// EnvioParcial registra o progresso de envio em partes para retomada em caso de falha.
type EnvioParcial struct {
	TotalPartes    int            `json:"total_partes"`
	TotalXMLs      int            `json:"total_xmls"`
	PartesEnviadas []int          `json:"partes_enviadas"`
	Partes         []ParteParcial `json:"partes,omitempty"`
	PastaPartes    string         `json:"pasta_partes"`
	IniciadoEm     time.Time      `json:"iniciado_em"`
	AtualizadoEm   time.Time      `json:"atualizado_em"`
}

// RegistroEmail registra os detalhes do último e-mail enviado para exibição na interface.
type RegistroEmail struct {
	EnviadoEm     time.Time `json:"enviado_em"`
	Tipo          string    `json:"tipo"`
	Periodo       string    `json:"periodo,omitempty"`
	Destinatarios []string  `json:"destinatarios,omitempty"`
	Resumo        string    `json:"resumo,omitempty"`
}

// NovoEstado cria um Estado vazio com os mapas inicializados.
func NovoEstado() *Estado {
	return &Estado{
		PeriodosEnviados:  make(map[string]EnvioConcluido),
		EnviosEmAndamento: make(map[string]EnvioParcial),
	}
}

func (e *Estado) garantirMapas() {
	if e.PeriodosEnviados == nil {
		e.PeriodosEnviados = make(map[string]EnvioConcluido)
	}
	if e.EnviosEmAndamento == nil {
		e.EnviosEmAndamento = make(map[string]EnvioParcial)
	}
}

// ChecagemDiariaFeitaEm indica se a checagem diária já rodou na data informada.
func (e *Estado) ChecagemDiariaFeitaEm(data time.Time) bool {
	return e.UltimaChecagemDiaria == data.Format(formatoDataDia)
}

// MarcarChecagemDiaria registra que a checagem diária foi concluída na data informada.
func (e *Estado) MarcarChecagemDiaria(data time.Time) {
	e.UltimaChecagemDiaria = data.Format(formatoDataDia)
}

// RegistrarAlertaContingencia registra o instante do último alerta de contingência enviado.
func (e *Estado) RegistrarAlertaContingencia(agora time.Time) {
	t := agora
	e.UltimoAlertaContingencia = &t
}

// PeriodoJaEnviado indica se o período (AAAAMM) já consta como enviado.
func (e *Estado) PeriodoJaEnviado(periodo string) bool {
	if e.PeriodosEnviados == nil {
		return false
	}
	_, ok := e.PeriodosEnviados[periodo]
	return ok
}

// ParteJaEnviada indica se uma parte específica (1-based) do período já foi enviada.
func (e *Estado) ParteJaEnviada(periodo string, parte int) bool {
	if e.EnviosEmAndamento == nil {
		return false
	}
	parcial, ok := e.EnviosEmAndamento[periodo]
	if !ok {
		return false
	}
	return slices.Contains(parcial.PartesEnviadas, parte)
}

// IniciarEnvioParcial registra os metadados das partes recém-geradas antes de iniciar o envio.
func (e *Estado) IniciarEnvioParcial(periodo string, totalPartes, totalXMLs int, pastaPartes string, partes []ParteParcial, agora time.Time) {
	e.garantirMapas()
	copiaPartes := make([]ParteParcial, len(partes))
	copy(copiaPartes, partes)
	e.EnviosEmAndamento[periodo] = EnvioParcial{
		TotalPartes:    totalPartes,
		TotalXMLs:      totalXMLs,
		PartesEnviadas: nil,
		Partes:         copiaPartes,
		PastaPartes:    pastaPartes,
		IniciadoEm:     agora,
		AtualizadoEm:   agora,
	}
}

// MarcarParteEnviada registra o envio bem-sucedido de uma parte do período para retomada.
func (e *Estado) MarcarParteEnviada(periodo string, parte, totalPartes, totalXMLs int, pastaPartes string, agora time.Time) {
	e.garantirMapas()
	parcial, existe := e.EnviosEmAndamento[periodo]
	if !existe {
		parcial = EnvioParcial{
			IniciadoEm: agora,
		}
	}
	parcial.TotalPartes = totalPartes
	parcial.TotalXMLs = totalXMLs
	parcial.PastaPartes = pastaPartes
	parcial.AtualizadoEm = agora

	if !slices.Contains(parcial.PartesEnviadas, parte) {
		parcial.PartesEnviadas = append(parcial.PartesEnviadas, parte)
		slices.Sort(parcial.PartesEnviadas)
	}

	e.EnviosEmAndamento[periodo] = parcial
}

// ConcluirPeriodo marca o período como concluído e remove qualquer envio parcial pendente.
func (e *Estado) ConcluirPeriodo(periodo string, totalPartes, totalXMLs int, semMovimento, manual bool, agora time.Time) {
	e.garantirMapas()
	e.PeriodosEnviados[periodo] = EnvioConcluido{
		EnviadoEm:    agora,
		TotalPartes:  totalPartes,
		TotalXMLs:    totalXMLs,
		SemMovimento: semMovimento,
		Manual:       manual,
	}
	delete(e.EnviosEmAndamento, periodo)
}

// RegistrarEmailEnviado atualiza o registro do último e-mail enviado.
func (e *Estado) RegistrarEmailEnviado(reg RegistroEmail) {
	copia := reg
	if len(reg.Destinatarios) > 0 {
		copia.Destinatarios = append([]string(nil), reg.Destinatarios...)
	}
	e.UltimoEmail = &copia
}

// UltimoPeriodoEnviado retorna o período mais recentemente enviado (pela data de envio).
func (e *Estado) UltimoPeriodoEnviado() (string, EnvioConcluido, bool) {
	if len(e.PeriodosEnviados) == 0 {
		return "", EnvioConcluido{}, false
	}

	var melhorPeriodo string
	var melhorEnvio EnvioConcluido
	encontrado := false

	for periodo, envio := range e.PeriodosEnviados {
		if !encontrado ||
			envio.EnviadoEm.After(melhorEnvio.EnviadoEm) ||
			(envio.EnviadoEm.Equal(melhorEnvio.EnviadoEm) && periodo > melhorPeriodo) {
			melhorPeriodo = periodo
			melhorEnvio = envio
			encontrado = true
		}
	}

	return melhorPeriodo, melhorEnvio, true
}

// Store gerencia leitura e escrita atômica do arquivo state.json.
type Store struct {
	mu      sync.Mutex
	caminho string
}

// CaminhoPadrao retorna o caminho padrão do state.json dentro da pasta de dados.
func CaminhoPadrao(pastaDados string) string {
	return filepath.Join(pastaDados, NomeArquivoPadrao)
}

// NovoStore cria um Store associado ao caminho informado.
func NovoStore(caminho string) *Store {
	return &Store{caminho: strings.TrimSpace(caminho)}
}

// Caminho retorna o caminho completo do arquivo de estado.
func (s *Store) Caminho() string {
	return s.caminho
}

// Carregar lê o state.json do disco. Se o arquivo não existir, devolve um Estado novo sem erro.
func (s *Store) Carregar() (*Estado, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.caminho == "" {
		return nil, errors.New("caminho do arquivo de estado não informado")
	}

	dados, err := os.ReadFile(s.caminho)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return NovoEstado(), nil
		}
		return nil, fmt.Errorf("erro ao ler arquivo de estado %q: %w", s.caminho, err)
	}

	var estado Estado
	if err := json.Unmarshal(dados, &estado); err != nil {
		return nil, fmt.Errorf("arquivo de estado %q corrompido ou inválido: %w", s.caminho, err)
	}
	estado.garantirMapas()
	return &estado, nil
}

// Salvar persiste o estado em disco de forma atômica (arquivo temporário no mesmo diretório + Sync + Rename).
func (s *Store) Salvar(estado *Estado) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.caminho == "" {
		return errors.New("caminho do arquivo de estado não informado")
	}
	if estado == nil {
		return errors.New("estado não pode ser nulo")
	}

	estado.garantirMapas()

	dir := filepath.Dir(s.caminho)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("erro ao criar diretório de estado %q: %w", dir, err)
	}

	dados, err := json.MarshalIndent(estado, "", "  ")
	if err != nil {
		return fmt.Errorf("erro ao serializar estado: %w", err)
	}
	dados = append(dados, '\n')

	tmp, err := os.CreateTemp(dir, "state-*.tmp")
	if err != nil {
		return fmt.Errorf("erro ao criar arquivo temporário de estado: %w", err)
	}
	tmpPath := tmp.Name()
	limparTemp := true
	defer func() {
		if limparTemp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(dados); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("erro ao gravar arquivo temporário de estado: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("erro ao sincronizar arquivo temporário de estado: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("erro ao fechar arquivo temporário de estado: %w", err)
	}

	if err := os.Rename(tmpPath, s.caminho); err != nil {
		return fmt.Errorf("erro ao substituir arquivo de estado %q: %w", s.caminho, err)
	}

	limparTemp = false
	return nil
}

package xmls

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"acw-agentes/internal/mailer/scheduler"
)

const (
	// CategoriaAutorizada é a subpasta interna do .zip para notas autorizadas (*-nfe.xml).
	CategoriaAutorizada = "autorizadas"
	// CategoriaCancelada é a subpasta interna do .zip para eventos de cancelamento (110111/110112*-procEventoNFe.xml).
	CategoriaCancelada = "canceladas"

	// MargemCabecalhoBytes reserva espaço para cabeçalhos MIME e corpo HTML do e-mail.
	MargemCabecalhoBytes int64 = 100 * 1024
	// FatorBase64MIME representa o aumento aproximado do anexo após codificação Base64 com quebras de linha.
	FatorBase64MIME = 1.37

	overheadBaseZip    int64 = 64
	overheadPorEntrada int64 = 108
)

// Parte descreve um arquivo .zip independente gerado para envio por e-mail.
type Parte struct {
	Numero         int
	TotalPartes    int
	Caminho        string
	NomeArquivo    string
	QtdXMLs        int
	QtdAutorizadas int
	QtdCanceladas  int
	TamanhoBytes   int64
}

// Coletor define a interface de coleta e empacotamento de XMLs em partes .zip.
type Coletor interface {
	GerarPartes(ctx context.Context, periodo scheduler.Periodo, destino string) ([]Parte, error)
}

// ColetorFS coleta XMLs do sistema de arquivos em modo somente leitura e gera os .zip no destino.
type ColetorFS struct {
	pastaXML       string
	numeroPDV      string
	orcamentoBytes int64
}

// NovoColetorFS cria um ColetorFS calculando o orçamento por parte a partir do limite do e-mail em MB.
func NovoColetorFS(pastaXML, numeroPDV string, limiteEmailMB int) (*ColetorFS, error) {
	orcamento := CalcularOrcamentoBytes(limiteEmailMB)
	return NovoColetorFSComOrcamento(pastaXML, numeroPDV, orcamento)
}

// NovoColetorFSComOrcamento cria um ColetorFS com orçamento explícito em bytes (útil para testes).
func NovoColetorFSComOrcamento(pastaXML, numeroPDV string, orcamentoBytes int64) (*ColetorFS, error) {
	pastaXML = strings.TrimSpace(pastaXML)
	if pastaXML == "" {
		return nil, errors.New("pasta_xml não informada para o coletor")
	}
	numeroPDV = strings.TrimSpace(numeroPDV)
	if numeroPDV == "" {
		return nil, errors.New("numero do PDV não informado para o coletor")
	}
	if orcamentoBytes <= overheadBaseZip+overheadPorEntrada {
		return nil, fmt.Errorf("orçamento por parte inválido (%d bytes)", orcamentoBytes)
	}

	return &ColetorFS{
		pastaXML:       pastaXML,
		numeroPDV:      numeroPDV,
		orcamentoBytes: orcamentoBytes,
	}, nil
}

// CalcularOrcamentoBytes calcula o tamanho máximo do arquivo .zip por e-mail em bytes.
func CalcularOrcamentoBytes(limiteEmailMB int) int64 {
	if limiteEmailMB <= 0 {
		return 0
	}
	disponivel := int64(limiteEmailMB)*1024*1024 - MargemCabecalhoBytes
	if disponivel <= 0 {
		return 0
	}
	return int64(float64(disponivel) / FatorBase64MIME)
}

// ClassificarArquivoXML define a pasta interna do .zip ("autorizadas" ou "canceladas")
// conforme o padrão de produção observado em C:\acwpdv\Nfce\Cfe\AAAAMM (Opção A):
// eventos de cancelamento (tpEvento 110111 e 110112 com sufixo -procEventoNFe.xml) vão para "canceladas";
// demais XMLs (*-nfe.xml) vão para "autorizadas".
func ClassificarArquivoXML(nomeArquivo string) string {
	lower := strings.ToLower(strings.TrimSpace(nomeArquivo))
	if strings.HasSuffix(lower, "-proceventonfe.xml") &&
		(strings.HasPrefix(lower, "110111") || strings.HasPrefix(lower, "110112")) {
		return CategoriaCancelada
	}
	return CategoriaAutorizada
}

// NomeArquivoParte monta o nome do arquivo .zip conforme o número do PDV, período e total de partes.
func NomeArquivoParte(numeroPDV, periodoAAAAMM string, parte, totalPartes int) string {
	if totalPartes <= 1 {
		return fmt.Sprintf("NFCe_PDV%s_%s.zip", numeroPDV, periodoAAAAMM)
	}
	return fmt.Sprintf("NFCe_PDV%s_%s_parte%dde%d.zip", numeroPDV, periodoAAAAMM, parte, totalPartes)
}

type entradaComprimida struct {
	nomeOriginal    string
	categoria       string
	caminhoInterno  string
	dadosComprimido []byte
	crc32           uint32
	tamanhoOriginal uint64
	modTime         time.Time
	custoNoZip      int64
}

type lotePartes struct {
	entradas       []entradaComprimida
	tamanhoEstZip  int64
	qtdAutorizadas int
	qtdCanceladas  int
}

// GerarPartes lê somente-leitura os XMLs de <pastaXML>\<AAAAMM>, classifica, comprime individualmente
// com flate, particiona dentro do orçamento e grava arquivos .zip independentes em destino.
// Se a pasta do período não existir ou não houver arquivos .xml, devolve (nil, nil).
func (c *ColetorFS) GerarPartes(ctx context.Context, periodo scheduler.Periodo, destino string) ([]Parte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	pastaPeriodo := filepath.Join(c.pastaXML, periodo.AAAAMM())
	itensDir, err := os.ReadDir(pastaPeriodo)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("erro ao ler pasta de XMLs %q: %w", pastaPeriodo, err)
	}

	var nomesXML []string
	for _, item := range itensDir {
		if item.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(item.Name()), ".xml") {
			nomesXML = append(nomesXML, item.Name())
		}
	}
	if len(nomesXML) == 0 {
		return nil, nil
	}

	// Ordenação pelo nome garante divisão determinística.
	slices.Sort(nomesXML)

	var lotes []lotePartes
	loteAtual := lotePartes{tamanhoEstZip: overheadBaseZip}

	for _, nome := range nomesXML {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		entrada, err := prepararEntrada(filepath.Join(pastaPeriodo, nome), nome)
		if err != nil {
			return nil, err
		}

		if overheadBaseZip+entrada.custoNoZip > c.orcamentoBytes {
			return nil, fmt.Errorf(
				"arquivo XML %q excede sozinho o orçamento por e-mail (%d bytes estimados > %d bytes permitidos)",
				nome, overheadBaseZip+entrada.custoNoZip, c.orcamentoBytes,
			)
		}

		if len(loteAtual.entradas) > 0 && loteAtual.tamanhoEstZip+entrada.custoNoZip > c.orcamentoBytes {
			lotes = append(lotes, loteAtual)
			loteAtual = lotePartes{tamanhoEstZip: overheadBaseZip}
		}

		loteAtual.entradas = append(loteAtual.entradas, entrada)
		loteAtual.tamanhoEstZip += entrada.custoNoZip
		if entrada.categoria == CategoriaCancelada {
			loteAtual.qtdCanceladas++
		} else {
			loteAtual.qtdAutorizadas++
		}
	}

	if len(loteAtual.entradas) > 0 {
		lotes = append(lotes, loteAtual)
	}

	if err := os.MkdirAll(destino, 0o755); err != nil {
		return nil, fmt.Errorf("erro ao criar pasta de destino dos envios %q: %w", destino, err)
	}

	totalPartes := len(lotes)
	partes := make([]Parte, 0, totalPartes)
	var criados []string
	limparEmErro := true
	defer func() {
		if limparEmErro {
			for _, p := range criados {
				_ = os.Remove(p)
			}
		}
	}()

	for i, lote := range lotes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		numParte := i + 1
		nomeZip := NomeArquivoParte(c.numeroPDV, periodo.AAAAMM(), numParte, totalPartes)
		caminhoZip := filepath.Join(destino, nomeZip)

		tamanhoReal, err := gravarZipRaw(caminhoZip, lote.entradas)
		if err != nil {
			return nil, fmt.Errorf("erro ao gerar %q: %w", nomeZip, err)
		}
		criados = append(criados, caminhoZip)

		partes = append(partes, Parte{
			Numero:         numParte,
			TotalPartes:    totalPartes,
			Caminho:        caminhoZip,
			NomeArquivo:    nomeZip,
			QtdXMLs:        len(lote.entradas),
			QtdAutorizadas: lote.qtdAutorizadas,
			QtdCanceladas:  lote.qtdCanceladas,
			TamanhoBytes:   tamanhoReal,
		})
	}

	limparEmErro = false
	return partes, nil
}

func prepararEntrada(caminhoCompleto, nomeArquivo string) (entradaComprimida, error) {
	info, err := os.Stat(caminhoCompleto)
	if err != nil {
		return entradaComprimida{}, fmt.Errorf("erro ao consultar metadados de %q: %w", caminhoCompleto, err)
	}

	original, err := os.ReadFile(caminhoCompleto)
	if err != nil {
		return entradaComprimida{}, fmt.Errorf("erro ao ler XML %q: %w", caminhoCompleto, err)
	}

	var buf bytes.Buffer
	fw, err := flate.NewWriter(&buf, flate.DefaultCompression)
	if err != nil {
		return entradaComprimida{}, fmt.Errorf("erro ao inicializar compressor flate: %w", err)
	}
	if _, err := fw.Write(original); err != nil {
		_ = fw.Close()
		return entradaComprimida{}, fmt.Errorf("erro ao comprimir XML %q: %w", nomeArquivo, err)
	}
	if err := fw.Close(); err != nil {
		return entradaComprimida{}, fmt.Errorf("erro ao finalizar compressão de %q: %w", nomeArquivo, err)
	}

	categoria := ClassificarArquivoXML(nomeArquivo)
	caminhoInterno := categoria + "/" + nomeArquivo
	comprimido := buf.Bytes()
	custoNoZip := int64(len(comprimido)) + overheadPorEntrada + int64(2*len(caminhoInterno))

	return entradaComprimida{
		nomeOriginal:    nomeArquivo,
		categoria:       categoria,
		caminhoInterno:  caminhoInterno,
		dadosComprimido: comprimido,
		crc32:           crc32.ChecksumIEEE(original),
		tamanhoOriginal: uint64(len(original)),
		modTime:         info.ModTime(),
		custoNoZip:      custoNoZip,
	}, nil
}

func gravarZipRaw(caminhoDestino string, entradas []entradaComprimida) (int64, error) {
	arq, err := os.Create(caminhoDestino)
	if err != nil {
		return 0, err
	}

	zw := zip.NewWriter(arq)
	for _, e := range entradas {
		hdr := &zip.FileHeader{
			Name:               e.caminhoInterno,
			Method:             zip.Deflate,
			CRC32:              e.crc32,
			CompressedSize64:   uint64(len(e.dadosComprimido)),
			UncompressedSize64: e.tamanhoOriginal,
			Modified:           e.modTime,
		}
		w, err := zw.CreateRaw(hdr)
		if err != nil {
			_ = zw.Close()
			_ = arq.Close()
			return 0, err
		}
		if _, err := io.Copy(w, bytes.NewReader(e.dadosComprimido)); err != nil {
			_ = zw.Close()
			_ = arq.Close()
			return 0, err
		}
	}

	if err := zw.Close(); err != nil {
		_ = arq.Close()
		return 0, err
	}
	if err := arq.Sync(); err != nil {
		_ = arq.Close()
		return 0, err
	}
	info, err := arq.Stat()
	if err != nil {
		_ = arq.Close()
		return 0, err
	}
	if err := arq.Close(); err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// FakeColetor é uma implementação em memória de Coletor para uso em testes de etapas seguintes.
type FakeColetor struct {
	Partes   []Parte
	Err      error
	Chamadas []scheduler.Periodo
}

// GerarPartes registra o período solicitado e devolve as partes ou erro configurados no fake.
func (f *FakeColetor) GerarPartes(ctx context.Context, periodo scheduler.Periodo, destino string) ([]Parte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	f.Chamadas = append(f.Chamadas, periodo)
	if f.Err != nil {
		return nil, f.Err
	}
	if len(f.Partes) == 0 {
		return nil, nil
	}
	copia := make([]Parte, len(f.Partes))
	copy(copia, f.Partes)
	return copia, nil
}

package xmls

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"acw-agentes/internal/mailer/scheduler"
)

func lerConteudoZip(t *testing.T, caminhoZip string) map[string][]byte {
	t.Helper()
	r, err := zip.OpenReader(caminhoZip)
	if err != nil {
		t.Fatalf("erro ao abrir zip %q: %v", caminhoZip, err)
	}
	defer r.Close()

	arquivos := make(map[string][]byte, len(r.File))
	for _, f := range r.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("erro ao abrir entrada %q em %q: %v", f.Name, caminhoZip, err)
		}
		dados, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("erro ao ler entrada %q em %q: %v", f.Name, caminhoZip, err)
		}
		arquivos[f.Name] = dados
	}
	return arquivos
}

// gerarPayloadIncompressivel gera um XML com conteúdo pseudo-aleatório determinístico
// para controlar com precisão o tamanho comprimido nos testes de divisão em partes.
func gerarPayloadIncompressivel(semente string, tamanho int) []byte {
	var buf bytes.Buffer
	buf.WriteString("<nfeProc><dados>")
	bloco := sha256.Sum256([]byte(semente))
	for buf.Len() < tamanho {
		buf.WriteString(hex.EncodeToString(bloco[:]))
		bloco = sha256.Sum256(bloco[:])
	}
	buf.WriteString("</dados></nfeProc>")
	return buf.Bytes()
}

func TestClassificarArquivoXML(t *testing.T) {
	casos := []struct {
		nome     string
		esperado string
	}{
		{"35261160661959000108651020000000011958544326-nfe.xml", CategoriaAutorizada},
		{"35261160661959000108651020000000011958544326-NFE.XML", CategoriaAutorizada},
		{"1101113526116066195900010865102000000001195854432601-procEventoNFe.xml", CategoriaCancelada},
		{"1101123526116066195900010865102000000001195854432601-PROCEVENTONFE.XML", CategoriaCancelada},
		{"1101103526116066195900010865102000000001195854432601-procEventoNFe.xml", CategoriaAutorizada},
	}

	for _, tc := range casos {
		if got := ClassificarArquivoXML(tc.nome); got != tc.esperado {
			t.Errorf("ClassificarArquivoXML(%q) = %q, esperado %q", tc.nome, got, tc.esperado)
		}
	}
}

func TestCalcularOrcamentoENomeArquivoParte(t *testing.T) {
	orc20 := CalcularOrcamentoBytes(20)
	// (20*1024*1024 - 100*1024) / 1.37 ~= 15.232.934 bytes (~14,5 MB)
	if orc20 < 15_000_000 || orc20 > 15_500_000 {
		t.Errorf("orcamento 20MB inesperado: %d bytes", orc20)
	}
	if CalcularOrcamentoBytes(0) != 0 {
		t.Error("orcamento para 0 MB deveria ser 0")
	}

	if got := NomeArquivoParte("01", "202611", 1, 1); got != "NFCe_PDV01_202611.zip" {
		t.Errorf("nome parte única = %q", got)
	}
	if got := NomeArquivoParte("01", "202611", 2, 3); got != "NFCe_PDV01_202611_parte2de3.zip" {
		t.Errorf("nome múltiplas partes = %q", got)
	}
}

func TestGerarPartesPastaInexistenteEVazia(t *testing.T) {
	raizXML := t.TempDir()
	destino := filepath.Join(t.TempDir(), "envios")
	coletor, err := NovoColetorFS(raizXML, "01", 20)
	if err != nil {
		t.Fatalf("erro ao criar coletor: %v", err)
	}

	periodo := scheduler.Periodo{Ano: 2026, Mes: time.November}

	// Pasta do mês não existe.
	partes, err := coletor.GerarPartes(context.Background(), periodo, destino)
	if err != nil {
		t.Fatalf("erro inesperado para pasta inexistente: %v", err)
	}
	if len(partes) != 0 {
		t.Fatalf("esperava 0 partes, obteve %d", len(partes))
	}

	// Pasta existe, mas contém apenas subpasta e arquivo .txt (nenhum .xml).
	pastaMes := filepath.Join(raizXML, "202611")
	if err := os.MkdirAll(filepath.Join(pastaMes, "subpasta"), 0o755); err != nil {
		t.Fatalf("erro ao criar subpasta: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pastaMes, "leia-me.txt"), []byte("ignorar"), 0o600); err != nil {
		t.Fatalf("erro ao criar txt: %v", err)
	}

	partes, err = coletor.GerarPartes(context.Background(), periodo, destino)
	if err != nil {
		t.Fatalf("erro inesperado para pasta sem XMLs: %v", err)
	}
	if len(partes) != 0 {
		t.Fatalf("esperava 0 partes sem XMLs, obteve %d", len(partes))
	}
}

func TestGerarPartesUnicoZipClassificacaoEIntegridade(t *testing.T) {
	raizXML := t.TempDir()
	pastaMes := filepath.Join(raizXML, "202611")
	if err := os.MkdirAll(pastaMes, 0o755); err != nil {
		t.Fatalf("erro ao criar pasta do mês: %v", err)
	}

	originais := map[string][]byte{
		"35261160661959000108651020000000011958544326-nfe.xml":                    []byte("<nfeProc>nota 1 cancelada</nfeProc>"),
		"35261160661959000108651040000000031773841798-nfe.xml":                    []byte("<nfeProc>nota 3 autorizada</nfeProc>"),
		"1101113526116066195900010865102000000001195854432601-procEventoNFe.xml": []byte("<procEventoNFe>cancelamento 1</procEventoNFe>"),
	}
	for nome, dados := range originais {
		if err := os.WriteFile(filepath.Join(pastaMes, nome), dados, 0o600); err != nil {
			t.Fatalf("erro ao gravar %s: %v", nome, err)
		}
	}
	// Arquivo não-XML deve ser ignorado.
	_ = os.WriteFile(filepath.Join(pastaMes, "obs.txt"), []byte("ignorar"), 0o600)

	destino := filepath.Join(t.TempDir(), "envios", "202611")
	coletor, err := NovoColetorFS(raizXML, "01", 20)
	if err != nil {
		t.Fatalf("erro ao criar coletor: %v", err)
	}

	partes, err := coletor.GerarPartes(context.Background(), scheduler.Periodo{Ano: 2026, Mes: time.November}, destino)
	if err != nil {
		t.Fatalf("erro ao gerar partes: %v", err)
	}
	if len(partes) != 1 {
		t.Fatalf("esperava 1 parte, obteve %d", len(partes))
	}

	p := partes[0]
	if p.NomeArquivo != "NFCe_PDV01_202611.zip" {
		t.Errorf("NomeArquivo = %q, esperado NFCe_PDV01_202611.zip", p.NomeArquivo)
	}
	if p.Numero != 1 || p.TotalPartes != 1 || p.QtdXMLs != 3 || p.QtdAutorizadas != 2 || p.QtdCanceladas != 1 {
		t.Errorf("metadados da parte inesperados: %+v", p)
	}

	conteudoZip := lerConteudoZip(t, p.Caminho)
	if len(conteudoZip) != 3 {
		t.Fatalf("esperava 3 arquivos dentro do zip, obteve %d", len(conteudoZip))
	}

	esperados := map[string]string{
		"autorizadas/35261160661959000108651020000000011958544326-nfe.xml":                   "35261160661959000108651020000000011958544326-nfe.xml",
		"autorizadas/35261160661959000108651040000000031773841798-nfe.xml":                   "35261160661959000108651040000000031773841798-nfe.xml",
		"canceladas/1101113526116066195900010865102000000001195854432601-procEventoNFe.xml": "1101113526116066195900010865102000000001195854432601-procEventoNFe.xml",
	}
	for caminhoInterno, nomeOriginal := range esperados {
		got, ok := conteudoZip[caminhoInterno]
		if !ok {
			t.Errorf("entrada %q não encontrada no zip", caminhoInterno)
			continue
		}
		if !bytes.Equal(got, originais[nomeOriginal]) {
			t.Errorf("conteúdo de %q diverge do original", caminhoInterno)
		}
	}
}

func TestGerarPartesDivisaoEmMultiplosZipsELimiteExato(t *testing.T) {
	raizXML := t.TempDir()
	pastaMes := filepath.Join(raizXML, "202611")
	if err := os.MkdirAll(pastaMes, 0o755); err != nil {
		t.Fatalf("erro ao criar pasta: %v", err)
	}

	// Cria 5 XMLs com conteúdo praticamente incompressível (~3 KB cada após flate).
	originais := make(map[string][]byte, 5)
	for i := 1; i <= 5; i++ {
		nome := fmt.Sprintf("352611000000000000006500100000000%d-nfe.xml", i)
		dados := gerarPayloadIncompressivel(nome, 4096)
		originais[nome] = dados
		if err := os.WriteFile(filepath.Join(pastaMes, nome), dados, 0o600); err != nil {
			t.Fatalf("erro ao gravar %s: %v", nome, err)
		}
	}

	// Mede exatamente 2 arquivos para definir orçamento onde cabem 2 arquivos por zip (2 + 2 + 1 = 3 partes).
	e1, err := prepararEntrada(filepath.Join(pastaMes, "3526110000000000000065001000000001-nfe.xml"), "3526110000000000000065001000000001-nfe.xml")
	if err != nil {
		t.Fatalf("erro ao medir entrada 1: %v", err)
	}
	e2, err := prepararEntrada(filepath.Join(pastaMes, "3526110000000000000065001000000002-nfe.xml"), "3526110000000000000065001000000002-nfe.xml")
	if err != nil {
		t.Fatalf("erro ao medir entrada 2: %v", err)
	}
	orcamentoExatoDois := overheadBaseZip + e1.custoNoZip + e2.custoNoZip + 128

	destino := filepath.Join(t.TempDir(), "envios", "202611")
	coletor, err := NovoColetorFSComOrcamento(raizXML, "07", orcamentoExatoDois)
	if err != nil {
		t.Fatalf("erro ao criar coletor: %v", err)
	}

	partes, err := coletor.GerarPartes(context.Background(), scheduler.Periodo{Ano: 2026, Mes: time.November}, destino)
	if err != nil {
		t.Fatalf("erro ao gerar partes: %v", err)
	}
	if len(partes) != 3 {
		t.Fatalf("esperava 3 partes (2+2+1), obteve %d: %+v", len(partes), partes)
	}

	recuperados := make(map[string][]byte)
	for i, p := range partes {
		esperadoNome := fmt.Sprintf("NFCe_PDV07_202611_parte%dde3.zip", i+1)
		if p.NomeArquivo != esperadoNome || p.Numero != i+1 || p.TotalPartes != 3 {
			t.Errorf("parte[%d] metadados inesperados: %+v", i, p)
		}
		if p.TamanhoBytes > orcamentoExatoDois {
			t.Errorf("parte[%d] excedeu orçamento: %d > %d", i, p.TamanhoBytes, orcamentoExatoDois)
		}
		for k, v := range lerConteudoZip(t, p.Caminho) {
			nome := strings.TrimPrefix(k, CategoriaAutorizada+"/")
			recuperados[nome] = v
		}
	}

	if len(recuperados) != len(originais) {
		t.Fatalf("total recuperado = %d, esperado %d", len(recuperados), len(originais))
	}
	for nome, dados := range originais {
		if !bytes.Equal(recuperados[nome], dados) {
			t.Errorf("conteúdo recuperado diverge para %s", nome)
		}
	}
}

func TestGerarPartesArquivoMaiorQueOrcamentoRetornaErro(t *testing.T) {
	raizXML := t.TempDir()
	pastaMes := filepath.Join(raizXML, "202611")
	if err := os.MkdirAll(pastaMes, 0o755); err != nil {
		t.Fatalf("erro ao criar pasta: %v", err)
	}

	nome := "3526110000000000000065001000000001-nfe.xml"
	if err := os.WriteFile(filepath.Join(pastaMes, nome), gerarPayloadIncompressivel(nome, 8192), 0o600); err != nil {
		t.Fatalf("erro ao gravar XML grande: %v", err)
	}

	coletor, err := NovoColetorFSComOrcamento(raizXML, "01", 1024)
	if err != nil {
		t.Fatalf("erro ao criar coletor: %v", err)
	}

	_, err = coletor.GerarPartes(context.Background(), scheduler.Periodo{Ano: 2026, Mes: time.November}, filepath.Join(t.TempDir(), "envios"))
	if err == nil || !strings.Contains(err.Error(), "excede sozinho o orçamento") {
		t.Fatalf("esperava erro de arquivo maior que o orçamento, obteve: %v", err)
	}
}

func TestGerarPartesContextoCancelado(t *testing.T) {
	coletor, err := NovoColetorFS(t.TempDir(), "01", 20)
	if err != nil {
		t.Fatalf("erro ao criar coletor: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = coletor.GerarPartes(ctx, scheduler.Periodo{Ano: 2026, Mes: time.November}, t.TempDir())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("esperava context.Canceled, obteve %v", err)
	}
}

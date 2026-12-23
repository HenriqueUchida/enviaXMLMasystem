package state

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStoreCarregarInexistenteRetornaEstadoVazio(t *testing.T) {
	store := NovoStore(CaminhoPadrao(t.TempDir()))

	est, err := store.Carregar()
	if err != nil {
		t.Fatalf("erro inesperado: %v", err)
	}
	if est.PeriodosEnviados == nil || est.EnviosEmAndamento == nil {
		t.Fatal("mapas do estado inicial deveriam estar inicializados")
	}
	if est.UltimaChecagemDiaria != "" || est.UltimoEmail != nil || est.UltimoAlertaContingencia != nil {
		t.Errorf("estado inicial deveria estar vazio: %+v", est)
	}
}

func TestStoreSalvarECarregarAtomico(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "dados")
	store := NovoStore(CaminhoPadrao(dir))
	loc := time.FixedZone("BRT", -3*3600)

	t1 := time.Date(2026, 12, 1, 7, 0, 0, 0, loc)
	t2 := time.Date(2026, 12, 1, 8, 5, 0, 0, loc)

	est := NovoEstado()
	est.MarcarChecagemDiaria(t1)
	est.RegistrarAlertaContingencia(t1)
	est.IniciarEnvioParcial("202611", 3, 150, filepath.Join(dir, "envios", "202611"), []ParteParcial{
		{Numero: 1, NomeArquivo: "NFCe_PDV01_202611_parte1de3.zip", QtdXMLs: 50},
		{Numero: 2, NomeArquivo: "NFCe_PDV01_202611_parte2de3.zip", QtdXMLs: 50},
		{Numero: 3, NomeArquivo: "NFCe_PDV01_202611_parte3de3.zip", QtdXMLs: 50},
	}, t1)
	est.MarcarParteEnviada("202611", 2, 3, 150, filepath.Join(dir, "envios", "202611"), t1)
	est.MarcarParteEnviada("202611", 1, 3, 150, filepath.Join(dir, "envios", "202611"), t2)
	est.MarcarParteEnviada("202611", 1, 3, 150, filepath.Join(dir, "envios", "202611"), t2) // duplicata ignorada
	est.RegistrarEmailEnviado(RegistroEmail{
		EnviadoEm:     t2,
		Tipo:          TipoEmailEnvioMensal,
		Periodo:       "202611",
		Destinatarios: []string{"contador@escritorio.com.br"},
		Resumo:        "Parte 1 de 3",
	})

	if err := store.Salvar(est); err != nil {
		t.Fatalf("erro ao salvar estado (1ª gravação): %v", err)
	}

	// Sobrescreve o arquivo já existente para validar substituição atômica no Windows.
	est.ConcluirPeriodo("202610", 1, 80, false, false, t1)
	if err := store.Salvar(est); err != nil {
		t.Fatalf("erro ao salvar estado (2ª gravação): %v", err)
	}

	// Garante que nenhum arquivo temporário residual permaneceu na pasta.
	entradas, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("erro ao listar pasta de dados: %v", err)
	}
	for _, entrada := range entradas {
		if strings.HasSuffix(entrada.Name(), ".tmp") {
			t.Errorf("arquivo temporário residual encontrado: %s", entrada.Name())
		}
	}

	recarregado, err := store.Carregar()
	if err != nil {
		t.Fatalf("erro ao recarregar estado: %v", err)
	}

	if !recarregado.ChecagemDiariaFeitaEm(t1) {
		t.Errorf("ChecagemDiariaFeitaEm(%v) = false, esperado true", t1)
	}
	if recarregado.ChecagemDiariaFeitaEm(t1.AddDate(0, 0, 1)) {
		t.Errorf("ChecagemDiariaFeitaEm(dia seguinte) = true, esperado false")
	}
	if recarregado.UltimoAlertaContingencia == nil || !recarregado.UltimoAlertaContingencia.Equal(t1) {
		t.Errorf("UltimoAlertaContingencia = %v, esperado %v", recarregado.UltimoAlertaContingencia, t1)
	}
	if !recarregado.PeriodoJaEnviado("202610") {
		t.Errorf("período 202610 deveria constar como enviado")
	}
	if recarregado.PeriodoJaEnviado("202611") {
		t.Errorf("período 202611 ainda não deveria constar como concluído")
	}

	parcial, ok := recarregado.EnviosEmAndamento["202611"]
	if !ok {
		t.Fatalf("envio parcial de 202611 não encontrado")
	}
	if !slices.Equal(parcial.PartesEnviadas, []int{1, 2}) {
		t.Errorf("PartesEnviadas = %v, esperado [1 2]", parcial.PartesEnviadas)
	}
	if len(parcial.Partes) != 3 || parcial.Partes[1].NomeArquivo != "NFCe_PDV01_202611_parte2de3.zip" {
		t.Errorf("Partes persistidas inesperadas: %+v", parcial.Partes)
	}
	if !recarregado.ParteJaEnviada("202611", 1) || !recarregado.ParteJaEnviada("202611", 2) || recarregado.ParteJaEnviada("202611", 3) {
		t.Errorf("estado de ParteJaEnviada incorreto para 202611")
	}
	if !parcial.IniciadoEm.Equal(t1) || !parcial.AtualizadoEm.Equal(t2) {
		t.Errorf("timestamps do envio parcial incorretos: iniciado=%v atualizado=%v", parcial.IniciadoEm, parcial.AtualizadoEm)
	}
	if recarregado.UltimoEmail == nil || recarregado.UltimoEmail.Tipo != TipoEmailEnvioMensal || recarregado.UltimoEmail.Periodo != "202611" {
		t.Errorf("UltimoEmail inesperado: %+v", recarregado.UltimoEmail)
	}

	// Conclui 202611 e verifica limpeza de EnviosEmAndamento e retorno de UltimoPeriodoEnviado.
	recarregado.ConcluirPeriodo("202611", 3, 150, false, true, t2)
	if _, aindaParcial := recarregado.EnviosEmAndamento["202611"]; aindaParcial {
		t.Errorf("envio parcial de 202611 deveria ter sido removido após conclusão")
	}

	ultimoPeriodo, ultimoEnvio, existe := recarregado.UltimoPeriodoEnviado()
	if !existe || ultimoPeriodo != "202611" || !ultimoEnvio.Manual || ultimoEnvio.TotalXMLs != 150 {
		t.Errorf("UltimoPeriodoEnviado = (%q, %+v, %t), esperado 202611 manual com 150 XMLs", ultimoPeriodo, ultimoEnvio, existe)
	}
}

func TestStoreCarregarJSONCorrompidoRetornaErro(t *testing.T) {
	caminho := CaminhoPadrao(t.TempDir())
	if err := os.WriteFile(caminho, []byte("{json-invalido"), 0o600); err != nil {
		t.Fatalf("erro ao criar arquivo corrompido: %v", err)
	}

	store := NovoStore(caminho)
	if _, err := store.Carregar(); err == nil {
		t.Fatal("esperava erro ao carregar JSON corrompido")
	}
}

func TestStoreErrosValidacao(t *testing.T) {
	storeVazio := NovoStore("")
	if _, err := storeVazio.Carregar(); err == nil {
		t.Error("esperava erro ao carregar com caminho vazio")
	}
	if err := storeVazio.Salvar(NovoEstado()); err == nil {
		t.Error("esperava erro ao salvar com caminho vazio")
	}

	store := NovoStore(CaminhoPadrao(t.TempDir()))
	if err := store.Salvar(nil); err == nil {
		t.Error("esperava erro ao salvar estado nulo")
	}
}

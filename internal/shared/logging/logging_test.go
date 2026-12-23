package logging

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNovoLoggerGravaEmArquivoEConsole(t *testing.T) {
	pastaLogs := CaminhoPastaLogs(t.TempDir())
	var console bytes.Buffer

	logger, closer, err := Novo(Opcoes{
		PastaLogs: pastaLogs,
		Nivel:     slog.LevelInfo,
		Console:   &console,
	})
	if err != nil {
		t.Fatalf("erro ao criar logger: %v", err)
	}

	logger.Debug("mensagem debug ignorada")
	logger.Info("rotina iniciada", "pdv", "01", "etapa", 3)
	logger.Warn("contingencia pendente", "quantidade", 2)

	if err := closer.Close(); err != nil {
		t.Fatalf("erro ao fechar logger: %v", err)
	}

	caminhoArquivo := filepath.Join(pastaLogs, NomeArquivoPadrao)
	conteudoBytes, err := os.ReadFile(caminhoArquivo)
	if err != nil {
		t.Fatalf("erro ao ler arquivo de log %q: %v", caminhoArquivo, err)
	}
	conteudoArquivo := string(conteudoBytes)
	conteudoConsole := console.String()

	for _, texto := range []string{
		`msg="rotina iniciada"`,
		`pdv=01`,
		`etapa=3`,
		`msg="contingencia pendente"`,
		`quantidade=2`,
	} {
		if !strings.Contains(conteudoArquivo, texto) {
			t.Errorf("arquivo de log não contém %q; conteúdo:\n%s", texto, conteudoArquivo)
		}
		if !strings.Contains(conteudoConsole, texto) {
			t.Errorf("saída de console não contém %q; conteúdo:\n%s", texto, conteudoConsole)
		}
	}

	if strings.Contains(conteudoArquivo, "mensagem debug ignorada") {
		t.Errorf("mensagem debug não deveria ter sido gravada no nível Info")
	}
}

func TestNovoLoggerSomenteArquivo(t *testing.T) {
	pastaLogs := filepath.Join(t.TempDir(), "meus-logs")

	logger, closer, err := Novo(Opcoes{
		PastaLogs:   pastaLogs,
		NomeArquivo: "teste.log",
	})
	if err != nil {
		t.Fatalf("erro ao criar logger: %v", err)
	}

	logger.Error("falha simulada", "codigo", 500)

	if err := closer.Close(); err != nil {
		t.Fatalf("erro ao fechar logger: %v", err)
	}

	dados, err := os.ReadFile(filepath.Join(pastaLogs, "teste.log"))
	if err != nil {
		t.Fatalf("erro ao ler arquivo de log: %v", err)
	}
	if !strings.Contains(string(dados), `msg="falha simulada"`) {
		t.Errorf("conteúdo inesperado no log: %s", string(dados))
	}
}

func TestNovoLoggerSemPastaRetornaErro(t *testing.T) {
	if _, _, err := Novo(Opcoes{}); err == nil {
		t.Fatal("esperava erro quando PastaLogs está vazia")
	}
}

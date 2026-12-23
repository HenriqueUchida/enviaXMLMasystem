package logging

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/natefinch/lumberjack.v2"
)

const (
	NomeArquivoPadrao  = "cpenviaxml.log"
	TamanhoMaxMBPadrao = 10
	MaxBackupsPadrao   = 5
	MaxDiasPadrao      = 30
)

// Opcoes configura a inicialização do logger com rotação de arquivo.
type Opcoes struct {
	PastaLogs     string
	NomeArquivo   string
	Nivel         slog.Leveler
	Console       io.Writer
	TamanhoMaxMB  int
	MaxBackups    int
	MaxDias       int
	SemCompressao bool
}

// CaminhoPastaLogs retorna a subpasta padrão de logs dentro da pasta de dados.
func CaminhoPastaLogs(pastaDados string) string {
	return filepath.Join(pastaDados, "logs")
}

// Novo cria um *slog.Logger gravando em arquivo rotacionado (e opcionalmente no console).
// O chamador deve encerrar o io.Closer retornado ao finalizar o programa.
func Novo(opts Opcoes) (*slog.Logger, io.Closer, error) {
	pasta := strings.TrimSpace(opts.PastaLogs)
	if pasta == "" {
		return nil, nil, errors.New("pasta de logs não informada")
	}

	if err := os.MkdirAll(pasta, 0o755); err != nil {
		return nil, nil, fmt.Errorf("erro ao criar pasta de logs %q: %w", pasta, err)
	}

	nomeArquivo := strings.TrimSpace(opts.NomeArquivo)
	if nomeArquivo == "" {
		nomeArquivo = NomeArquivoPadrao
	}

	tamanhoMaxMB := opts.TamanhoMaxMB
	if tamanhoMaxMB <= 0 {
		tamanhoMaxMB = TamanhoMaxMBPadrao
	}

	maxBackups := opts.MaxBackups
	if maxBackups <= 0 {
		maxBackups = MaxBackupsPadrao
	}

	maxDias := opts.MaxDias
	if maxDias <= 0 {
		maxDias = MaxDiasPadrao
	}

	nivel := opts.Nivel
	if nivel == nil {
		nivel = slog.LevelInfo
	}

	rotator := &lumberjack.Logger{
		Filename:   filepath.Join(pasta, nomeArquivo),
		MaxSize:    tamanhoMaxMB,
		MaxBackups: maxBackups,
		MaxAge:     maxDias,
		LocalTime:  true,
		Compress:   !opts.SemCompressao,
	}

	var destino io.Writer = rotator
	if opts.Console != nil {
		destino = io.MultiWriter(rotator, opts.Console)
	}

	handler := slog.NewTextHandler(destino, &slog.HandlerOptions{
		Level: nivel,
	})

	return slog.New(handler), rotator, nil
}

//go:build windows

package ui

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	caminhoRegRun   = `Software\Microsoft\Windows\CurrentVersion\Run`
	nomeValorRegRun = "CPEnviaXML"
)

// AutostartAtivo verifica se o CPEnviaXML está registrado para abrir ao iniciar o Windows.
func AutostartAtivo() (bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, caminhoRegRun, registry.QUERY_VALUE)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("erro ao consultar inicialização do Windows: %w", err)
	}
	defer k.Close()

	val, _, err := k.GetStringValue(nomeValorRegRun)
	if err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("erro ao ler chave de inicialização: %w", err)
	}
	return strings.TrimSpace(val) != "", nil
}

// DefinirAutostart ativa ou desativa a abertura automática do CPEnviaXML no login do Windows.
func DefinirAutostart(ativo bool, caminhoConfig string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, caminhoRegRun, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("erro ao abrir chave de inicialização do Windows: %w", err)
	}
	defer k.Close()

	if !ativo {
		if err := k.DeleteValue(nomeValorRegRun); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("erro ao remover inicialização automática: %w", err)
		}
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("não foi possível obter caminho do executável: %w", err)
	}

	comando := fmt.Sprintf(`"%s"`, exe)
	caminhoConfig = strings.TrimSpace(caminhoConfig)
	if caminhoConfig != "" {
		comando = fmt.Sprintf(`"%s" --config "%s"`, exe, caminhoConfig)
	}

	if err := k.SetStringValue(nomeValorRegRun, comando); err != nil {
		return fmt.Errorf("erro ao gravar inicialização automática no Registro: %w", err)
	}
	return nil
}

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"acw-agentes/internal/shared/config"
	"acw-agentes/internal/shared/secret"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

type depsCLI struct {
	lerSenha func(prompt string, out io.Writer) (string, error)
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runComDeps(args, stdout, stderr, depsCLI{
		lerSenha: lerSenhaConsole,
	})
}

func runComDeps(args []string, stdout, stderr io.Writer, deps depsCLI) int {
	if len(args) == 0 {
		return executarBandeja(nil, stdout, stderr)
	}

	switch args[0] {
	case "-h", "--help", "help":
		imprimirUso(stdout)
		return exitOK
	case "run":
		return executarRun(args[1:], stdout, stderr)
	case "set-senha":
		return executarSetSenha(args[1:], stdout, stderr, deps)
	default:
		if strings.HasPrefix(args[0], "-") {
			return executarBandeja(args, stdout, stderr)
		}
		fmt.Fprintf(stderr, "Subcomando desconhecido: %q\n\n", args[0])
		imprimirUso(stderr)
		return exitUsage
	}
}

func executarBandeja(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("CPEnviaXML", flag.ContinueOnError)
	fs.SetOutput(stderr)

	caminhoConfig := fs.String("config", "", "caminho do arquivo config.yaml (padrão: ao lado do executável)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			imprimirUso(stdout)
			return exitOK
		}
		return exitUsage
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "Argumentos inesperados: %s\n\n", strings.Join(fs.Args(), " "))
		imprimirUso(stderr)
		return exitUsage
	}

	if *caminhoConfig != "" {
		fmt.Fprintf(stdout, "Modo bandeja ainda não implementado (config=%q).\n", *caminhoConfig)
		return exitOK
	}

	fmt.Fprintln(stdout, "Modo bandeja ainda não implementado.")
	return exitOK
}

func executarRun(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	umaVez := fs.Bool("uma-vez", false, "executa uma única rodada e encerra")
	caminhoConfig := fs.String("config", "", "caminho do arquivo config.yaml (padrão: ao lado do executável)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "Argumentos inesperados em 'run': %s\n", strings.Join(fs.Args(), " "))
		return exitUsage
	}

	caminho, err := config.ResolverCaminho(*caminhoConfig)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao localizar configuração: %v\n", err)
		return exitError
	}

	cfg, err := config.Carregar(caminho)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao carregar configuração (%s): %v\n", caminho, err)
		return exitError
	}

	fmt.Fprintf(stdout, "Configuração carregada (PDV %s - %s). Rotina 'run' ainda não implementada (uma-vez=%t).\n",
		cfg.PDV.Numero, cfg.PDV.RazaoSocial, *umaVez)
	return exitOK
}

func executarSetSenha(args []string, stdout, stderr io.Writer, deps depsCLI) int {
	fs := flag.NewFlagSet("set-senha", flag.ContinueOnError)
	fs.SetOutput(stderr)

	caminhoConfig := fs.String("config", "", "caminho do arquivo config.yaml (padrão: ao lado do executável)")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitUsage
	}

	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "Uso: CPEnviaXML set-senha [--config <arquivo>] smtp")
		return exitUsage
	}

	alvo := fs.Arg(0)
	if alvo != "smtp" {
		fmt.Fprintf(stderr, "Alvo inválido para 'set-senha': %q (use 'smtp')\n", alvo)
		return exitUsage
	}

	caminho, err := config.ResolverCaminho(*caminhoConfig)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao localizar configuração: %v\n", err)
		return exitError
	}

	if _, err := config.Carregar(caminho); err != nil {
		fmt.Fprintf(stderr, "Erro ao carregar configuração (%s): %v\n", caminho, err)
		return exitError
	}

	senha, err := deps.lerSenha("Digite a senha SMTP: ", stdout)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao ler senha: %v\n", err)
		return exitError
	}
	if senha == "" {
		fmt.Fprintln(stderr, "A senha não pode ser vazia.")
		return exitError
	}

	confirmacao, err := deps.lerSenha("Confirme a senha SMTP: ", stdout)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao ler confirmação da senha: %v\n", err)
		return exitError
	}
	if senha != confirmacao {
		fmt.Fprintln(stderr, "As senhas informadas não conferem.")
		return exitError
	}

	cifrada, err := secret.Cifrar(senha)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao cifrar senha: %v\n", err)
		return exitError
	}

	if err := config.AtualizarSenhaSMTP(caminho, cifrada); err != nil {
		fmt.Fprintf(stderr, "Erro ao salvar senha cifrada em %s: %v\n", caminho, err)
		return exitError
	}

	fmt.Fprintf(stdout, "Senha SMTP cifrada e salva com sucesso em %s.\n", caminho)
	return exitOK
}

func imprimirUso(w io.Writer) {
	fmt.Fprintln(w, "CPEnviaXML - Checagem de contingência e envio mensal de XMLs NFC-e")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Uso:")
	fmt.Fprintln(w, "  CPEnviaXML [--config <arquivo>]")
	fmt.Fprintln(w, "      Inicia minimizado na bandeja do Windows (modo padrão).")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  CPEnviaXML run [--uma-vez] [--config <arquivo>]")
	fmt.Fprintln(w, "      Executa o ciclo em console para depuração.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  CPEnviaXML set-senha [--config <arquivo>] smtp")
	fmt.Fprintln(w, "      Cifra (DPAPI) e grava a senha SMTP no config.yaml.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  CPEnviaXML help | -h | --help")
	fmt.Fprintln(w, "      Exibe esta ajuda.")
}

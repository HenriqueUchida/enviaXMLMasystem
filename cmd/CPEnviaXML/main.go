package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"acw-agentes/internal/mailer/contingencia"
	"acw-agentes/internal/mailer/email"
	"acw-agentes/internal/mailer/job"
	"acw-agentes/internal/mailer/scheduler"
	"acw-agentes/internal/mailer/state"
	"acw-agentes/internal/mailer/ui"
	"acw-agentes/internal/mailer/xmls"
	"acw-agentes/internal/shared/config"
	"acw-agentes/internal/shared/logging"
	"acw-agentes/internal/shared/secret"
)

const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

type depsCLI struct {
	lerSenha        func(prompt string, out io.Writer) (string, error)
	criarMailer     func(cfg config.SMTPConfig) (email.Mailer, error)
	criarChecker    func(cfg config.FirebirdConfig) (contingencia.Checker, error)
	criarColetor    func(cfg *config.Config) (xmls.Coletor, error)
	executarBandeja func(opcoes ui.OpcoesApp) error
	clock           scheduler.Clock
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return runComDeps(args, stdout, stderr, depsPadrao())
}

func depsPadrao() depsCLI {
	return depsCLI{
		lerSenha: lerSenhaConsole,
		criarMailer: func(cfg config.SMTPConfig) (email.Mailer, error) {
			return email.NovoSMTPMailerComDPAPI(cfg, secret.Decifrar)
		},
		criarChecker: func(cfg config.FirebirdConfig) (contingencia.Checker, error) {
			return contingencia.NovoFirebirdChecker(cfg, "")
		},
		criarColetor: func(cfg *config.Config) (xmls.Coletor, error) {
			return xmls.NovoColetorFS(cfg.PDV.PastaXML, cfg.PDV.Numero, cfg.Envio.LimiteEmailMB)
		},
		executarBandeja: ui.ExecutarAppBandeja,
		clock:           scheduler.SistemaClock{},
	}
}

func preencherDepsPadrao(deps depsCLI) depsCLI {
	padrao := depsPadrao()
	if deps.lerSenha == nil {
		deps.lerSenha = padrao.lerSenha
	}
	if deps.criarMailer == nil {
		deps.criarMailer = padrao.criarMailer
	}
	if deps.criarChecker == nil {
		deps.criarChecker = padrao.criarChecker
	}
	if deps.criarColetor == nil {
		deps.criarColetor = padrao.criarColetor
	}
	if deps.executarBandeja == nil {
		deps.executarBandeja = padrao.executarBandeja
	}
	if deps.clock == nil {
		deps.clock = padrao.clock
	}
	return deps
}

func runComDeps(args []string, stdout, stderr io.Writer, deps depsCLI) int {
	deps = preencherDepsPadrao(deps)

	if len(args) == 0 {
		return executarBandeja(nil, stdout, stderr, deps)
	}

	switch args[0] {
	case "-h", "--help", "help":
		imprimirUso(stdout)
		return exitOK
	case "run":
		return executarRun(args[1:], stdout, stderr, deps)
	case "set-senha":
		return executarSetSenha(args[1:], stdout, stderr, deps)
	default:
		if strings.HasPrefix(args[0], "-") {
			return executarBandeja(args, stdout, stderr, deps)
		}
		fmt.Fprintf(stderr, "Subcomando desconhecido: %q\n\n", args[0])
		imprimirUso(stderr)
		return exitUsage
	}
}

type gerenciadorBandeja struct {
	mu            sync.Mutex
	caminhoConfig string
	deps          depsCLI

	cfg        *config.Config
	store      *state.Store
	runner     *job.Runner
	logCloser  io.Closer
	cancelLoop context.CancelFunc
	wgLoop     sync.WaitGroup
}

func (g *gerenciadorBandeja) iniciarComConfig(cfg *config.Config) error {
	g.pararAgendador()

	logger, closer, err := logging.Novo(logging.Opcoes{
		PastaLogs: logging.CaminhoPastaLogs(cfg.Servico.PastaDados),
	})
	if err != nil {
		return fmt.Errorf("erro ao inicializar logs: %w", err)
	}

	mailer, err := g.deps.criarMailer(cfg.SMTP)
	if err != nil {
		_ = closer.Close()
		return fmt.Errorf("erro ao inicializar cliente SMTP: %w", err)
	}

	checker, err := g.deps.criarChecker(cfg.Firebird)
	if err != nil {
		_ = closer.Close()
		return fmt.Errorf("erro ao inicializar Firebird: %w", err)
	}

	coletor, err := g.deps.criarColetor(cfg)
	if err != nil {
		_ = closer.Close()
		return fmt.Errorf("erro ao inicializar coletor de XMLs: %w", err)
	}

	store := state.NovoStore(state.CaminhoPadrao(cfg.Servico.PastaDados))
	runner, err := job.NovoRunner(job.Deps{
		Config:  cfg,
		Clock:   g.deps.clock,
		Checker: checker,
		Coletor: coletor,
		Mailer:  mailer,
		Store:   store,
		Logger:  logger,
	})
	if err != nil {
		_ = closer.Close()
		return fmt.Errorf("erro ao inicializar agendador: %w", err)
	}

	ctx, cancel := context.WithCancel(context.Background())

	g.mu.Lock()
	g.cfg = cfg
	g.store = store
	g.runner = runner
	g.logCloser = closer
	g.cancelLoop = cancel
	g.mu.Unlock()

	logger.Info("CPEnviaXML iniciado em modo bandeja",
		"pdv", cfg.PDV.Numero,
		"razao_social", cfg.PDV.RazaoSocial,
		"intervalo", cfg.Servico.IntervaloVerificacao.String(),
	)

	g.wgLoop.Add(1)
	go func() {
		defer g.wgLoop.Done()
		scheduler.ExecutarLoop(ctx, cfg.Servico.IntervaloVerificacao, runner.ExecutarCiclo)
	}()

	return nil
}

func (g *gerenciadorBandeja) pararAgendador() {
	g.mu.Lock()
	cancel := g.cancelLoop
	g.cancelLoop = nil
	g.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	g.wgLoop.Wait()

	g.mu.Lock()
	if g.logCloser != nil {
		_ = g.logCloser.Close()
		g.logCloser = nil
	}
	g.mu.Unlock()
}

func (g *gerenciadorBandeja) obterConfig() *config.Config {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.cfg
}

func (g *gerenciadorBandeja) obterEstado() (*state.Estado, error) {
	g.mu.Lock()
	store := g.store
	g.mu.Unlock()
	if store == nil {
		return state.NovoEstado(), nil
	}
	return store.Carregar()
}

func (g *gerenciadorBandeja) obterRunner() (*job.Runner, error) {
	g.mu.Lock()
	r := g.runner
	g.mu.Unlock()
	if r == nil {
		return nil, errors.New("serviço ainda não configurado (clique em ⚙ Configuração e informe os parâmetros e a senha SMTP)")
	}
	return r, nil
}

func (g *gerenciadorBandeja) salvarERecarregar(novaCfg *config.Config) error {
	if err := config.Salvar(g.caminhoConfig, novaCfg); err != nil {
		return err
	}
	recarregada, err := config.Carregar(g.caminhoConfig)
	if err != nil {
		return err
	}
	return g.iniciarComConfig(recarregada)
}

func localizarIconePadrao() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	candidato := filepath.Join(filepath.Dir(exe), "assets", "icon.ico")
	if _, err := os.Stat(candidato); err == nil {
		return candidato
	}
	return ""
}

func executarBandeja(args []string, stdout, stderr io.Writer, deps depsCLI) int {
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

	caminho, err := config.ResolverCaminho(*caminhoConfig)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao localizar configuração: %v\n", err)
		return exitError
	}

	ger := &gerenciadorBandeja{
		caminhoConfig: caminho,
		deps:          deps,
	}
	defer ger.pararAgendador()

	abrirConfigInicio := false
	if cfg, err := config.Carregar(caminho); err == nil {
		if errInit := ger.iniciarComConfig(cfg); errInit != nil {
			// Configuração existe mas faltam credenciais (ex.: senha SMTP ainda não gravada).
			ger.mu.Lock()
			ger.cfg = cfg
			ger.store = state.NovoStore(state.CaminhoPadrao(cfg.Servico.PastaDados))
			ger.mu.Unlock()
			abrirConfigInicio = true
		}
	} else {
		abrirConfigInicio = true
	}

	cfgFlagAutostart := strings.TrimSpace(*caminhoConfig)
	opcoes := ui.OpcoesApp{
		Versao:        ui.VersaoPadrao,
		CaminhoConfig: caminho,
		CaminhoIcone:  localizarIconePadrao(),
		ObterConfig:   ger.obterConfig,
		ObterEstado:   ger.obterEstado,
		ReenviarUltimo: func(ctx context.Context) (job.ResultadoEnvio, error) {
			r, err := ger.obterRunner()
			if err != nil {
				return job.ResultadoEnvio{}, err
			}
			return r.ReenviarUltimoPeriodo(ctx)
		},
		ReenviarPeriodo: func(ctx context.Context, periodo scheduler.Periodo) (job.ResultadoEnvio, error) {
			r, err := ger.obterRunner()
			if err != nil {
				return job.ResultadoEnvio{}, err
			}
			return r.ReenviarPeriodo(ctx, periodo)
		},
		SalvarConfig:   ger.salvarERecarregar,
		CifrarSenha:    secret.Cifrar,
		AutostartAtivo: ui.AutostartAtivo,
		DefinirAutostart: func(ativo bool) error {
			return ui.DefinirAutostart(ativo, cfgFlagAutostart)
		},
		AoEncerrar:        ger.pararAgendador,
		AbrirConfigInicio: abrirConfigInicio,
	}

	if err := deps.executarBandeja(opcoes); err != nil {
		fmt.Fprintf(stderr, "Erro no modo bandeja: %v\n", err)
		return exitError
	}
	return exitOK
}

func executarRun(args []string, stdout, stderr io.Writer, deps depsCLI) int {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(stderr)

	umaVez := fs.Bool("uma-vez", false, "executa uma única rodada e encerra")
	testeEmail := fs.Bool("teste-email", false, "envia um e-mail de teste SMTP para destinatarios.loja_suporte e encerra")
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

	mailer, err := deps.criarMailer(cfg.SMTP)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao inicializar cliente SMTP: %v\n", err)
		return exitError
	}

	if *testeEmail {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()

		msg := email.MontarTesteSMTP(cfg, deps.clock.Now())
		if err := mailer.Enviar(ctx, msg); err != nil {
			fmt.Fprintf(stderr, "Erro ao enviar e-mail de teste: %v\n", err)
			return exitError
		}
		fmt.Fprintf(stdout, "E-mail de teste enviado com sucesso para: %s\n", strings.Join(msg.Para, ", "))
		return exitOK
	}

	logger, closer, err := logging.Novo(logging.Opcoes{
		PastaLogs: logging.CaminhoPastaLogs(cfg.Servico.PastaDados),
		Console:   stdout,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao inicializar logs: %v\n", err)
		return exitError
	}
	defer func() {
		_ = closer.Close()
	}()

	checker, err := deps.criarChecker(cfg.Firebird)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao inicializar checagem Firebird: %v\n", err)
		return exitError
	}

	coletor, err := deps.criarColetor(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao inicializar coletor de XMLs: %v\n", err)
		return exitError
	}

	store := state.NovoStore(state.CaminhoPadrao(cfg.Servico.PastaDados))
	runner, err := job.NovoRunner(job.Deps{
		Config:  cfg,
		Clock:   deps.clock,
		Checker: checker,
		Coletor: coletor,
		Mailer:  mailer,
		Store:   store,
		Logger:  logger,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Erro ao inicializar runner: %v\n", err)
		return exitError
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	logger.Info("CPEnviaXML iniciado em modo console",
		"pdv", cfg.PDV.Numero,
		"razao_social", cfg.PDV.RazaoSocial,
		"uma_vez", *umaVez,
	)

	if *umaVez {
		runner.ExecutarCiclo(ctx)
		return exitOK
	}

	scheduler.ExecutarLoop(ctx, cfg.Servico.IntervaloVerificacao, runner.ExecutarCiclo)
	logger.Info("CPEnviaXML encerrado")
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
	fmt.Fprintln(w, "  CPEnviaXML run [--uma-vez] [--teste-email] [--config <arquivo>]")
	fmt.Fprintln(w, "      Executa o ciclo em console para depuração (ou envia e-mail de teste SMTP).")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  CPEnviaXML set-senha [--config <arquivo>] smtp")
	fmt.Fprintln(w, "      Cifra (DPAPI) e grava a senha SMTP no config.yaml.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "  CPEnviaXML help | -h | --help")
	fmt.Fprintln(w, "      Exibe esta ajuda.")
}

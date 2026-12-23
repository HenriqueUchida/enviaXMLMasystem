package email

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	mail "github.com/wneessen/go-mail"

	"acw-agentes/internal/shared/config"
)

const timeoutPadraoSMTP = 60 * time.Second

// Anexo descreve um arquivo em disco a ser anexado à mensagem.
type Anexo struct {
	Caminho     string
	NomeArquivo string
}

// Mensagem representa um e-mail pronto para envio.
type Mensagem struct {
	Para      []string
	Assunto   string
	CorpoHTML string
	Anexos    []Anexo
}

// Mailer define a interface de envio de e-mails para permitir testes sem servidor SMTP.
type Mailer interface {
	Enviar(ctx context.Context, msg Mensagem) error
}

// SMTPMailer envia e-mails usando github.com/wneessen/go-mail.
type SMTPMailer struct {
	cfg        config.SMTPConfig
	senhaPlano string
	timeout    time.Duration
}

// NovoSMTPMailer cria um SMTPMailer a partir da configuração e da senha já decifrada.
func NovoSMTPMailer(cfg config.SMTPConfig, senhaPlano string) (*SMTPMailer, error) {
	if strings.TrimSpace(cfg.Host) == "" {
		return nil, errors.New("smtp.host não informado")
	}
	if cfg.Porta < 1 || cfg.Porta > 65535 {
		return nil, fmt.Errorf("smtp.porta inválida (%d)", cfg.Porta)
	}
	if strings.TrimSpace(cfg.Remetente) == "" {
		return nil, errors.New("smtp.remetente não informado")
	}
	switch strings.ToLower(strings.TrimSpace(cfg.TLS)) {
	case config.TLSStartTLS, config.TLSSSL, config.TLSNenhum:
	default:
		return nil, fmt.Errorf("smtp.tls inválido (%q)", cfg.TLS)
	}

	return &SMTPMailer{
		cfg:        cfg,
		senhaPlano: senhaPlano,
		timeout:    timeoutPadraoSMTP,
	}, nil
}

// NovoSMTPMailerComDPAPI decifra smtp.senha_cifrada (quando smtp.usuario está preenchido)
// e devolve um SMTPMailer pronto para uso.
func NovoSMTPMailerComDPAPI(cfg config.SMTPConfig, decifrar func(string) (string, error)) (*SMTPMailer, error) {
	var senhaPlano string
	if strings.TrimSpace(cfg.Usuario) != "" {
		if strings.TrimSpace(cfg.SenhaCifrada) == "" {
			return nil, errors.New("smtp.senha_cifrada não configurada (execute: CPEnviaXML set-senha smtp)")
		}
		if decifrar == nil {
			return nil, errors.New("função de decifragem DPAPI não informada")
		}
		var err error
		senhaPlano, err = decifrar(cfg.SenhaCifrada)
		if err != nil {
			return nil, fmt.Errorf("erro ao decifrar smtp.senha_cifrada: %w", err)
		}
	}
	return NovoSMTPMailer(cfg, senhaPlano)
}

// Enviar conecta ao servidor SMTP configurado e envia a mensagem respeitando ctx.
func (s *SMTPMailer) Enviar(ctx context.Context, msg Mensagem) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validarMensagem(msg); err != nil {
		return err
	}

	m := mail.NewMsg()
	if err := m.From(s.cfg.Remetente); err != nil {
		return fmt.Errorf("remetente SMTP inválido (%q): %w", s.cfg.Remetente, err)
	}
	if err := m.To(msg.Para...); err != nil {
		return fmt.Errorf("destinatários inválidos: %w", err)
	}
	m.Subject(msg.Assunto)
	m.SetBodyString(mail.TypeTextHTML, msg.CorpoHTML)

	for _, anexo := range msg.Anexos {
		if _, err := os.Stat(anexo.Caminho); err != nil {
			return fmt.Errorf("anexo %q inacessível: %w", anexo.Caminho, err)
		}
		nome := strings.TrimSpace(anexo.NomeArquivo)
		if nome == "" {
			nome = filepath.Base(anexo.Caminho)
		}
		m.AttachFile(anexo.Caminho, mail.WithFileName(nome))
	}

	opcoes := []mail.Option{
		mail.WithPort(s.cfg.Porta),
		mail.WithTimeout(s.timeout),
	}

	switch strings.ToLower(strings.TrimSpace(s.cfg.TLS)) {
	case config.TLSStartTLS:
		opcoes = append(opcoes, mail.WithTLSPolicy(mail.TLSMandatory))
	case config.TLSSSL:
		opcoes = append(opcoes, mail.WithSSL())
	case config.TLSNenhum:
		opcoes = append(opcoes, mail.WithTLSPolicy(mail.NoTLS))
	}

	if strings.TrimSpace(s.cfg.Usuario) != "" {
		opcoes = append(opcoes,
			mail.WithSMTPAuth(mail.SMTPAuthAutoDiscover),
			mail.WithUsername(s.cfg.Usuario),
			mail.WithPassword(s.senhaPlano),
		)
	}

	cliente, err := mail.NewClient(s.cfg.Host, opcoes...)
	if err != nil {
		return fmt.Errorf("erro ao criar cliente SMTP: %w", err)
	}

	if err := cliente.DialAndSendWithContext(ctx, m); err != nil {
		return fmt.Errorf("erro ao enviar e-mail via SMTP (%s:%d): %w", s.cfg.Host, s.cfg.Porta, err)
	}
	return nil
}

func validarMensagem(msg Mensagem) error {
	if len(msg.Para) == 0 {
		return errors.New("mensagem sem destinatários")
	}
	if strings.TrimSpace(msg.Assunto) == "" {
		return errors.New("mensagem sem assunto")
	}
	if strings.TrimSpace(msg.CorpoHTML) == "" {
		return errors.New("mensagem sem corpo HTML")
	}
	return nil
}

// FakeMailer é uma implementação em memória de Mailer para uso em testes.
type FakeMailer struct {
	mu       sync.Mutex
	Enviadas []Mensagem
	Err      error
	OnEnviar func(msg Mensagem) error
}

// Enviar registra a mensagem enviada e devolve o erro configurado, se houver.
func (f *FakeMailer) Enviar(ctx context.Context, msg Mensagem) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := validarMensagem(msg); err != nil {
		return err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.OnEnviar != nil {
		if err := f.OnEnviar(msg); err != nil {
			return err
		}
	}
	if f.Err != nil {
		return f.Err
	}

	copia := Mensagem{
		Para:      append([]string(nil), msg.Para...),
		Assunto:   msg.Assunto,
		CorpoHTML: msg.CorpoHTML,
		Anexos:    append([]Anexo(nil), msg.Anexos...),
	}
	f.Enviadas = append(f.Enviadas, copia)
	return nil
}

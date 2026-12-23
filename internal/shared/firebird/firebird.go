package firebird

import (
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	_ "github.com/nakagami/firebirdsql"

	"acw-agentes/internal/shared/config"
)

const (
	// DriverName é o nome do driver registrado pelo pacote github.com/nakagami/firebirdsql.
	DriverName = "firebirdsql"

	// Credenciais padrão do Firebird local do PDV ACW (embutidas no binário conforme definição do projeto).
	// TODO: confirmar se as credenciais padrão do ambiente são SYSDBA / masterkey.
	UsuarioPadrao = "SYSDBA"
	SenhaPadrao   = "masterkey"

	charsetPadrao = "WIN1252"
)

// MontarDSN constrói a string de conexão para Firebird 2.5 compatível com o driver firebirdsql
// (com wire_crypt=false e caminho Windows normalizado com barras '/').
func MontarDSN(cfg config.FirebirdConfig) (string, error) {
	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return "", errors.New("firebird.host não informado")
	}
	if cfg.Porta < 1 || cfg.Porta > 65535 {
		return "", fmt.Errorf("firebird.porta inválida (%d): deve estar entre 1 e 65535", cfg.Porta)
	}
	banco := strings.TrimSpace(cfg.Banco)
	if banco == "" {
		return "", errors.New("firebird.banco não informado")
	}

	charset := strings.TrimSpace(cfg.Charset)
	if charset == "" {
		charset = charsetPadrao
	}

	caminhoNormalizado := strings.ReplaceAll(banco, `\`, "/")
	if !strings.HasPrefix(caminhoNormalizado, "/") {
		caminhoNormalizado = "/" + caminhoNormalizado
	}

	query := url.Values{}
	query.Set("charset", charset)
	query.Set("wire_crypt", "false")

	u := &url.URL{
		Scheme:   "firebird",
		User:     url.UserPassword(UsuarioPadrao, SenhaPadrao),
		Host:     net.JoinHostPort(host, strconv.Itoa(cfg.Porta)),
		Path:     caminhoNormalizado,
		RawQuery: query.Encode(),
	}

	return strings.TrimPrefix(u.String(), "firebird://"), nil
}

// Abrir cria um *sql.DB configurado para uso curto e sem conexões ociosas,
// evitando manter locks no banco compartilhado com o PDV ACW.
func Abrir(cfg config.FirebirdConfig) (*sql.DB, error) {
	dsn, err := MontarDSN(cfg)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open(DriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("erro ao preparar conexão Firebird: %w", err)
	}

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(0)
	db.SetConnMaxLifetime(2 * time.Minute)
	return db, nil
}

var palavrasProibidasEscrita = map[string]struct{}{
	"INSERT":   {},
	"UPDATE":   {},
	"DELETE":   {},
	"MERGE":    {},
	"DROP":     {},
	"ALTER":    {},
	"CREATE":   {},
	"RECREATE": {},
	"EXECUTE":  {},
	"GRANT":    {},
	"REVOKE":   {},
	"TRUNCATE": {},
}

// ValidarConsultaSomenteLeitura garante que a consulta SQL seja estritamente de leitura (SELECT/WITH).
func ValidarConsultaSomenteLeitura(consulta string) error {
	limpa := removerComentariosELiteraisSQL(consulta)
	tokens := extrairPalavrasSQL(limpa)
	if len(tokens) == 0 {
		return errors.New("consulta SQL vazia")
	}

	primeiro := tokens[0]
	if primeiro != "SELECT" && primeiro != "WITH" {
		return fmt.Errorf("consulta SQL deve iniciar com SELECT ou WITH (encontrado %q)", primeiro)
	}

	for _, tok := range tokens {
		if _, proibido := palavrasProibidasEscrita[tok]; proibido {
			return fmt.Errorf("consulta SQL contém comando de escrita não permitido: %s", tok)
		}
	}
	return nil
}

func removerComentariosELiteraisSQL(sqlText string) string {
	var b strings.Builder
	b.Grow(len(sqlText))

	n := len(sqlText)
	for i := 0; i < n; {
		// Comentário de linha: -- ...
		if i+1 < n && sqlText[i] == '-' && sqlText[i+1] == '-' {
			i += 2
			for i < n && sqlText[i] != '\n' {
				i++
			}
			b.WriteByte(' ')
			continue
		}
		// Comentário de bloco: /* ... */
		if i+1 < n && sqlText[i] == '/' && sqlText[i+1] == '*' {
			i += 2
			for i+1 < n && !(sqlText[i] == '*' && sqlText[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			b.WriteByte(' ')
			continue
		}
		// Literal entre aspas simples: '...'
		if sqlText[i] == '\'' {
			i++
			for i < n {
				if sqlText[i] == '\'' {
					if i+1 < n && sqlText[i+1] == '\'' {
						i += 2
						continue
					}
					i++
					break
				}
				i++
			}
			b.WriteByte(' ')
			continue
		}
		b.WriteByte(sqlText[i])
		i++
	}
	return b.String()
}

func extrairPalavrasSQL(s string) []string {
	var tokens []string
	var atual strings.Builder
	flush := func() {
		if atual.Len() > 0 {
			tokens = append(tokens, strings.ToUpper(atual.String()))
			atual.Reset()
		}
	}
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			atual.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

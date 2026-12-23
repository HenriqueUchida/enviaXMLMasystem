package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// AtualizarSenhaSMTP atualiza o campo smtp.senha_cifrada no arquivo YAML informado,
// preservando comentários e estrutura, validando o resultado e gravando atomicamente.
func AtualizarSenhaSMTP(caminho, senhaCifrada string) error {
	caminho = strings.TrimSpace(caminho)
	if caminho == "" {
		return errors.New("caminho do arquivo de configuração não informado")
	}
	senhaCifrada = strings.TrimSpace(senhaCifrada)
	if senhaCifrada == "" {
		return errors.New("senha cifrada não informada")
	}

	dados, err := os.ReadFile(caminho)
	if err != nil {
		return fmt.Errorf("erro ao ler arquivo de configuração %q: %w", caminho, err)
	}

	var doc yaml.Node
	if err := yaml.Unmarshal(dados, &doc); err != nil {
		return fmt.Errorf("erro ao interpretar YAML de configuração %q: %w", caminho, err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return fmt.Errorf("arquivo de configuração %q não contém um documento YAML válido", caminho)
	}

	raiz := doc.Content[0]
	noSMTP := encontrarNoMapeamento(raiz, "smtp")
	if noSMTP == nil || noSMTP.Kind != yaml.MappingNode {
		return fmt.Errorf("seção 'smtp' não encontrada em %q", caminho)
	}

	atualizarOuInserirEscalar(noSMTP, "senha_cifrada", senhaCifrada)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		_ = enc.Close()
		return fmt.Errorf("erro ao serializar YAML atualizado: %w", err)
	}
	if err := enc.Close(); err != nil {
		return fmt.Errorf("erro ao finalizar serialização YAML: %w", err)
	}

	// Garante que o arquivo resultante continua válido antes de tocar no disco.
	if _, err := CarregarBytes(buf.Bytes(), filepath.Dir(caminho)); err != nil {
		return fmt.Errorf("configuração resultante inválida após atualizar senha SMTP: %w", err)
	}

	return gravarAtomico(caminho, buf.Bytes())
}

func encontrarNoMapeamento(mapping *yaml.Node, chave string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == chave {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func atualizarOuInserirEscalar(mapping *yaml.Node, chave, valor string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == chave {
			valNode := mapping.Content[i+1]
			valNode.Kind = yaml.ScalarNode
			valNode.Tag = "!!str"
			valNode.Style = yaml.DoubleQuotedStyle
			valNode.Value = valor
			return
		}
	}

	mapping.Content = append(mapping.Content,
		&yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Value: chave,
		},
		&yaml.Node{
			Kind:  yaml.ScalarNode,
			Tag:   "!!str",
			Style: yaml.DoubleQuotedStyle,
			Value: valor,
		},
	)
}

func gravarAtomico(caminho string, dados []byte) error {
	dir := filepath.Dir(caminho)
	tmp, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("erro ao criar arquivo temporário de configuração: %w", err)
	}
	tmpPath := tmp.Name()
	limparTemp := true
	defer func() {
		if limparTemp {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(dados); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("erro ao gravar arquivo temporário de configuração: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("erro ao sincronizar arquivo temporário de configuração: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("erro ao fechar arquivo temporário de configuração: %w", err)
	}

	if err := os.Rename(tmpPath, caminho); err != nil {
		return fmt.Errorf("erro ao substituir arquivo de configuração %q: %w", caminho, err)
	}

	limparTemp = false
	return nil
}

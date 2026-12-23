//go:build windows

package secret

import (
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	// PrefixoDPAPI identifica valores cifrados com DPAPI no config.yaml.
	PrefixoDPAPI = "dpapi:"

	flagsDPAPI = windows.CRYPTPROTECT_LOCAL_MACHINE | windows.CRYPTPROTECT_UI_FORBIDDEN
)

var entropiaPadrao = []byte("CPEnviaXML-DPAPI-v1")

// Cifrar protege textoPlano usando Windows DPAPI com escopo de máquina
// e devolve uma string no formato "dpapi:<base64>".
func Cifrar(textoPlano string) (string, error) {
	if textoPlano == "" {
		return "", errors.New("a senha não pode ser vazia")
	}

	entrada := []byte(textoPlano)
	defer zerarBytes(entrada)

	inBlob := novoBlob(entrada)
	entropiaBlob := novoBlob(entropiaPadrao)
	var outBlob windows.DataBlob

	err := windows.CryptProtectData(
		&inBlob,
		nil,
		&entropiaBlob,
		0,
		nil,
		flagsDPAPI,
		&outBlob,
	)
	if err != nil {
		return "", fmt.Errorf("erro ao cifrar segredo com DPAPI: %w", err)
	}
	defer liberarBlob(&outBlob)

	cifrado := copiarBlob(&outBlob)
	return PrefixoDPAPI + base64.StdEncoding.EncodeToString(cifrado), nil
}

// Decifrar recupera o texto plano de uma string no formato "dpapi:<base64>".
func Decifrar(valorCifrado string) (string, error) {
	valorCifrado = strings.TrimSpace(valorCifrado)
	if valorCifrado == "" {
		return "", errors.New("valor cifrado não informado")
	}
	if !strings.HasPrefix(valorCifrado, PrefixoDPAPI) {
		return "", fmt.Errorf("formato de segredo inválido: esperado prefixo %q", PrefixoDPAPI)
	}

	b64 := strings.TrimPrefix(valorCifrado, PrefixoDPAPI)
	if b64 == "" {
		return "", errors.New("valor cifrado sem conteúdo")
	}

	dadosCifrados, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		return "", fmt.Errorf("base64 inválido no segredo cifrado: %w", err)
	}
	if len(dadosCifrados) == 0 {
		return "", errors.New("valor cifrado vazio após decodificação")
	}

	inBlob := novoBlob(dadosCifrados)
	entropiaBlob := novoBlob(entropiaPadrao)
	var outBlob windows.DataBlob

	err = windows.CryptUnprotectData(
		&inBlob,
		nil,
		&entropiaBlob,
		0,
		nil,
		windows.CRYPTPROTECT_UI_FORBIDDEN,
		&outBlob,
	)
	if err != nil {
		return "", fmt.Errorf("erro ao decifrar segredo com DPAPI: %w", err)
	}
	defer liberarBlob(&outBlob)

	plano := copiarBlob(&outBlob)
	defer zerarBytes(plano)
	return string(plano), nil
}

func novoBlob(dados []byte) windows.DataBlob {
	if len(dados) == 0 {
		return windows.DataBlob{}
	}
	return windows.DataBlob{
		Size: uint32(len(dados)),
		Data: &dados[0],
	}
}

func copiarBlob(blob *windows.DataBlob) []byte {
	if blob == nil || blob.Size == 0 || blob.Data == nil {
		return nil
	}
	out := make([]byte, blob.Size)
	copy(out, unsafe.Slice(blob.Data, blob.Size))
	return out
}

func liberarBlob(blob *windows.DataBlob) {
	if blob == nil || blob.Data == nil {
		return
	}
	if blob.Size > 0 {
		zerarBytes(unsafe.Slice(blob.Data, blob.Size))
	}
	_, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(blob.Data)))
	blob.Data = nil
	blob.Size = 0
}

func zerarBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}

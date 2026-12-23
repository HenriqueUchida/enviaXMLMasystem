//go:build windows

package secret

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestCifrarEDecifrarRoundTrip(t *testing.T) {
	casos := []struct {
		nome  string
		senha string
	}{
		{nome: "ascii simples", senha: "MinhaSenha123!"},
		{nome: "com espacos e simbolos", senha: "s3nh@ com : espaços & #símbolos"},
		{nome: "acentos utf8", senha: "AtençãoÇãoÉéÜü2026"},
		{nome: "senha longa", senha: strings.Repeat("Ab9$kL2#", 20)},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			cifrada, err := Cifrar(tc.senha)
			if err != nil {
				t.Fatalf("erro ao cifrar: %v", err)
			}
			if !strings.HasPrefix(cifrada, PrefixoDPAPI) {
				t.Fatalf("valor cifrado não começa com %q: %q", PrefixoDPAPI, cifrada)
			}
			if strings.Contains(cifrada, tc.senha) {
				t.Fatalf("valor cifrado não deve conter a senha em texto puro")
			}

			recuperada, err := Decifrar(cifrada)
			if err != nil {
				t.Fatalf("erro ao decifrar: %v", err)
			}
			if recuperada != tc.senha {
				t.Fatalf("senha recuperada = %q, esperado %q", recuperada, tc.senha)
			}
		})
	}
}

func TestCifrarVaziaRetornaErro(t *testing.T) {
	if _, err := Cifrar(""); err == nil {
		t.Fatal("esperava erro ao cifrar senha vazia")
	}
}

func TestDecifrarEntradasInvalidas(t *testing.T) {
	cifradaValida, err := Cifrar("segredo-original")
	if err != nil {
		t.Fatalf("erro ao preparar segredo: %v", err)
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(cifradaValida, PrefixoDPAPI))
	if err != nil {
		t.Fatalf("erro ao decodificar base64: %v", err)
	}
	raw[len(raw)-1] ^= 0xFF
	adulterada := PrefixoDPAPI + base64.StdEncoding.EncodeToString(raw)

	casos := []struct {
		nome  string
		valor string
	}{
		{nome: "vazio", valor: ""},
		{nome: "sem prefixo dpapi", valor: "senha-em-texto-puro"},
		{nome: "somente prefixo", valor: PrefixoDPAPI},
		{nome: "base64 invalido", valor: PrefixoDPAPI + "%%%invalido%%%"},
		{nome: "payload adulterado", valor: adulterada},
	}

	for _, tc := range casos {
		t.Run(tc.nome, func(t *testing.T) {
			if _, err := Decifrar(tc.valor); err == nil {
				t.Fatalf("esperava erro ao decifrar %q", tc.valor)
			}
		})
	}
}

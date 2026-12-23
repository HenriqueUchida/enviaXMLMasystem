//go:build windows

package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

func lerSenhaConsole(prompt string, out io.Writer) (string, error) {
	if _, err := fmt.Fprint(out, prompt); err != nil {
		return "", err
	}

	h := windows.Handle(os.Stdin.Fd())
	var modoOriginal uint32
	ehConsole := windows.GetConsoleMode(h, &modoOriginal) == nil
	if ehConsole {
		novoModo := modoOriginal &^ windows.ENABLE_ECHO_INPUT
		if err := windows.SetConsoleMode(h, novoModo); err != nil {
			return "", fmt.Errorf("não foi possível ocultar a digitação da senha: %w", err)
		}
		defer func() {
			_ = windows.SetConsoleMode(h, modoOriginal)
			_, _ = fmt.Fprintln(out)
		}()
	}

	return lerLinhaSemBuffer(os.Stdin)
}

func lerLinhaSemBuffer(r io.Reader) (string, error) {
	var buf []byte
	var b [1]byte
	for {
		n, err := r.Read(b[:])
		if n > 0 {
			if b[0] == '\n' {
				break
			}
			buf = append(buf, b[0])
		}
		if err != nil {
			if err == io.EOF && len(buf) > 0 {
				break
			}
			return "", err
		}
	}
	return strings.TrimSuffix(string(buf), "\r"), nil
}

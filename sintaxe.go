// Checagem de sintaxe antes de enviar: um erro de digitação não deve custar a espera na fila do Kaggle.
// Usa o Python do computador, se houver (3.10 ou mais novo); sem Python, não checa e envia assim mesmo.
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const checaPy = `import sys, ast
if sys.version_info < (3, 10):
    sys.exit(0)
src = sys.stdin.buffer.read().decode("utf-8", "replace")
ls = []
for l in src.split("\n"):
    t = l.lstrip()
    ls.append(l[: len(l) - len(t)] + "pass" if t.startswith(("!", "%")) else l)
try:
    ast.parse("\n".join(ls))
except SyntaxError as e:
    print(f"{e.lineno or 0}\t{e.msg}\t{(e.text or '').strip()}")
    sys.exit(3)
`

var (
	pythonUmaVez sync.Once
	pythonCmd    []string
)

func acharPython() []string {
	pythonUmaVez.Do(func() {
		if p, err := exec.LookPath("py"); err == nil {
			pythonCmd = []string{p, "-3"}
			return
		}
		if p, err := exec.LookPath("python"); err == nil && !strings.Contains(strings.ToLower(p), `\windowsapps\`) {
			pythonCmd = []string{p}
		}
	})
	return pythonCmd
}

// ErroSintaxe traz a linha para a página marcar no editor.
type ErroSintaxe struct {
	Linha int
	Msg   string
}

func (e ErroSintaxe) Error() string { return e.Msg }

func checarSintaxe(codigo string) error {
	py := acharPython()
	if py == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	args := append(append([]string{}, py[1:]...), "-I", "-c", checaPy)
	cmd := exec.CommandContext(ctx, py[0], args...)
	esconder(cmd)
	cmd.Stdin = strings.NewReader(codigo)
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	var ee *exec.ExitError
	if err == nil || !errors.As(err, &ee) || ee.ExitCode() != 3 {
		return nil // sem Python que preste: não atrapalha o envio
	}
	partes := strings.SplitN(strings.TrimSpace(out.String()), "\t", 3)
	linha := 0
	fmt.Sscan(partes[0], &linha)
	msg := "Erro de sintaxe"
	if linha > 0 {
		msg += fmt.Sprintf(" na linha %d", linha)
	}
	if len(partes) > 1 {
		msg += ": " + partes[1]
	}
	if len(partes) > 2 && partes[2] != "" {
		msg += " → " + partes[2]
	}
	return ErroSintaxe{Linha: linha, Msg: msg + ". Nada foi enviado ao Kaggle."}
}

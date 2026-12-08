// Configuração local: credenciais num arquivo .env ao lado do executável (fora do git, ver .gitignore)
// e a mudança das pastas do nome antigo (Aurora GPU) para o nome novo.
package main

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// pastaApp é a pasta do executável (em "go run", a pasta atual).
func pastaApp() string {
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		if !strings.Contains(strings.ToLower(d), strings.ToLower(os.TempDir())) {
			return d
		}
	}
	d, _ := os.Getwd()
	return d
}

func arquivoEnv() string { return filepath.Join(pastaApp(), ".env") }

// carregarEnv lê KEY=VALOR do .env e põe no ambiente o que ainda não estiver definido.
func carregarEnv() {
	f, err := os.Open(arquivoEnv())
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		if l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		l = strings.TrimPrefix(l, "export ")
		k, v, ok := strings.Cut(l, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if k != "" && os.Getenv(k) == "" {
			_ = os.Setenv(k, v)
		}
	}
}

// salvarNoEnv grava (ou troca) uma linha KEY=VALOR no .env, mantendo o resto do arquivo.
func salvarNoEnv(chaveEnv, valor string) error {
	arq := arquivoEnv()
	var linhas []string
	if b, err := os.ReadFile(arq); err == nil {
		linhas = strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n"), "\n")
	}
	achou := false
	for i, l := range linhas {
		k, _, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(l), "export "), "=")
		if ok && strings.TrimSpace(k) == chaveEnv {
			linhas[i] = chaveEnv + "=" + valor
			achou = true
		}
	}
	if !achou {
		if len(linhas) == 0 {
			linhas = append(linhas, "# Credenciais do Kaggolab. Este arquivo fica fora do git (.gitignore).")
		}
		linhas = append(linhas, chaveEnv+"="+valor)
	}
	if err := os.WriteFile(arq, []byte(strings.Join(linhas, "\n")+"\n"), 0o600); err != nil {
		return err
	}
	return os.Setenv(chaveEnv, valor)
}

// migrarNomeAntigo move as pastas do nome antigo para o novo, uma vez (só se a nova ainda não existir).
func migrarNomeAntigo() {
	home, _ := os.UserHomeDir()
	local := os.Getenv("LOCALAPPDATA")
	pares := [][2]string{
		{filepath.Join(home, ".aurora-gpu"), filepath.Join(home, ".kaggolab")},
		{filepath.Join(home, "Downloads", "Aurora GPU"), filepath.Join(home, "Downloads", "Kaggolab")},
	}
	if local != "" {
		pares = append(pares, [2]string{filepath.Join(local, "AuroraGPU"), filepath.Join(local, "Kaggolab")})
	}
	for _, p := range pares {
		if _, err := os.Stat(p[1]); err == nil {
			continue
		}
		if _, err := os.Stat(p[0]); err == nil {
			_ = os.Rename(p[0], p[1])
		}
	}
}

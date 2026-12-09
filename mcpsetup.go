// Conectar o Kaggolab aos assistentes (Claude Desktop, Claude Code, Cursor) como servidor MCP, sem editar arquivos à mão.
package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const nomeMCP = "kaggolab"

type AlvoMCP struct {
	ID        string `json:"id"`
	Nome      string `json:"nome"`
	Estado    string `json:"estado"` // conectado, outro (aponta para outro exe), desconectado, ausente (app não instalado)
	Arquivo   string `json:"arquivo,omitempty"`
	Caminho   string `json:"caminho,omitempty"` // o exe registrado hoje, quando é outro
	Reiniciar bool   `json:"reiniciar,omitempty"`
}

type InfoMCP struct {
	Exe     string    `json:"exe"`
	Comando string    `json:"comando"` // para o Claude Code
	JSON    string    `json:"json"`    // bloco mcpServers para colar em qualquer cliente
	Alvos   []AlvoMCP `json:"alvos"`
}

func exeMCP() string {
	exe, err := os.Executable()
	if err != nil {
		return "Kaggolab.exe"
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return exe
}

func mesmoExe(a, b string) bool {
	return strings.EqualFold(filepath.Clean(strings.ReplaceAll(a, "/", `\`)), filepath.Clean(strings.ReplaceAll(b, "/", `\`)))
}

// configDesktop acha o claude_desktop_config.json do Claude Desktop (instalação nova, da loja ou clássica).
func configDesktop() (string, bool) {
	local, roaming := os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA")
	var cands []string
	if m, _ := filepath.Glob(filepath.Join(local, "Claude-Data", "claude_*", "claude_desktop_config.json")); len(m) > 0 {
		cands = append(cands, m...)
	}
	if m, _ := filepath.Glob(filepath.Join(local, "Packages", "Claude_*", "LocalCache", "Roaming", "Claude", "claude_desktop_config.json")); len(m) > 0 {
		cands = append(cands, m...)
	}
	cands = append(cands, filepath.Join(roaming, "Claude", "claude_desktop_config.json"))
	for _, c := range cands {
		if existe(c) {
			return c, true
		}
	}
	// instalado, mas ainda sem arquivo: cria na pasta de dados que existir
	if m, _ := filepath.Glob(filepath.Join(local, "Claude-Data", "claude_*")); len(m) > 0 {
		return filepath.Join(m[0], "claude_desktop_config.json"), true
	}
	if existe(filepath.Join(roaming, "Claude")) {
		return filepath.Join(roaming, "Claude", "claude_desktop_config.json"), true
	}
	return "", false
}

func configCursor() (string, bool) {
	home, _ := os.UserHomeDir()
	d := filepath.Join(home, ".cursor")
	return filepath.Join(d, "mcp.json"), existe(d)
}

func lerJSON(arq string) (map[string]any, error) {
	b, err := os.ReadFile(arq)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, nil
	}
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if len(strings.TrimSpace(string(b))) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, errors.New("o arquivo " + arq + " não é um JSON válido; corrija-o ou use o texto para colar")
	}
	return m, nil
}

// exeRegistrado devolve o comando do servidor "kaggolab" num bloco mcpServers ("" se não houver).
func exeRegistrado(m map[string]any) (string, bool) {
	srv, _ := m["mcpServers"].(map[string]any)
	k, ok := srv[nomeMCP].(map[string]any)
	if !ok {
		return "", false
	}
	c, _ := k["command"].(string)
	return c, true
}

func estadoArquivo(arq string, instalado bool) (string, string) {
	if !instalado {
		return "ausente", ""
	}
	m, err := lerJSON(arq)
	if err != nil {
		return "desconectado", ""
	}
	c, ok := exeRegistrado(m)
	switch {
	case !ok:
		return "desconectado", ""
	case mesmoExe(c, exeMCP()):
		return "conectado", ""
	default:
		return "outro", c
	}
}

// Claude Code guarda os servidores do usuário em ~/.claude.json (mcpServers no topo).
func estadoClaudeCode() (string, string) {
	if _, err := exec.LookPath("claude"); err != nil {
		return "ausente", ""
	}
	home, _ := os.UserHomeDir()
	m, err := lerJSON(filepath.Join(home, ".claude.json"))
	if err != nil {
		return "desconectado", ""
	}
	if c, ok := exeRegistrado(m); ok {
		if mesmoExe(c, exeMCP()) {
			return "conectado", ""
		}
		return "outro", c
	}
	return "desconectado", ""
}

func infoMCP() InfoMCP {
	exe := exeMCP()
	bloco, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{nomeMCP: map[string]any{"command": exe, "args": []string{"--mcp"}}}}, "", "  ")
	info := InfoMCP{Exe: exe, Comando: `claude mcp add --scope user ` + nomeMCP + ` -- "` + exe + `" --mcp`, JSON: string(bloco)}

	arq, inst := configDesktop()
	e, c := estadoArquivo(arq, inst)
	info.Alvos = append(info.Alvos, AlvoMCP{ID: "desktop", Nome: "Claude Desktop", Estado: e, Arquivo: arq, Caminho: c, Reiniciar: true})
	e, c = estadoClaudeCode()
	info.Alvos = append(info.Alvos, AlvoMCP{ID: "code", Nome: "Claude Code", Estado: e, Caminho: c})
	arq, inst = configCursor()
	e, c = estadoArquivo(arq, inst)
	info.Alvos = append(info.Alvos, AlvoMCP{ID: "cursor", Nome: "Cursor", Estado: e, Arquivo: arq, Caminho: c, Reiniciar: true})
	return info
}

// gravarServidor põe (ou atualiza) o kaggolab no mcpServers do arquivo, guardando uma cópia do original.
func gravarServidor(arq string) error {
	m, err := lerJSON(arq)
	if err != nil {
		return err
	}
	if b, err := os.ReadFile(arq); err == nil {
		_ = os.WriteFile(arq+".kaggolab.bak", b, 0o600)
	}
	srv, _ := m["mcpServers"].(map[string]any)
	if srv == nil {
		srv = map[string]any{}
	}
	srv[nomeMCP] = map[string]any{"command": exeMCP(), "args": []string{"--mcp"}}
	m["mcpServers"] = srv
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(arq), 0o755); err != nil {
		return err
	}
	tmp := arq + ".tmp"
	if err := os.WriteFile(tmp, append(out, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, arq)
}

func rodarClaude(args ...string) (string, error) {
	cmd := exec.Command("claude", args...)
	esconder(cmd)
	done := make(chan struct{})
	var out []byte
	var err error
	go func() { out, err = cmd.CombinedOutput(); close(done) }()
	select {
	case <-done:
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		return "", errors.New("o comando claude demorou demais")
	}
	return strings.TrimSpace(string(out)), err
}

func conectarMCP(alvo string) (InfoMCP, error) {
	switch alvo {
	case "desktop":
		arq, ok := configDesktop()
		if !ok {
			return infoMCP(), errors.New("o Claude Desktop não foi encontrado neste computador")
		}
		if err := gravarServidor(arq); err != nil {
			return infoMCP(), err
		}
	case "cursor":
		arq, ok := configCursor()
		if !ok {
			return infoMCP(), errors.New("o Cursor não foi encontrado neste computador")
		}
		if err := gravarServidor(arq); err != nil {
			return infoMCP(), err
		}
	case "code":
		if _, err := exec.LookPath("claude"); err != nil {
			return infoMCP(), errors.New("o Claude Code (comando claude) não foi encontrado; copie o comando e rode onde ele estiver instalado")
		}
		if e, _ := estadoClaudeCode(); e == "outro" {
			_, _ = rodarClaude("mcp", "remove", "--scope", "user", nomeMCP)
		}
		if out, err := rodarClaude("mcp", "add", "--scope", "user", nomeMCP, "--", exeMCP(), "--mcp"); err != nil {
			if out == "" {
				out = err.Error()
			}
			return infoMCP(), errors.New("o Claude Code recusou: " + out)
		}
	default:
		return infoMCP(), errors.New("assistente desconhecido")
	}
	return infoMCP(), nil
}

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// gravarServidor mantém os outros servidores e chaves do arquivo e guarda uma cópia do original.
func TestGravarServidor(t *testing.T) {
	arq := filepath.Join(t.TempDir(), "claude_desktop_config.json")
	orig := `{"mcpServers":{"outro":{"command":"x.exe"}},"preferences":{"a":1}}`
	if err := os.WriteFile(arq, []byte(orig), 0o600); err != nil {
		t.Fatal(err)
	}
	if e, _ := estadoArquivo(arq, true); e != "desconectado" {
		t.Fatalf("antes: %s", e)
	}
	if err := gravarServidor(arq); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(arq)
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	srv := m["mcpServers"].(map[string]any)
	if _, ok := srv["outro"]; !ok {
		t.Error("perdeu o outro servidor")
	}
	if _, ok := m["preferences"]; !ok {
		t.Error("perdeu as preferências")
	}
	if e, _ := estadoArquivo(arq, true); e != "conectado" {
		t.Errorf("depois: %s", e)
	}
	if bak, _ := os.ReadFile(arq + ".kaggolab.bak"); string(bak) != orig {
		t.Error("sem cópia do original")
	}
	if err := os.WriteFile(arq, []byte("{quebrado"), 0o600); err != nil {
		t.Fatal(err)
	}
	if gravarServidor(arq) == nil {
		t.Error("gravou por cima de um JSON quebrado")
	}
}

package main

import (
	"os"
	"reflect"
	"testing"
)

func TestPastasDoScript(t *testing.T) {
	cod := "import x\n# kaggolab: guardar /tmp/Wan2GP/ckpts ~/modelos\n#kaggolab:guardar relativo\nprint(1)\n"
	quero := []string{"~/.cache/huggingface", "~/.cache/torch", "/tmp/Wan2GP/ckpts", "~/modelos"}
	if got := pastasDoScript(cod); !reflect.DeepEqual(got, quero) {
		t.Fatalf("pastas = %v, quero %v", got, quero)
	}
	if s := slugCache("video-ltx"); s != "kaggolab-cache-video-ltx" || !ehCache(s) {
		t.Fatalf("slug do cache: %q", s)
	}
	if len(slugCache("um-nome-de-trabalho-bem-comprido-com-cinquenta-letras")) > 50 {
		t.Fatal("slug do cache passou de 50 letras")
	}
	// KGL_DUMP=arquivo grava o script completo, para checar a sintaxe com o Python
	if f := os.Getenv("KGL_DUMP"); f != "" {
		_ = os.WriteFile(f, []byte(comTelemetria(cod, trechoCache("video-ltx", cod))), 0o644)
	}
}

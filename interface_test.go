package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestInterface(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("sem Node: estes testes não podem passar em silêncio")
		}
		t.Skip("sem Node neste computador")
	}
	// sem o force-exit, um laço de espera que não termina prenderia o go test em vez de mostrar a falha
	if out, err := exec.Command(node, "--test", "--test-force-exit", "testes/interface.test.mjs").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

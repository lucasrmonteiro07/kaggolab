package main

import (
	"os"
	"testing"
)

func TestGerarScript(t *testing.T) {
	c := comTelemetria("print('ola')\nx = 1\n")
	if semTelemetria(c) != "print('ola')\nx = 1\n" {
		t.Fatal("semTelemetria não devolveu o código original")
	}
	if comTelemetria(c) != c {
		t.Fatal("telemetria duplicada")
	}
	_ = os.WriteFile(os.Getenv("SAIDA"), []byte(c), 0o644)
	log, tel := separarTelemetria("ola\n\n" + marcaTelemetria + `{"gpus":[],"a":[[0,null,1.2,[]]],"ram":30}` + "\nfim\n")
	if string(tel) == "" || log != "ola\nfim\n" {
		t.Fatalf("separar: %q %q", log, tel)
	}
}

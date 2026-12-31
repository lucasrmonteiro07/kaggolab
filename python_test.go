package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func pythonOuPula(t *testing.T) []string {
	t.Helper()
	py := acharPython()
	if py == nil {
		if os.Getenv("CI") != "" {
			t.Fatal("sem Python: estes testes não podem passar em silêncio")
		}
		t.Skip("sem Python neste computador")
	}
	return py
}

func rodarPython(t *testing.T, codigo string) string {
	t.Helper()
	py := pythonOuPula(t)
	arq := filepath.Join(t.TempDir(), "script.py")
	if err := os.WriteFile(arq, []byte(codigo), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(py[0], append(append([]string{}, py[1:]...), arq)...)
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return string(out)
}

// O texto que vai para o Kaggle precisa ser Python válido, com "from __future__" e com o cache ligado.
func TestTextoEnviadoRoda(t *testing.T) {
	for nome, cod := range map[string]string{
		"simples":              "print('ok')\n",
		"future":               "from __future__ import annotations\nprint('ok')\n",
		"docstring e future":   "#!/usr/bin/env python\n\"\"\"Um texto\nfrom __future__ import falso\n\"\"\"\nfrom __future__ import annotations  # nota\nfrom __future__ import division\nprint('ok')\n",
		"parênteses":           "'doc'\nfrom __future__ import (\n    annotations,  # )\n    division,\n)\nprint('ok')\n",
		"barra":                "from __future__ import \\\n    annotations\nprint('ok')\n",
		"comentário com barra": "from __future__ import annotations  # c:\\\nprint('ok')\n",
		"ponto e vírgula":      "from __future__ import annotations; print('ok')\n",
		"future e dicionário":  "from __future__ import annotations; d = {\n 'a': 1}\nprint('ok')\n",
		"future e texto":       "from __future__ import annotations; s = \"\"\"a\nb\"\"\"\nprint('ok' if len(s) == 3 else len(s))\n",
		"dois na linha":        "from __future__ import annotations;\tfrom __future__ import division; d = [\n1]; print('ok')\n",
		"só o ponto e vírgula": "from __future__ import annotations;  # nota\nprint('ok')\n",
		"ponto final windows":  "from __future__ import annotations; \r\nprint('ok')\r\n",
		"ponto e barra":        "from __future__ import annotations; \\\n    print('ok')\n",
		"windows":              "from __future__ import annotations\r\nprint('ok')\r\n",
		"bom":                  "\ufeffprint('ok')\n",
		"future sem fim":       "print('ok') if False else None\nprint('ok')",
	} {
		cheio := comTelemetria(cod, trechoCache("video-ltx", cod))
		if out := rodarPython(t, cheio); !strings.Contains(out, "ok") || !strings.Contains(out, "nenhum modelo guardado") {
			t.Errorf("%s: %s", nome, out)
		}
		if volta := semTelemetria(cheio); volta != strings.TrimPrefix(cod, "\ufeff") {
			t.Errorf("%s: ao reabrir virou %q", nome, volta)
		}
		if comTelemetria(comTelemetria(cod)) != comTelemetria(cod) {
			t.Errorf("%s: telemetria duplicada", nome)
		}
	}
	if s := comTelemetria("from __future__ import annotations"); !strings.HasPrefix(s, "from __future__ import annotations\nexec(") {
		t.Errorf("sem quebra no fim: %.80q", s)
	}
}

func TestWrapperColabCompila(t *testing.T) {
	if err := checarSintaxe(wrapperColab("print(1)")); err != nil {
		t.Fatal(err)
	}
}

// Guarda e restaura numa pasta temporária, com um token falso no meio: o token não pode ir junto.
func TestCacheNaoGuardaToken(t *testing.T) {
	pythonOuPula(t)
	base := filepath.ToSlash(t.TempDir())
	hf := base + "/huggingface"
	// as pastas fixas do Kaggle viram pastas de teste
	py := strings.NewReplacer(`"/kaggle/input"`, `"`+base+`/input"`, `"/kaggle/working/"`, `"`+base+`/working/"`, `"/kaggle/working"`, `"`+base+`/working"`).Replace(cachePy)
	chama := "\n_kgl_cache('{\"id\": \"kaggolab-cache-x\", \"pastas\": [\"" + hf + "\"]}')\n"
	arquivos := "import os, atexit\nos.makedirs('" + hf + "/hub', exist_ok=True)\nos.makedirs('" + base + "/working', exist_ok=True)\n"
	pesos := "open('" + hf + "/hub/pesos.bin','wb').write(b'x' * 11_000_000)\n"
	token := "open('" + hf + "/token','w').write('hf_falso')\nopen('" + hf + "/stored_tokens','w').write('hf_falso')\n"
	guardado := filepath.Join(filepath.FromSlash(base), "working", pastaCache, "p0")

	rodarPython(t, arquivos+py+chama+pesos+token)
	if !existe(filepath.Join(guardado, "hub", "pesos.bin")) {
		t.Fatal("os pesos não foram guardados")
	}
	semToken := func(onde string) {
		t.Helper()
		for _, n := range []string{"token", "stored_tokens"} {
			if existe(filepath.Join(onde, n)) {
				t.Fatalf("%s tem %s", onde, n)
			}
		}
	}
	semToken(guardado)

	// cache de uma versão antiga, com o token dentro: não restaura e regrava limpo
	velho := filepath.Join(filepath.FromSlash(base), "input", "nb", pastaCache)
	_ = os.MkdirAll(filepath.Dir(velho), 0o755)
	if err := os.Rename(filepath.Dir(guardado), velho); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(velho, "p0", "token"), []byte("hf_falso"), 0o644)
	_ = os.RemoveAll(filepath.FromSlash(hf))
	out := rodarPython(t, arquivos+py+chama)
	semToken(filepath.FromSlash(hf))
	if !existe(filepath.Join(filepath.FromSlash(hf), "hub", "pesos.bin")) {
		t.Fatal("não restaurou os pesos: " + out)
	}
	if !existe(filepath.Join(guardado, "hub", "pesos.bin")) {
		t.Fatal("não regravou o cache sem o token: " + out)
	}
	semToken(guardado)
}

// Telemetria: o Kaggle não entrega métricas da máquina pela API. O app põe uma linha no começo do script que
// mede CPU, RAM e as GPUs (nvidia-smi) a cada 3 s numa thread à parte e, quando o script termina, imprime tudo
// numa linha marcada do log. A página tira essa linha do log e desenha os números nas placas.
package main

import (
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
)

const marcaTelemetria = "__AURORA_TELEMETRIA__"
const marcaVivo = "__AURORA_VIVO__" // amostra ao vivo (a cada ~9 s), lida pelo console ao vivo e tirada do log final
const comentarioLinha = "  # Kaggolab: telemetria da máquina (o app tira esta linha ao abrir)"
const comentarioAntigo = "  # Aurora GPU: telemetria da máquina (o app tira esta linha ao abrir)" // notebooks enviados com o nome antigo

const telemetriaPy = `import threading, subprocess, json, time, atexit, sys
try:
    sys.stdout.reconfigure(line_buffering=True)  # o print do usuário chega ao console ao vivo na hora
except Exception:
    pass
S = {"gpus": [], "a": [], "ram": 0, "t0": time.time(), "cpu": None}
def _cpu():
    with open("/proc/stat") as f:
        v = list(map(int, f.readline().split()[1:]))
    return v[3] + v[4], sum(v)
def _mem():
    d = {}
    for l in open("/proc/meminfo"):
        k, x = l.split(":")
        d[k] = int(x.split()[0])
    return d["MemTotal"] / 1048576, (d["MemTotal"] - d["MemAvailable"]) / 1048576
def _num(x):
    try:
        return round(float(x), 1)
    except Exception:
        return None
def _smi():
    try:
        o = subprocess.run(["nvidia-smi", "--query-gpu=name,memory.total,utilization.gpu,memory.used,temperature.gpu,power.draw",
                            "--format=csv,noheader,nounits"], capture_output=True, text=True, timeout=8).stdout
        return [[c.strip() for c in l.split(",")] for l in o.strip().splitlines() if l.strip()]
    except Exception:
        return []
def _amostra():
    try:
        i1, s1 = _cpu()
        c = None
        if S["cpu"]:
            i0, s0 = S["cpu"]
            c = round(100 * (1 - (i1 - i0) / max(1, s1 - s0)))
        S["cpu"] = (i1, s1)
        rt, ru = _mem()
        S["ram"] = round(rt, 1)
        g = _smi()
        if g and not S["gpus"]:
            S["gpus"] = [{"nome": r[0], "mem": _num(r[1])} for r in g]
        S["a"].append([round(time.time() - S["t0"]), c, round(ru, 2), [[_num(x) for x in r[2:6]] for r in g]])
        if len(S["a"]) > 1200:
            S["a"] = S["a"][::2]
    except Exception:
        pass
def _vivo():
    try:
        u = S["a"][-1]
        sys.stderr.write("` + marcaVivo + `" + json.dumps({"t": u[0], "c": u[1], "r": u[2], "rt": S["ram"], "g": u[3], "n": S["gpus"]}) + chr(10))
        sys.stderr.flush()
    except Exception:
        pass
def _laco():
    n = 0
    while True:
        _amostra()
        if n % 3 == 0:
            _vivo()
        n += 1
        time.sleep(3)
def _fim():
    _amostra()
    out = {k: S[k] for k in ("gpus", "a", "ram")}
    print("\n` + marcaTelemetria + `" + json.dumps(out), flush=True)
threading.Thread(target=_laco, daemon=True).start()
atexit.register(_fim)
`

// comTelemetria põe a linha do coletor antes do código do usuário (uma linha só: os números de linha dos
// erros mudam em apenas 1). Se o código tem "from __future__ import", ela vai logo depois: o Python exige
// que esse import venha antes de qualquer outro comando.
func comTelemetria(codigo string, extra ...string) string {
	b64 := base64.StdEncoding.EncodeToString([]byte(telemetriaPy + strings.Join(extra, "")))
	linha := inicioLinha + b64 + `").decode(), {})`
	codigo = strings.TrimPrefix(semTelemetria(codigo), "\ufeff") // marca de ordem de bytes no meio do arquivo é erro de sintaxe
	i := fimDosFuture(codigo)
	if i > 0 && codigo[i-1] != '\n' {
		linha = "\n" + linha + marcaQuebra
	}
	return codigo[:i] + linha + comentarioLinha + "\n" + codigo[i:]
}

// marcaQuebra: o app cortou a linha de cima para entrar ali, e semTelemetria junta de novo.
const marcaQuebra = "  # (linha cortada)"

const inicioLinha = `exec(__import__("base64").b64decode("`

var linhaFuture = regexp.MustCompile(`^from\s+__future__\s+import\b`)

// depois do ";" de um import: espaços e quebras com "\", que não podem sobrar no começo da linha seguinte
var pontoEVirgula = regexp.MustCompile(`^;(?:[ \t\f]|\\\r?\n)*`)

// fimDosFuture devolve a posição logo depois do último "from __future__ import" do começo do código
// (0 se não houver). Antes dele só podem vir linhas vazias, comentários e o texto de documentação.
func fimDosFuture(codigo string) int {
	fim, i := 0, 0
	proximaLinha := func(i int) int {
		if j := strings.IndexByte(codigo[i:], '\n'); j >= 0 {
			return i + j + 1
		}
		return len(codigo)
	}
	doc := false
	for i < len(codigo) {
		c := codigo[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' || c == ';':
			i++
		case c == '#':
			i = proximaLinha(i)
		case linhaFuture.MatchString(codigo[i:]):
			// vai até o fim do comando: pode ter parênteses ou "\" e seguir nas linhas de baixo
			for aberto := 0; i < len(codigo); {
				if codigo[i] == '#' {
					i = proximaLinha(i)
					if aberto <= 0 {
						break
					}
					continue
				}
				if codigo[i] == ';' {
					i += len(pontoEVirgula.FindString(codigo[i:]))
					if i < len(codigo) && !strings.ContainsRune("#\r\n", rune(codigo[i])) {
						break // o que segue na linha é outro comando, que pode continuar nas linhas de baixo
					}
					continue
				}
				if codigo[i] == '(' {
					aberto++
				} else if codigo[i] == ')' {
					aberto--
				} else if codigo[i] == '\n' && aberto <= 0 && !strings.HasSuffix(strings.TrimRight(codigo[:i], "\r"), `\`) {
					i++
					break
				}
				i++
			}
			fim = i
		case !doc && inicioTexto.MatchString(codigo[i:]):
			doc = true
			ini := inicioTexto.FindString(codigo[i:])
			aspas := strings.TrimLeft(ini, "rRuU")
			i += len(ini)
			for i < len(codigo) && !strings.HasPrefix(codigo[i:], aspas) {
				if codigo[i] == '\\' {
					i++
				}
				i++
			}
			i += len(aspas)
		default:
			return fim
		}
	}
	return fim
}

var inicioTexto = regexp.MustCompile(`^[rRuU]?("""|'''|"|')`)

// semTelemetria tira a linha do coletor (ao abrir um notebook enviado pelo app).
func semTelemetria(codigo string) string {
	for ini := 0; ini < len(codigo); {
		fim := len(codigo)
		if j := strings.IndexByte(codigo[ini:], '\n'); j >= 0 {
			fim = ini + j + 1
		}
		l := strings.TrimRight(codigo[ini:fim], "\r\n")
		if strings.HasPrefix(l, inicioLinha) && (strings.HasSuffix(l, comentarioLinha) || strings.HasSuffix(l, comentarioAntigo)) {
			antes := codigo[:ini]
			if strings.HasSuffix(l, marcaQuebra+comentarioLinha) {
				antes = strings.TrimRight(antes, "\r\n")
			}
			return antes + codigo[fim:]
		}
		ini = fim
	}
	return codigo
}

// separarTelemetria tira do log as linhas marcadas e devolve o JSON da final.
func separarTelemetria(log string) (string, json.RawMessage) {
	if strings.Contains(log, marcaVivo) {
		ls := strings.Split(log, "\n")
		fica := ls[:0]
		for _, l := range ls {
			if !strings.Contains(l, marcaVivo) {
				fica = append(fica, l)
			}
		}
		log = strings.Join(fica, "\n")
	}
	i := strings.LastIndex(log, marcaTelemetria)
	if i < 0 {
		return log, nil
	}
	resto := log[i+len(marcaTelemetria):]
	fim := strings.IndexByte(resto, '\n')
	if fim < 0 {
		fim = len(resto)
	}
	bruto := strings.TrimSpace(resto[:fim])
	limpo := strings.TrimRight(log[:i], "\n") + "\n" + strings.TrimLeft(resto[fim:], "\n")
	if !json.Valid([]byte(bruto)) {
		return limpo, nil
	}
	return strings.TrimRight(limpo, "\n") + "\n", json.RawMessage(bruto)
}

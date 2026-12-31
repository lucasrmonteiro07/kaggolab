// Guardar modelos na conta: os pesos baixados num trabalho (Hugging Face, torch hub ou pastas que o script
// declarar) ficam guardados num notebook privado de cache na conta do Kaggle. Na execução seguinte o app
// anexa esse cache e o script encontra os arquivos no lugar, sem baixar de novo.
//
// Como funciona:
//  1. Ao enviar, o app junta à linha da telemetria um trecho que, se o cache estiver anexado, recria as
//     pastas guardadas com links para /kaggle/input (instantâneo, nada é copiado).
//  2. Quando o script termina, se apareceram arquivos novos nessas pastas, o trecho copia tudo para
//     /kaggle/working/kaggolab_cache (o app esconde essa pasta dos "arquivos gerados").
//  3. O app vê o cache na saída e roda, na CPU (sem gastar cota), o notebook "kaggolab-cache-<trabalho>",
//     que anexa a saída do trabalho e copia o cache para a própria saída. É ele que fica guardado.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const pastaCache = "kaggolab_cache"
const prefixoCache = "kaggolab-cache-"

// pastas guardadas por padrão: onde o Hugging Face e o torch hub põem o que baixam
var pastasPadrao = []string{"~/.cache/huggingface", "~/.cache/torch"}

// "# kaggolab: guardar /tmp/Wan2GP/ckpts" no script acrescenta uma pasta
var linhaGuardar = regexp.MustCompile(`(?m)^\s*#\s*kaggolab:\s*guardar\s+(\S.*?)\s*$`)

func slugCache(slug string) string { return slugDe("kaggolab cache " + slug) }

func ehCache(slug string) bool { return strings.HasPrefix(slug, prefixoCache) }

func pastasDoScript(codigo string) []string {
	ps := append([]string{}, pastasPadrao...)
	for _, m := range linhaGuardar.FindAllStringSubmatch(codigo, -1) {
		for _, p := range strings.Fields(m[1]) {
			if strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~/") {
				ps = append(ps, p)
			}
		}
	}
	return ps
}

// trecho Python que roda junto com a telemetria (CFG é trocado pelo JSON {"id", "pastas"})
const cachePy = `
def _kgl_cache(CFG):
    import os, json, shutil, atexit
    C = json.loads(CFG)
    PASTAS = []
    for p in C["pastas"]:
        p = os.path.abspath(os.path.expanduser(p))
        if p not in PASTAS and not any(p.startswith(q + os.sep) for q in PASTAS):
            PASTAS.append(p)
    # token do Hugging Face (login() grava na mesma pasta dos modelos): nunca vai para a saída nem volta dela
    SEGREDOS = ("token", "stored_tokens")
    ENT, SAI = "/kaggle/input", "/kaggle/working/" + "` + pastaCache + `"
    def gb(n):
        return f"{n / 1e9:.1f} GB"
    base = None
    for raiz, dirs, arqs in os.walk(ENT):
        if raiz[len(ENT):].count(os.sep) > 5:
            dirs[:] = []
            continue
        if os.path.basename(raiz) == "` + pastaCache + `" and "manifesto.json" in arqs:
            try:
                m = json.load(open(os.path.join(raiz, "manifesto.json")))
            except Exception:
                continue
            if m.get("id") == C["id"]:
                base = raiz
                break
    RESTAURADOS, LIMPAR = {}, False
    if base:
        import time
        from concurrent.futures import ThreadPoolExecutor
        t0 = time.time()
        copias = []
        for pasta, nome in m["pastas"].items():
            orig = os.path.join(base, nome)
            for raiz, dirs, arqs in os.walk(orig):
                destino = os.path.join(pasta, os.path.relpath(raiz, orig))
                os.makedirs(destino, exist_ok=True)
                for a in arqs:
                    if a in SEGREDOS:
                        LIMPAR = True  # guardado por uma versão antiga do app: grava de novo, sem ele
                        continue
                    d = os.path.join(destino, a)
                    if not os.path.lexists(d):
                        copias.append((os.path.join(raiz, a), d))
        # copia para o disco da máquina: ler o modelo aos pedaços direto de /kaggle/input é muito lento
        def _copiar(par):
            shutil.copyfile(*par)
            return par[1], os.path.getsize(par[1])
        with ThreadPoolExecutor(8) as ex:
            for d, tam in ex.map(_copiar, copias):
                RESTAURADOS[d] = tam
        for pasta, rel, alvo in m.get("links", []):
            d = os.path.join(pasta, rel)
            if not os.path.lexists(d):
                os.makedirs(os.path.dirname(d), exist_ok=True)
                os.symlink(alvo, d)
        t = sum(RESTAURADOS.values())
        print(f"[kaggolab] modelos guardados na conta: {len(RESTAURADOS)} arquivo(s), {gb(t)} prontos em {time.time() - t0:.0f} s, sem baixar", flush=True)
    else:
        print("[kaggolab] nenhum modelo guardado ainda: o que este trabalho baixar fica guardado para a próxima vez", flush=True)

    FORA = set(m.get("fora", [])) if base else set()

    def _guardar():
        itens, links, novos = [], [], 0
        for pasta in PASTAS:
            for raiz, dirs, arqs in os.walk(pasta):
                for a in arqs:
                    if a in SEGREDOS or a.endswith((".incomplete", ".lock")):
                        continue
                    p = os.path.join(raiz, a)
                    rel = os.path.relpath(p, pasta)
                    if os.path.islink(p):
                        links.append([pasta, rel, os.readlink(p)])
                    elif os.path.isfile(p):
                        tam = os.path.getsize(p)
                        itens.append((p, pasta, rel, tam))
                        if p not in FORA and RESTAURADOS.get(p) != tam:
                            novos += tam
        if novos < 10e6 and not LIMPAR:  # nada novo (ou só arquivinhos de controle): o que está guardado continua valendo
            return
        usado = 0
        for raiz, dirs, arqs in os.walk("/kaggle/working"):
            if raiz.startswith(SAI):
                continue
            for a in arqs:
                try:
                    usado += os.path.getsize(os.path.join(raiz, a))
                except OSError:
                    pass
        livre, cabe, fora, total = min(19.5e9 - usado, shutil.disk_usage("/kaggle/working").free - 1e9), [], [], 0
        for it in itens:
            if total + it[3] <= livre:
                cabe.append(it)
                total += it[3]
            else:
                fora.append(it)
        if not cabe:
            print("[kaggolab] os modelos não cabem no limite de 20 GB de saída do Kaggle: não foram guardados", flush=True)
            return
        print(f"[kaggolab] guardando os modelos ({gb(total)}) para a próxima vez...", flush=True)
        shutil.rmtree(SAI, ignore_errors=True)
        nomes = {pasta: f"p{i}" for i, pasta in enumerate(PASTAS)}
        man = {"id": C["id"], "pastas": {}, "links": links, "fora": [it[0] for it in fora]}
        for p, pasta, rel, t in cabe:
            man["pastas"][pasta] = nomes[pasta]
            d = os.path.join(SAI, nomes[pasta], rel)
            os.makedirs(os.path.dirname(d), exist_ok=True)
            try:
                os.link(p, d)  # mesmo disco: não ocupa espaço de novo
            except OSError:
                shutil.copyfile(p, d)
        json.dump(man, open(os.path.join(SAI, "manifesto.json"), "w"))
        print(f"[kaggolab] {len(cabe)} arquivo(s) de modelo ({gb(total)}) prontos para guardar na sua conta", flush=True)
        if fora:
            print(f"[kaggolab] {len(fora)} arquivo(s) ({gb(sum(it[3] for it in fora))}) ficaram de fora: passam do limite de 20 GB de saída do Kaggle e continuam sendo baixados", flush=True)

    def _fim():
        try:
            _guardar()
        except Exception as e:
            print(f"[kaggolab] não consegui guardar os modelos: {e}", flush=True)
    atexit.register(_fim)
`

// trechoCache devolve o código que liga o cache (vai junto da telemetria, na mesma linha)
func trechoCache(slug, codigo string) string {
	cfg, _ := json.Marshal(map[string]any{"id": slugCache(slug), "pastas": pastasDoScript(codigo)})
	q, _ := json.Marshal(string(cfg))
	return cachePy + "try:\n    _kgl_cache(" + string(q) + ")\nexcept Exception as _e:\n    print('[kaggolab] cache de modelos desligado:', _e, flush=True)\n"
}

// cachePronto diz se o notebook de cache do trabalho existe e terminou bem (só então ele é anexado)
func cachePronto(slug string) bool {
	s, err := situacao(slugCache(slug))
	return err == nil && s.Status == "COMPLETE"
}

// guardarCache roda o notebook de cache, se a última execução do trabalho deixou modelos novos na saída
func guardarCache(slug string) (string, error) {
	if ehColab(slug) || ehCache(slug) {
		return "", nil
	}
	u, err := meuUsuario()
	if err != nil {
		return "", err
	}
	tem, err := saidaTemCache(u, slug)
	if err != nil || !tem {
		return "", err
	}
	cs := slugCache(slug)
	codigo := fmt.Sprintf(`import json, os, shutil
ID = %q
for raiz, dirs, arqs in os.walk("/kaggle/input"):
    if os.path.basename(raiz) == %q and "manifesto.json" in arqs and json.load(open(os.path.join(raiz, "manifesto.json"))).get("id") == ID:
        shutil.copytree(raiz, "/kaggle/working/" + %q)
        t = sum(os.path.getsize(os.path.join(r, a)) for r, _, aa in os.walk("/kaggle/working") for a in aa)
        print(f"cache guardado: {t / 1e9:.1f} GB")
        break
else:
    raise SystemExit("o trabalho não deixou modelos para guardar")
`, cs, pastaCache, pastaCache)
	req := map[string]any{
		"slug":                   u + "/" + cs,
		"newTitle":               "kaggolab cache " + strings.ReplaceAll(slug, "-", " "),
		"text":                   codigo,
		"language":               "python",
		"kernelType":             "script",
		"isPrivate":              true,
		"enableInternet":         false,
		"enableGpu":              false,
		"enableTpu":              false,
		"datasetDataSources":     []string{},
		"modelDataSources":       []string{},
		"competitionDataSources": []string{},
		"kernelDataSources":      []string{u + "/" + slug},
	}
	var r struct {
		Ref, Error           string
		InvalidKernelSources []string `json:"invalidKernelSources"`
	}
	if err := chamar("kernels.KernelsApiService", "SaveKernel", req, &r); err != nil {
		return "", err
	}
	if r.Error != "" {
		return "", errors.New("Kaggle: " + r.Error)
	}
	if len(r.InvalidKernelSources) > 0 {
		return "", errors.New("o Kaggle não deixou anexar a saída do trabalho ao cache")
	}
	return cs, nil
}

// saidaTemCache procura o manifesto do cache entre os arquivos da saída
func saidaTemCache(u, slug string) (bool, error) {
	token := ""
	for pag := 0; pag < 20; pag++ {
		req := map[string]any{"userName": u, "kernelSlug": slug, "pageSize": 200}
		if token != "" {
			req["pageToken"] = token
		}
		var r struct {
			Files []struct {
				FileName string `json:"fileName"`
			} `json:"files"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := chamar("kernels.KernelsApiService", "ListKernelSessionOutput", req, &r); err != nil {
			return false, err
		}
		for _, f := range r.Files {
			if f.FileName == pastaCache+"/manifesto.json" {
				return true, nil
			}
		}
		if r.NextPageToken == "" {
			return false, nil
		}
		token = r.NextPageToken
	}
	return false, nil
}

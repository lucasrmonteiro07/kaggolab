package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// kaggleFalso imita a API: guarda os envios e devolve o que o teste mandar.
type kaggleFalso struct {
	mu        sync.Mutex
	notebooks map[string]map[string]any // slug -> metadata
	enviados  []map[string]any
	apagados  []string
	status    string
	arquivos  map[string]string // nome -> conteúdo
	cortar    bool              // fecha a conexão no meio do arquivo
	baixou    int
	consultas map[string]int                 // quantas vezes o GetKernel foi pedido, por slug
	falha     func(slug string, vez int) int // código HTTP do GetKernel (0 = responde certo, 200 = resposta vazia)
	log       string
}

func novoKaggleFalso(t *testing.T) *kaggleFalso {
	t.Helper()
	k := &kaggleFalso{notebooks: map[string]map[string]any{}, status: "COMPLETE", arquivos: map[string]string{}, consultas: map[string]int{}}
	var s *httptest.Server
	s = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k.mu.Lock()
		defer k.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/arq/") {
			k.baixou++
			c := k.arquivos[strings.TrimPrefix(r.URL.Path, "/arq/")]
			w.Header().Set("Content-Length", fmt.Sprint(len(c)))
			if k.cortar {
				c = c[:len(c)/2]
			}
			_, _ = w.Write([]byte(c))
			return
		}
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		slug, _ := p["kernelSlug"].(string)
		var v any = map[string]any{}
		switch filepath.Base(r.URL.Path) {
		case "IntrospectToken":
			v = map[string]any{"active": true, "username": "fulano"}
		case "GetKernel":
			k.consultas[slug]++
			if k.falha != nil {
				if c := k.falha(slug, k.consultas[slug]); c != 0 {
					w.WriteHeader(c)
					return
				}
			}
			m := k.notebooks[slug]
			if m == nil {
				w.WriteHeader(403)
				return
			}
			v = map[string]any{"metadata": m, "blob": map[string]any{"source": "print(1)"}}
		case "SaveKernel":
			k.enviados = append(k.enviados, p)
			v = map[string]any{"ref": p["slug"], "versionNumber": 1}
		case "GetKernelSessionStatus":
			v = map[string]any{"status": k.status}
		case "ListKernelSessionOutput":
			fs := []map[string]any{}
			nomes := []string{}
			for n := range k.arquivos {
				nomes = append(nomes, n)
			}
			sort.Strings(nomes)
			for _, n := range nomes {
				fs = append(fs, map[string]any{"fileName": n, "url": s.URL + "/arq/" + url.PathEscape(n)})
			}
			v = map[string]any{"files": fs, "log": k.log}
		case "DeleteKernel":
			k.apagados = append(k.apagados, slug)
			delete(k.notebooks, slug)
		}
		_ = json.NewEncoder(w).Encode(v)
	}))
	antes := apiBase
	apiBase = s.URL + "/v1/"
	usuario = ""
	t.Setenv("KAGGLE_API_TOKEN", "KGAT_token_falso_de_teste_123")
	pastaDeTeste(t)
	vistas = map[string]versaoVista{}
	pausaConferir = 0
	t.Cleanup(func() { s.Close(); apiBase = antes; usuario = "" })
	return k
}

// pastaDeTeste troca a pasta do usuário: nenhum teste toca nos arquivos de verdade.
func pastaDeTeste(t *testing.T) string {
	d := t.TempDir()
	t.Setenv("USERPROFILE", d)
	t.Setenv("HOME", d)
	return d
}

func script(slug string, versao int) map[string]any {
	return map[string]any{"slug": slug, "ref": "fulano/" + slug, "kernelType": "script", "language": "python", "isPrivate": true, "currentVersionNumber": versao}
}

func TestNaoSubstituiNotebookDoSite(t *testing.T) {
	for nome, muda := range map[string]func(map[string]any){
		"notebook": func(m map[string]any) { m["kernelType"] = "notebook" },
		"público":  func(m map[string]any) { delete(m, "isPrivate") },
		"R":        func(m map[string]any) { m["language"] = "r" },
	} {
		k := novoKaggleFalso(t)
		m := script("minha-analise", 7)
		muda(m)
		k.notebooks["minha-analise"] = m
		for _, slug := range []string{"minha-analise", ""} { // aberto pela lista e só pelo nome (assistentes)
			e, err := rodar(Pedido{Slug: slug, Titulo: "Minha análise", Codigo: "print(1)"})
			if err != nil {
				t.Fatal(nome, err)
			}
			if e.Slug != "minha-analise-kaggolab" || e.Aviso == "" {
				t.Fatalf("%s: enviou para %q, aviso %q", nome, e.Slug, e.Aviso)
			}
		}
	}
}

func TestAtualizaOProprioScript(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["meu-treino"] = script("meu-treino", 3)
	e, err := rodar(Pedido{Slug: "meu-treino", Titulo: "Meu treino", Codigo: "print(1)"})
	if err != nil || e.Slug != "meu-treino" || e.Aviso != "" {
		t.Fatal(e, err)
	}
}

func TestNomeColabNoKaggle(t *testing.T) {
	novoKaggleFalso(t)
	e, err := rodar(Pedido{Provedor: "kaggle", Titulo: "Colab teste de GPU com um nome bem comprido até 50", Codigo: "print(1)"})
	if err != nil {
		t.Fatal(err)
	}
	if ehColab(e.Slug) || !strings.HasPrefix(e.Slug, "kaggle-colab-teste") || len(e.Slug) > 50 {
		t.Fatalf("slug = %q", e.Slug)
	}
}

func TestMidiaTrocaDepoisDeRodarDeNovo(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["video"] = script("video", 1)
	k.arquivos["video.mp4"] = "primeiro"
	chave = "c"
	ver := func(faixa string) string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/midia/video/video.mp4?k=c", nil)
		if faixa != "" {
			r.Header.Set("Range", faixa)
		}
		midia(w, r)
		return w.Body.String()
	}
	if s := ver(""); s != "primeiro" {
		t.Fatal(s)
	}
	if ver(""); k.baixou != 1 {
		t.Fatalf("baixou %d vezes a mesma execução", k.baixou)
	}
	k.mu.Lock()
	k.arquivos["video.mp4"] = "segundo!"
	k.notebooks["video"]["currentVersionNumber"] = 2
	k.mu.Unlock()
	esquecerVersao("video")
	if s := ver("bytes=2-"); s != "imeiro" {
		t.Fatalf("a continuação trocou de vídeo no meio: %q", s)
	}
	if s := ver(""); s != "segundo!" {
		t.Fatalf("mostrou o vídeo antigo: %q", s)
	}
}

func TestDownloadCortadoNaoFica(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["video"] = script("video", 1)
	k.arquivos["video.mp4"] = "conteudo inteiro"
	k.cortar = true
	if _, _, err := baixarSaida("video", nil); err == nil {
		t.Fatal("download cortado passou como bom")
	}
	l, _ := os.ReadDir(pastaDownloads("video"))
	if len(l) != 0 {
		t.Fatalf("sobrou %v", l)
	}
	k.mu.Lock()
	k.cortar = false
	k.mu.Unlock()
	if _, n, err := baixarSaida("video", nil); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Sem saber se o nome está livre, o app não envia: poderia trocar um notebook do site.
func TestNaoEnviaSemConferirONome(t *testing.T) {
	for _, codigo := range []int{200, 401, 429, 500, 503} {
		for _, onde := range []string{"minha-analise", "minha-analise-kaggolab"} { // a primeira e a segunda consulta
			k := novoKaggleFalso(t)
			for _, s := range []string{"minha-analise", "minha-analise-kaggolab"} {
				k.notebooks[s] = script(s, 1)
				k.notebooks[s]["kernelType"] = "notebook"
			}
			k.falha = func(slug string, _ int) int {
				if slug == onde {
					return codigo
				}
				return 0
			}
			_, err := rodar(Pedido{Titulo: "Minha análise", Codigo: "print(1)"})
			if err == nil || !strings.Contains(err.Error(), "conferir") || len(k.enviados) != 0 {
				t.Errorf("%d em %s: erro %v, enviados %d", codigo, onde, err, len(k.enviados))
			}
		}
	}
}

func TestConfereDeNovoSeFalharUmaVez(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["minha-analise"] = script("minha-analise", 1)
	k.notebooks["minha-analise"]["kernelType"] = "notebook"
	k.falha = func(_ string, vez int) int {
		if vez == 1 {
			return 503
		}
		return 0
	}
	e, err := rodar(Pedido{Titulo: "Minha análise", Codigo: "print(1)"})
	if err != nil || e.Slug != "minha-analise-kaggolab" {
		t.Fatal(e, err)
	}
}

func TestNomeLivre(t *testing.T) {
	for _, codigo := range []int{403, 404} {
		k := novoKaggleFalso(t)
		k.falha = func(string, int) int { return codigo }
		if e, err := rodar(Pedido{Titulo: "Nome livre", Codigo: "print(1)"}); err != nil || e.Slug != "nome-livre" {
			t.Fatal(codigo, e, err)
		}
	}
}

func TestCopiasDeNomesCompridosNaoSeMisturam(t *testing.T) {
	k := novoKaggleFalso(t)
	vistos := map[string]bool{}
	for _, titulo := range []string{"Previsao de vendas por loja e categoria parte 1", "Previsao de vendas por loja e categoria parte 2"} {
		s := slugDe(titulo)
		k.notebooks[s] = script(s, 1)
		k.notebooks[s]["kernelType"] = "notebook"
		k.notebooks[s]["title"] = titulo
		e, err := rodar(Pedido{Slug: s, Titulo: titulo, Codigo: "print(1)"})
		if err != nil {
			t.Fatal(err)
		}
		if vistos[e.Slug] || len([]rune(e.Titulo)) > 50 || slugDe(e.Titulo) != e.Slug || !strings.HasSuffix(e.Slug, "-kaggolab") {
			t.Fatalf("cópia %q em %q", e.Titulo, e.Slug)
		}
		vistos[e.Slug] = true
		if e2, _ := rodar(Pedido{Titulo: titulo, Codigo: "print(2)"}); e2.Slug != e.Slug {
			t.Fatalf("rodar de novo foi para outra cópia: %q e %q", e.Slug, e2.Slug)
		}
		if n := nomeCopiaAoAbrir(t, s); n != e.Titulo {
			t.Fatalf("abrir disse %q e rodar usou %q", n, e.Titulo)
		}
	}
	k.notebooks["curto"] = script("curto", 1)
	k.notebooks["curto"]["title"] = "Curto"
	if n := nomeCopiaAoAbrir(t, "curto"); n != "" {
		t.Fatalf("script do app não precisa de cópia: %q", n)
	}
	k.notebooks["curto"]["kernelType"] = "notebook"
	if n := nomeCopiaAoAbrir(t, "curto"); n != "Curto Kaggolab" {
		t.Fatalf("nome curto: %q", n)
	}
}

func nomeCopiaAoAbrir(t *testing.T, slug string) string {
	t.Helper()
	n, err := abrirNotebook(slug)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(n)
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	s, _ := m["nomeCopia"].(string)
	return s
}

// Notebook apagado e criado de novo com o mesmo nome volta à versão 1: o arquivo local é do antigo.
func TestMidiaDepoisDeApagarERecriar(t *testing.T) {
	for _, peloApp := range []bool{true, false} {
		k := novoKaggleFalso(t)
		k.notebooks["video"] = script("video", 1)
		k.arquivos["video.mp4"] = "antigo"
		if s := verMidia("video", "video.mp4"); s != "antigo" {
			t.Fatal(s)
		}
		if peloApp {
			if err := apagarNotebook("video"); err != nil {
				t.Fatal(err)
			}
			if len(lerBaixados()["video"]) != 0 {
				t.Fatal("apagar não limpou o registro")
			}
			if s := verMidia("video", "video.mp4"); s != "antigo" { // o arquivo local continua disponível
				t.Fatal(s)
			}
		} else {
			delete(k.notebooks, "video") // apagado no site
		}
		if _, err := rodar(Pedido{Titulo: "Video", Codigo: "print(1)"}); err != nil {
			t.Fatal(err)
		}
		k.notebooks["video"] = script("video", 1)
		k.arquivos["video.mp4"] = "NOVO"
		if s := verMidia("video", "video.mp4"); s != "NOVO" {
			t.Fatalf("pelo app %v: mostrou %q", peloApp, s)
		}
	}
}

func verMidia(slug, nome string) string {
	chave = "c"
	w := httptest.NewRecorder()
	midia(w, httptest.NewRequest("GET", "/midia/"+slug+"/"+url.PathEscape(nome)+"?k=c", nil))
	return w.Body.String()
}

func TestNomeProibidoNoWindowsNaoParaODownload(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["treino"] = script("treino", 1)
	nomes := []string{"aux.txt", "epoca:1.txt", "epoca?1.txt", "epoca_1.txt", "fim. ", "modelo.pt", "p:1/x.bin", `sub\y.bin`}
	for _, n := range nomes {
		k.arquivos[n] = "dentro de " + n
	}
	dest, n, err := baixarSaida("treino", nil)
	if err != nil || n != len(nomes) {
		t.Fatal(n, err)
	}
	for _, n := range nomes {
		antes := k.baixou
		if s := verMidia("treino", n); s != "dentro de "+n || k.baixou != antes {
			t.Errorf("%s: %q, baixou de novo %d vez(es)", n, s, k.baixou-antes)
		}
	}
	for _, n := range []string{"modelo.pt", "epoca_1.txt"} { // nome bom não muda
		if !existe(filepath.Join(dest, n)) {
			t.Errorf("falta %s", n)
		}
	}
}

func TestFalhaEmUmArquivoNaoParaOsOutros(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["treino"] = script("treino", 1)
	k.arquivos["a.txt"] = "a"
	k.arquivos["b.txt"] = "b"
	k.log = "console"
	dest := pastaDownloads("treino")
	_ = os.MkdirAll(filepath.Join(dest, "a.txt", "ocupado"), 0o755) // a troca do arquivo falha
	_, n, err := baixarSaida("treino", nil)
	if err == nil || !strings.Contains(err.Error(), "a.txt") || strings.Contains(err.Error(), "b.txt") || n != 1 {
		t.Fatal(n, err)
	}
	if !existe(filepath.Join(dest, "b.txt")) || !existe(filepath.Join(dest, arquivoConsole)) {
		t.Fatal("parou no primeiro erro")
	}
	if b := lerBaixados()["treino"]; b["b.txt"] != 1 || b["a.txt"] != 0 {
		t.Fatal(b)
	}
}

func TestConexaoParadaNaoRepeteAEspera(t *testing.T) {
	soltar := make(chan struct{})
	pedidos := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/arq/") {
			pedidos++
			select {
			case <-soltar:
			case <-r.Context().Done():
			}
			return
		}
		fs := []map[string]any{}
		for _, n := range []string{"a", "b", "c"} {
			fs = append(fs, map[string]any{"fileName": n, "url": "http://" + r.Host + "/arq/" + n})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"files": fs, "active": true, "username": "fulano"})
	}))
	novoKaggleFalso(t)
	apiBase = s.URL + "/"
	antes := paradoMax
	paradoMax = 50 * time.Millisecond
	defer func() { paradoMax = antes; close(soltar); s.Close() }()
	if _, _, err := baixarSaida("treino", nil); err == nil || pedidos != 1 {
		t.Fatal(pedidos, err)
	}
}

// Servidor dos arquivos fora do ar: a espera para conectar não pode se repetir em cada arquivo.
func TestSemConexaoNaoTentaOsSeguintes(t *testing.T) {
	espera := &url.Error{Op: "Get", URL: "x", Err: context.DeadlineExceeded}
	recusa := &url.Error{Op: "Get", URL: "x", Err: &net.OpError{Op: "dial", Err: errors.New("recusou")}}
	for _, e := range []error{espera, recusa} {
		if !errors.Is(motivoRede(context.Background(), e), errParou) {
			t.Errorf("seguiria tentando depois de: %v", e)
		}
	}
	if errors.Is(motivoRede(context.Background(), errors.New("404")), errParou) {
		t.Error("um arquivo com erro pararia os outros")
	}
}

func TestConsoleNaoCobreOLogDoCodigo(t *testing.T) {
	k := novoKaggleFalso(t)
	k.notebooks["treino"] = script("treino", 1)
	k.arquivos["log.txt"] = "METRICAS"
	k.log = "console"
	dest, _, err := baixarSaida("treino", nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(dest, "log.txt"))
	b, _ := os.ReadFile(filepath.Join(dest, arquivoConsole))
	if string(a) != "METRICAS" || !strings.Contains(string(b), "console") {
		t.Fatalf("log.txt %q, console %q", a, b)
	}
}

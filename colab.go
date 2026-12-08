// Google Colab: o app usa a linha de comando oficial do Google (google-colab-cli, comando "colab") por baixo.
// Diferente do Kaggle, a máquina do Colab é interativa: o app pede a máquina, roda o código no kernel com a
// saída chegando ao vivo, baixa os arquivos gerados e devolve a máquina. Por isso o trabalho roda dentro do
// app (o app precisa ficar aberto) e os resultados ficam em Downloads\Kaggolab\<slug>.
//
// Os trabalhos do Colab têm slug começando com "colab-"; o resto do app (situação, saída, ao vivo, mídia)
// decide pelo prefixo para qual lado ir.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const prefixoColab = "colab-"
const marcaArquivos = "__AURORA_ARQUIVOS__"

func ehColab(slug string) bool { return strings.HasPrefix(slug, prefixoColab) }

// ---------- a linha de comando ----------

func colabExe() string {
	if p, err := exec.LookPath("colab"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	for _, p := range []string{filepath.Join(home, ".local", "bin", "colab.exe"), filepath.Join(home, ".local", "bin", "colab")} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func comandoColab(ctx context.Context, args ...string) (*exec.Cmd, error) {
	exe := colabExe()
	if exe == "" {
		return nil, errors.New("A linha de comando do Colab não está instalada. No PowerShell: uv tool install google-colab-cli")
	}
	cmd := exec.CommandContext(ctx, exe, args...)
	cmd.Env = append(os.Environ(), "PYTHONUTF8=1", "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1", "COLUMNS=200", "NO_COLOR=1", "TERM=dumb")
	esconder(cmd)
	return cmd, nil
}

// colabSimples roda um comando curto sem entrada (sem login salvo, o colab pede o código e falha no EOF).
func colabSimples(timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd, err := comandoColab(ctx, args...)
	if err != nil {
		return "", err
	}
	out, err := cmd.CombinedOutput()
	s := string(out)
	if strings.Contains(s, "Enter the authorization code") {
		return s, errSemLoginColab
	}
	return s, err
}

var errSemLoginColab = errors.New("Entre com a sua conta Google no Colab primeiro (botão “Colab” no topo).")

// ---------- login ----------

var (
	muLogin    sync.Mutex
	loginCmd   *exec.Cmd
	loginIn    io.WriteCloser
	loginFim   chan error
	loginSaida strings.Builder // protegido por muSaida: o leitor da saída não pode esperar muLogin
	muSaida    sync.Mutex

	muLogado  sync.Mutex
	logadoEm  time.Time
	emailConf string
)

type EstadoColab struct {
	Instalado bool   `json:"instalado"`
	Logado    bool   `json:"logado"`
	Email     string `json:"email,omitempty"`
	Erro      string `json:"erro,omitempty"`
}

var reEmail = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)

func estadoColab() EstadoColab {
	if colabExe() == "" {
		return EstadoColab{Erro: "A linha de comando do Colab não está instalada (uv tool install google-colab-cli)."}
	}
	muLogado.Lock()
	if time.Since(logadoEm) < 10*time.Minute {
		e := emailConf
		muLogado.Unlock()
		return EstadoColab{Instalado: true, Logado: true, Email: e}
	}
	muLogado.Unlock()
	out, err := colabSimples(60*time.Second, "whoami")
	if err != nil {
		if errors.Is(err, errSemLoginColab) {
			return EstadoColab{Instalado: true}
		}
		return EstadoColab{Instalado: true, Erro: ultimasLinhas(out, 3)}
	}
	email := reEmail.FindString(out)
	muLogado.Lock()
	logadoEm, emailConf = time.Now(), email
	muLogado.Unlock()
	return EstadoColab{Instalado: true, Logado: true, Email: email}
}

// colabLoginIniciar abre o fluxo do Google e devolve o endereço da página de login.
func colabLoginIniciar() (string, error) {
	muLogin.Lock()
	defer muLogin.Unlock()
	if loginCmd != nil && loginCmd.Process != nil {
		_ = loginCmd.Process.Kill()
	}
	cmd, err := comandoColab(context.Background(), "whoami")
	if err != nil {
		return "", err
	}
	in, _ := cmd.StdinPipe()
	pr, pw := io.Pipe()
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return "", err
	}
	loginCmd, loginIn, loginFim = cmd, in, make(chan error, 1)
	muSaida.Lock()
	loginSaida.Reset()
	muSaida.Unlock()
	urlCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(pr)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		enviado := false
		for sc.Scan() {
			l := strings.TrimSpace(sc.Text())
			muSaida.Lock()
			loginSaida.WriteString(l + "\n")
			muSaida.Unlock()
			if !enviado && strings.HasPrefix(l, "https://accounts.google.com/") {
				urlCh <- l
				enviado = true
			}
		}
		if !enviado {
			urlCh <- ""
		}
	}()
	fim := loginFim
	go func() { err := cmd.Wait(); pw.Close(); fim <- err }()
	select {
	case u := <-urlCh:
		if u == "" {
			return "", errors.New("O Colab não mostrou a página de login (talvez já esteja conectado).")
		}
		return u, nil
	case <-time.After(60 * time.Second):
		_ = cmd.Process.Kill()
		return "", errors.New("O Colab demorou para responder. Tente de novo.")
	}
}

// colabLoginCodigo entrega o código que o Google mostrou depois do login.
func colabLoginCodigo(codigo string) (EstadoColab, error) {
	codigo = strings.TrimSpace(codigo)
	if codigo == "" || strings.ContainsAny(codigo, " \r\n\t") {
		return EstadoColab{}, errors.New("Cole o código que o Google mostrou depois do login.")
	}
	muLogin.Lock()
	in, fim := loginIn, loginFim
	muLogin.Unlock()
	if in == nil {
		return EstadoColab{}, errors.New("Abra a página de login primeiro.")
	}
	if _, err := io.WriteString(in, codigo+"\n"); err != nil {
		return EstadoColab{}, errors.New("O login expirou. Abra a página de login de novo.")
	}
	_ = in.Close()
	select {
	case err := <-fim:
		muSaida.Lock()
		saida := loginSaida.String()
		muSaida.Unlock()
		muLogin.Lock()
		loginIn, loginCmd = nil, nil
		muLogin.Unlock()
		if err != nil {
			return EstadoColab{}, fmt.Errorf("O Google recusou o código: %s", ultimasLinhas(saida, 2))
		}
		email := reEmail.FindString(saida)
		muLogado.Lock()
		logadoEm, emailConf = time.Now(), email
		muLogado.Unlock()
		return EstadoColab{Instalado: true, Logado: true, Email: email}, nil
	case <-time.After(90 * time.Second):
		return EstadoColab{}, errors.New("O Colab demorou para confirmar o login. Tente de novo.")
	}
}

func ultimasLinhas(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	var boas []string
	for _, l := range ls {
		l = strings.Trim(strings.TrimSpace(l), "|│+-─ ")
		if l != "" {
			boas = append(boas, l)
		}
	}
	if len(boas) > n {
		boas = boas[len(boas)-n:]
	}
	return strings.Join(boas, " · ")
}

// ---------- trabalhos ----------

type eventoVivo struct {
	S string `json:"s"`
	D string `json:"d"`
}

type trabalhoColab struct {
	Slug     string    `json:"slug"`
	Titulo   string    `json:"titulo"`
	Maquina  string    `json:"maquina"`
	Codigo   string    `json:"codigo"`
	Quando   time.Time `json:"quando"`
	Status   string    `json:"status"`
	Falha    string    `json:"falha,omitempty"`
	Internet bool      `json:"internet"`

	mu      sync.Mutex
	eventos []eventoVivo
	aviso   chan struct{} // fechado e trocado a cada evento novo
	parar   context.CancelFunc
}

var (
	muTrab    sync.Mutex
	trabalhos = map[string]*trabalhoColab{}
	indiceOk  bool
)

func arquivoIndice() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kaggolab", "colab.json")
}

// carregarIndice lê o histórico dos trabalhos do Colab (uma vez por processo). Chamar com muTrab travado.
func carregarIndice() {
	if indiceOk {
		return
	}
	indiceOk = true
	b, err := os.ReadFile(arquivoIndice())
	if err != nil {
		return
	}
	var l []*trabalhoColab
	if json.Unmarshal(b, &l) != nil {
		return
	}
	for _, t := range l {
		if t.Status == "QUEUED" || t.Status == "RUNNING" {
			t.Status, t.Falha = "ERROR", "o app foi fechado durante a execução"
		}
		trabalhos[t.Slug] = t
	}
}

// salvarIndice grava o histórico. Chamar com muTrab travado.
func salvarIndice() {
	l := make([]*trabalhoColab, 0, len(trabalhos))
	for _, t := range trabalhos {
		t.mu.Lock()
		c := &trabalhoColab{Slug: t.Slug, Titulo: t.Titulo, Maquina: t.Maquina, Codigo: t.Codigo, Quando: t.Quando, Status: t.Status, Falha: t.Falha, Internet: t.Internet}
		t.mu.Unlock()
		l = append(l, c)
	}
	sort.Slice(l, func(i, j int) bool { return l[i].Quando.After(l[j].Quando) })
	b, _ := json.MarshalIndent(l, "", "  ")
	_ = os.MkdirAll(filepath.Dir(arquivoIndice()), 0o700)
	_ = os.WriteFile(arquivoIndice(), b, 0o600)
}

func acharTrabalho(slug string) *trabalhoColab {
	muTrab.Lock()
	defer muTrab.Unlock()
	carregarIndice()
	return trabalhos[slug]
}

func (t *trabalhoColab) emitir(stream, txt string) {
	t.mu.Lock()
	t.eventos = append(t.eventos, eventoVivo{stream, txt})
	if t.aviso != nil {
		close(t.aviso)
	}
	t.aviso = make(chan struct{})
	t.mu.Unlock()
}

func (t *trabalhoColab) mudar(status, falha string) {
	t.mu.Lock()
	t.Status, t.Falha = status, falha
	if t.aviso != nil {
		close(t.aviso)
	}
	t.aviso = make(chan struct{})
	t.mu.Unlock()
	muTrab.Lock()
	salvarIndice()
	muTrab.Unlock()
}

func (t *trabalhoColab) logTexto() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var b strings.Builder
	for _, e := range t.eventos {
		b.WriteString(e.D)
	}
	return b.String()
}

func flagsMaquinaColab(m string) []string {
	switch {
	case m == "Cpu" || m == "":
		return nil
	case strings.HasPrefix(strings.ToLower(m), "tpu"):
		return []string{"--tpu", "V5E1"}
	default:
		return []string{"--gpu", "T4"}
	}
}

func rodarColab(p Pedido) (Enviado, error) {
	p.Titulo = strings.TrimSpace(p.Titulo)
	if len(p.Titulo) < 3 {
		return Enviado{}, errors.New("Dê um nome ao trabalho.")
	}
	if strings.TrimSpace(p.Codigo) == "" {
		return Enviado{}, errors.New("Não há código para rodar.")
	}
	if len(p.Anexos) > 0 {
		return Enviado{}, errors.New("Os “Dados do Kaggle” só funcionam no Kaggle. Tire os anexos ou rode no Kaggle.")
	}
	if err := checarSintaxe(p.Codigo); err != nil {
		return Enviado{}, err
	}
	if e := estadoColab(); !e.Logado {
		if e.Erro != "" {
			return Enviado{}, errors.New(e.Erro)
		}
		return Enviado{}, errSemLoginColab
	}
	slug := p.Slug
	if !ehColab(slug) {
		slug = prefixoColab + slugDe(p.Titulo)
	}
	muTrab.Lock()
	carregarIndice()
	if v := trabalhos[slug]; v != nil {
		v.mu.Lock()
		ocupado := v.Status == "QUEUED" || v.Status == "RUNNING"
		v.mu.Unlock()
		if ocupado {
			muTrab.Unlock()
			return Enviado{}, errors.New("Esse trabalho já está rodando no Colab. Espere terminar ou desligue a máquina.")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if p.HorasMax > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(p.HorasMax*float64(time.Hour)))
	}
	t := &trabalhoColab{Slug: slug, Titulo: p.Titulo, Maquina: p.Maquina, Codigo: p.Codigo, Quando: time.Now(), Status: "QUEUED", Internet: true, parar: cancel, aviso: make(chan struct{})}
	trabalhos[slug] = t
	salvarIndice()
	muTrab.Unlock()
	go executarColab(ctx, t)
	aviso := ""
	if !p.Internet {
		aviso = "No Colab a máquina sempre tem internet."
	}
	return Enviado{Slug: slug, Versao: 1, Aviso: aviso}, nil
}

// wrapperColab: roda o código do usuário no kernel com a mesma pasta de saída do Kaggle (/kaggle/working, para
// os modelos servirem nos dois), a telemetria do app, e no fim imprime a lista dos arquivos gerados.
func wrapperColab(codigo string) string {
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	return `import os as _os, base64 as _b, json as _j
_os.makedirs("/kaggle/working", exist_ok=True); _os.chdir("/kaggle/working")
_T = {}
exec(_b.b64decode("` + b64(telemetriaPy) + `").decode(), _T)
_src = _b.b64decode("` + b64(codigo) + `").decode()
try:
    _src = get_ipython().transform_cell(_src)  # aceita "!pip install" e "%cd" como num notebook
except Exception:
    pass
try:
    exec(compile(_src, "script.py", "exec"), {"__name__": "__main__"})
finally:
    try:
        _T["_fim"]()
    except Exception:
        pass
    _a = []
    for _r, _d, _f in _os.walk("/kaggle/working"):
        for _x in _f:
            _p = _os.path.join(_r, _x)
            _a.append([_os.path.relpath(_p, "/kaggle/working").replace(_os.sep, "/"), _os.path.getsize(_p)])
    print("` + marcaArquivos + `" + _j.dumps(_a), flush=True)
`
}

func executarColab(ctx context.Context, t *trabalhoColab) {
	defer t.parar()
	sessao := "kgl-" + aleatorio(3)
	dest := pastaDownloads(t.Slug)
	_ = os.MkdirAll(dest, 0o755)
	falhar := func(msg string) {
		t.emitir("stderr", "[kaggolab] "+msg+"\n")
		t.mudar("ERROR", msg)
		_ = os.WriteFile(filepath.Join(dest, "log.txt"), []byte(t.logTexto()), 0o644)
	}

	// 1) pedir a máquina
	t.emitir("stderr", "[kaggolab] pedindo a máquina ao Colab…\n")
	ctxNova, c1 := context.WithTimeout(ctx, 10*time.Minute)
	cmd, err := comandoColab(ctxNova, append([]string{"new", "-s", sessao}, flagsMaquinaColab(t.Maquina)...)...)
	if err != nil {
		c1()
		falhar(err.Error())
		return
	}
	out, err := cmd.CombinedOutput()
	c1()
	if err != nil || !strings.Contains(string(out), "READY") && strings.Contains(strings.ToLower(string(out)), "error") {
		msg := ultimasLinhas(string(out), 2)
		if strings.Contains(string(out), "Enter the authorization code") {
			msg = errSemLoginColab.Error()
		} else if msg == "" {
			msg = fmt.Sprint(err)
		}
		falhar("o Colab não entregou a máquina: " + msg)
		return
	}
	// daqui em diante a máquina existe: devolve sempre, aconteça o que acontecer
	defer func() {
		ctxP, c := context.WithTimeout(context.Background(), 2*time.Minute)
		defer c()
		if cmd, err := comandoColab(ctxP, "stop", "-s", sessao); err == nil {
			_ = cmd.Run()
		}
	}()

	// 2) rodar, com a saída chegando ao vivo
	t.mudar("RUNNING", "")
	arq := filepath.Join(os.TempDir(), "kaggolab-"+aleatorio(4)+".py")
	_ = os.WriteFile(arq, []byte(wrapperColab(t.Codigo)), 0o600)
	defer os.Remove(arq)
	cmd, err = comandoColab(ctx, "exec", "-s", sessao, "-f", arq, "--timeout", "0")
	if err != nil {
		falhar(err.Error())
		return
	}
	so, _ := cmd.StdoutPipe()
	se, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		falhar(err.Error())
		return
	}
	var wg sync.WaitGroup
	ler := func(r io.Reader, stream string) {
		defer wg.Done()
		br := bufio.NewReaderSize(r, 64<<10)
		for {
			l, err := br.ReadString('\n')
			if l != "" {
				t.emitir(stream, l)
			}
			if err != nil {
				return
			}
		}
	}
	wg.Add(2)
	go ler(so, "stdout")
	go ler(se, "stderr")
	wg.Wait()
	errExec := cmd.Wait()
	if ctx.Err() == context.DeadlineExceeded {
		falhar("passou do limite de tempo; a máquina foi desligada")
		return
	}
	if ctx.Err() == context.Canceled {
		falhar("execução interrompida; a máquina foi desligada")
		return
	}

	// 3) baixar o que o código salvou em /kaggle/working
	log := t.logTexto()
	var lista [][2]any
	if i := strings.LastIndex(log, marcaArquivos); i >= 0 {
		resto := log[i+len(marcaArquivos):]
		if j := strings.IndexByte(resto, '\n'); j >= 0 {
			resto = resto[:j]
		}
		_ = json.Unmarshal([]byte(strings.TrimSpace(resto)), &lista)
	}
	for _, it := range lista {
		nome, _ := it[0].(string)
		tam, _ := it[1].(float64)
		alvo := filepath.Join(dest, filepath.FromSlash(nome))
		if rel, err := filepath.Rel(dest, alvo); nome == "" || err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if tam > 2e9 {
			t.emitir("stderr", fmt.Sprintf("[kaggolab] %s tem %.1f GB: grande demais para baixar pelo Colab, ficou de fora\n", nome, tam/1e9))
			continue
		}
		t.emitir("stderr", fmt.Sprintf("[kaggolab] baixando %s (%.1f MB)…\n", nome, tam/1e6))
		_ = os.MkdirAll(filepath.Dir(alvo), 0o755)
		ctxD, c := context.WithTimeout(context.Background(), 30*time.Minute)
		if cmd, err := comandoColab(ctxD, "download", "-s", sessao, "kaggle/working/"+nome, alvo); err == nil {
			if o, err := cmd.CombinedOutput(); err != nil {
				t.emitir("stderr", "[kaggolab] falha ao baixar "+nome+": "+ultimasLinhas(string(o), 1)+"\n")
			}
		}
		c()
	}
	_ = os.WriteFile(filepath.Join(dest, "log.txt"), []byte(semMarcasColab(t.logTexto())), 0o644)
	if errExec != nil {
		t.mudar("ERROR", "o código terminou com erro")
		return
	}
	t.mudar("COMPLETE", "")
}

func semMarcasColab(log string) string {
	ls := strings.Split(log, "\n")
	fica := ls[:0]
	for _, l := range ls {
		if !strings.Contains(l, marcaArquivos) {
			fica = append(fica, l)
		}
	}
	return strings.Join(fica, "\n")
}

func aleatorio(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// ---------- as mesmas operações do Kaggle, para o Colab ----------

func listarColab() []Notebook {
	muTrab.Lock()
	defer muTrab.Unlock()
	carregarIndice()
	l := make([]Notebook, 0, len(trabalhos))
	for _, t := range trabalhos {
		t.mu.Lock()
		l = append(l, Notebook{Slug: t.Slug, Titulo: t.Titulo, UltimaVez: t.Quando.UTC().Format(time.RFC3339), Maquina: t.Maquina, Tipo: "colab", Internet: true})
		t.mu.Unlock()
	}
	return l
}

func abrirColab(slug string) (Notebook, error) {
	t := acharTrabalho(slug)
	if t == nil {
		return Notebook{}, errors.New("Trabalho do Colab não encontrado neste computador.")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return Notebook{Slug: t.Slug, Titulo: t.Titulo, UltimaVez: t.Quando.UTC().Format(time.RFC3339), Maquina: t.Maquina, Tipo: "colab", Internet: true, Codigo: t.Codigo}, nil
}

func situacaoColab(slug string) (Situacao, error) {
	t := acharTrabalho(slug)
	if t == nil {
		return Situacao{}, errors.New("Trabalho do Colab não encontrado neste computador.")
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return Situacao{Status: t.Status, Falha: t.Falha}, nil
}

func saidaColab(slug string) (Saida, error) {
	dest := pastaDownloads(slug)
	var s Saida
	t := acharTrabalho(slug)
	if t != nil {
		t.mu.Lock()
		ativo := t.Status == "QUEUED" || t.Status == "RUNNING"
		t.mu.Unlock()
		if ativo {
			s.Log, s.Telemetria = separarTelemetria(semMarcasColab(t.logTexto()))
			return s, nil
		}
	}
	if b, err := os.ReadFile(filepath.Join(dest, "log.txt")); err == nil {
		s.Log = string(b)
	} else if t != nil {
		s.Log = semMarcasColab(t.logTexto())
	}
	s.Log, s.Telemetria = separarTelemetria(s.Log)
	_ = filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dest, p)
		if rel == "log.txt" {
			return nil
		}
		s.Arquivos = append(s.Arquivos, Arquivo{Nome: filepath.ToSlash(rel)})
		return nil
	})
	return s, nil
}

func pararColab(slug string) error {
	t := acharTrabalho(slug)
	if t == nil {
		return nil
	}
	t.mu.Lock()
	ativo := t.Status == "QUEUED" || t.Status == "RUNNING"
	parar := t.parar
	t.mu.Unlock()
	if ativo && parar != nil {
		parar() // o executor desliga a máquina
		return nil
	}
	muTrab.Lock()
	delete(trabalhos, slug)
	salvarIndice()
	muTrab.Unlock()
	return nil
}

// eventosDesde devolve os eventos a partir de i, se o trabalho acabou e um canal que avisa de novidades.
func (t *trabalhoColab) eventosDesde(i int) ([]eventoVivo, bool, chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var novos []eventoVivo
	if i < len(t.eventos) {
		novos = append(novos, t.eventos[i:]...)
	}
	acabou := t.Status != "QUEUED" && t.Status != "RUNNING"
	if t.aviso == nil {
		t.aviso = make(chan struct{})
	}
	return novos, acabou, t.aviso
}

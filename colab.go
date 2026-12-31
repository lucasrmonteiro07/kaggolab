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
	"strings"
	"sync"
	"time"
)

const prefixoColab = "colab-"
const marcaArquivos = "__AURORA_ARQUIVOS__"

func ehColab(slug string) bool { return strings.HasPrefix(slug, prefixoColab) }

// ---------- a linha de comando ----------

var colabFixo string // só para os testes

func colabExe() string {
	if colabFixo != "" {
		return colabFixo
	}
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
	return colabCtx(context.Background(), timeout, args...)
}

func colabCtx(pai context.Context, timeout time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(pai, timeout)
	defer cancel()
	cmd, err := comandoColab(ctx, args...)
	if err != nil {
		return "", err
	}
	cmd.WaitDelay = 5 * time.Second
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
		falha := ultimasLinhas(out, 3)
		if falha == "" { // sem texto, a página entenderia "sem login"
			falha = err.Error()
		}
		return EstadoColab{Instalado: true, Erro: falha}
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
	Aviso    string    `json:"aviso,omitempty"` // terminou, mas algo precisa de atenção
	Internet bool      `json:"internet"`

	Sessao     string   `json:"sessao,omitempty"` // a máquina em uso
	DonoPID    int      `json:"donoPid,omitempty"`
	DonoInicio int64    `json:"donoInicio,omitempty"` // o Windows reaproveita PIDs: o horário de início diz se é o mesmo
	Desligar   []string `json:"desligar,omitempty"`   // sessões que podem ter ficado ligadas
	Listado    bool     `json:"listado,omitempty"`    // Arquivos vale (trabalhos antigos não tinham a lista)
	Arquivos   []string `json:"arquivos,omitempty"`   // o que veio nesta execução

	Abertas map[string]time.Time `json:"abertas,omitempty"` // das de Desligar, as que o Colab talvez ainda não tenha entregado, e quando foram pedidas

	mu        sync.Mutex
	eventos   []eventoVivo
	aviso     chan struct{} // fechado e trocado a cada evento novo
	parar     context.CancelFunc
	meu       bool // rodando neste processo
	cancelado bool
	fechando  bool // cancelado porque o app está fechando, não pela pessoa
	fase      string
	fim       chan struct{} // fechado quando a máquina já foi desligada e o resultado está gravado
}

var (
	muTrab     sync.Mutex
	trabalhos  = map[string]*trabalhoColab{}
	encerrando bool // a janela está fechando: não aceita trabalho novo (protegido por muTrab)
)

// arquivoIndice tem nome novo desde a 1.5.2: a 1.5.1, se ainda estiver aberta, regrava o colab.json inteiro e
// apagaria as sessões e os donos.
func arquivoIndice() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kaggolab", "colab-2.json")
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
	t.avisar()
	t.mu.Unlock()
}

func (t *trabalhoColab) avisar() { // com t.mu travado
	if t.aviso != nil {
		close(t.aviso)
	}
	t.aviso = make(chan struct{})
}

func (t *trabalhoColab) mudarFase(fase string) {
	t.mu.Lock()
	t.fase = fase
	t.mu.Unlock()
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
	if encerrando {
		muTrab.Unlock()
		return Enviado{}, errors.New("O app está fechando e não aceita trabalhos novos no Colab.")
	}
	var desligar []string
	var abertas map[string]time.Time
	if v := trabalhos[slug]; v != nil {
		if v.ativo() {
			muTrab.Unlock()
			return Enviado{}, errors.New("Esse trabalho já está rodando no Colab. Espere terminar ou desligue a máquina.")
		}
		desligar, abertas = v.Desligar, v.Abertas
	}
	ctx, cancel := context.WithCancel(context.Background())
	t := &trabalhoColab{Slug: slug, Titulo: p.Titulo, Maquina: p.Maquina, Codigo: p.Codigo, Quando: time.Now(), Status: "QUEUED", Internet: true,
		Sessao: "kgl-" + aleatorio(3), DonoPID: os.Getpid(), DonoInicio: meuInicio(), Desligar: desligar, Abertas: abertas, Listado: true,
		parar: cancel, aviso: make(chan struct{}), meu: true, fim: make(chan struct{})}
	mudarIndice(func() { trabalhos[slug] = t })
	_ = os.Remove(filepath.Join(pastaDownloads(slug), arquivoConsole)) // o console da execução anterior não vale para esta
	muTrab.Unlock()
	go executarColab(ctx, t, time.Duration(p.HorasMax*float64(time.Hour)))
	aviso := ""
	if !p.Internet {
		aviso = "No Colab a máquina sempre tem internet."
	}
	return Enviado{Titulo: p.Titulo, Slug: slug, Versao: 1, Aviso: aviso}, nil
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

var (
	esperaRede    = 5 * time.Minute // a conexão caiu: quanto esperar para recuperar os arquivos
	esperaParcial = time.Minute     // idem, quando acabou o tempo do trabalho

	tempoPedido = 10 * time.Minute // quanto esperar o Colab entregar a máquina
)

// executarColab cuida do trabalho do começo ao fim. ctx só é cancelado quando a pessoa manda parar (ou fecha o app).
func executarColab(ctx context.Context, t *trabalhoColab, limite time.Duration) {
	defer close(t.fim)
	defer t.parar()
	sessao := t.Sessao
	go t.vigiarParada(ctx, sessao)
	pedidoCortado := false // o pedido da máquina foi interrompido: o Colab pode tê-la criado sem o app saber
	dest := pastaDownloads(t.Slug)
	_ = os.MkdirAll(dest, 0o755)
	// terminar grava o resultado. A máquina é desligada antes: quando a tela mostra "terminou", ela já não gasta cota.
	terminar := func(ligada bool, status, falha, aviso string, vieram []string) {
		if ctx.Err() != nil && status != "COMPLETE" {
			status, falha = "CANCEL_ACKNOWLEDGED", "execução interrompida"
			t.mu.Lock()
			if t.fechando {
				falha = "o app foi fechado durante a execução"
			}
			t.mu.Unlock()
		}
		ficou := false
		if ligada {
			t.mudarFase("desligando a máquina")
			if achou, err := desligarMaquina(sessao); err != nil {
				ficou = true
				t.emitir("stderr", "[kaggolab] "+avisoLigada(sessao)+"\n")
				if aviso != "" {
					t.emitir("stderr", "[kaggolab] "+aviso+"\n")
				}
				aviso = avisoLigada(sessao)
			} else if pedidoCortado && !achou {
				aviso = avisoTalvezLigada
			} else {
				t.emitir("stderr", "[kaggolab] a máquina foi desligada\n")
			}
		}
		if falha != "" {
			t.emitir("stderr", "[kaggolab] "+falha+"\n")
		}
		_ = os.WriteFile(filepath.Join(dest, arquivoConsole), []byte(semMarcasColab(t.logTexto())), 0o644)
		muTrab.Lock()
		mudarIndice(func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			t.Status, t.Falha, t.Aviso, t.fase = status, falha, aviso, ""
			t.Listado, t.Arquivos = true, vieram
			if ficou {
				t.anotarPendente(sessao, pedidoCortado)
			}
			t.Sessao = ""
			t.avisar()
		})
		muTrab.Unlock()
		_ = os.Remove(arquivoParar(sessao))
	}

	// 1) pedir a máquina. Parar no meio do pedido deixaria uma máquina ligada que ninguém conhece: se a pessoa
	// cancelar agora, o pedido termina e a máquina é desligada em seguida.
	inicio := time.Now()
	t.emitir("stderr", "[kaggolab] pedindo a máquina ao Colab…\n")
	pedido := make(chan struct{})
	go func() {
		select {
		case <-pedido:
		case <-ctx.Done():
			t.emitir("stderr", "[kaggolab] cancelando: esperando o Colab responder para desligar a máquina…\n")
		}
	}()
	out, err := colabSimples(tempoPedido, append([]string{"new", "-s", sessao}, flagsMaquinaColab(t.Maquina)...)...)
	close(pedido)
	if err != nil || !strings.Contains(out, "READY") && strings.Contains(strings.ToLower(out), "error") {
		msg := ultimasLinhas(out, 2)
		if errors.Is(err, errSemLoginColab) {
			msg = errSemLoginColab.Error()
		} else if msg == "" {
			msg = fmt.Sprint(err)
		}
		// se o pedido foi cortado pelo tempo, ou o próprio comando manda conferir, a máquina pode ter sido criada
		pedidoCortado = time.Since(inicio) >= tempoPedido
		aviso := ""
		if rePedidoPerdido.MatchString(out) {
			aviso = avisoTalvezLigada
		}
		terminar(pedidoCortado, "ERROR", "o Colab não entregou a máquina: "+msg, aviso, nil)
		return
	}
	if existe(arquivoParar(sessao)) { // outra janela ou assistente cancelou durante o pedido
		t.cancelar()
	}
	if ctx.Err() != nil {
		terminar(true, "", "", "", nil)
		return
	}

	// 2) rodar, com a saída chegando ao vivo
	muTrab.Lock()
	mudarIndice(func() {
		t.mu.Lock()
		t.Status = "RUNNING"
		t.avisar()
		t.mu.Unlock()
	})
	muTrab.Unlock()
	arq := filepath.Join(os.TempDir(), "kaggolab-"+aleatorio(4)+".py")
	_ = os.WriteFile(arq, []byte(wrapperColab(t.Codigo)), 0o600)
	defer os.Remove(arq)
	ctxExec := ctx
	if limite > 0 {
		var c context.CancelFunc
		ctxExec, c = context.WithTimeout(ctx, max(limite-time.Since(inicio), time.Second))
		defer c()
	}
	errExec := t.rodarNaMaquina(ctxExec, sessao, arq)
	if ctx.Err() != nil {
		terminar(true, "", "", "", nil)
		return
	}
	acabouTempo := ctxExec.Err() != nil

	// 3) baixar o que o código salvou em /kaggle/working. O código imprime a lista quando termina (bem ou mal); sem
	// ela, a conexão caiu no meio: pega o que der pela área de arquivos antes de desligar.
	lista, terminou := listaDoLog(t.logTexto())
	falha, aviso := "", ""
	if !terminou {
		espera := esperaRede
		if acabouTempo {
			falha, espera = "passou do limite de tempo", esperaParcial
		} else {
			falha = "a conexão com a máquina caiu antes de o código terminar (rede ou falta de memória)"
		}
		t.mudarFase("recuperando os arquivos")
		t.emitir("stderr", "[kaggolab] "+falha+"; procurando os arquivos já salvos…\n")
		var err error
		if lista, err = listarRemoto(ctx, sessao, espera); err != nil {
			t.emitir("stderr", "[kaggolab] não consegui listar os arquivos: "+err.Error()+"\n")
			aviso = "Os arquivos dessa execução não foram recuperados: " + err.Error() + "."
		} else if len(lista) > 0 {
			aviso = "Os arquivos podem estar incompletos: o código não chegou ao fim."
		}
	} else if errExec != nil {
		falha = "o código terminou com erro"
	}
	t.mudarFase("baixando os arquivos")
	vieram, perdidos := t.baixarDoColab(ctx, sessao, dest, lista)
	if len(perdidos) > 0 {
		aviso = strings.TrimSpace(fmt.Sprintf("%d arquivo(s) não foram baixados e se perderam: %s. ", len(perdidos), resumoNomes(perdidos)) + aviso)
	}
	if falha != "" {
		terminar(true, "ERROR", falha, aviso, vieram)
		return
	}
	terminar(true, "COMPLETE", "", aviso, vieram)
}

func (t *trabalhoColab) rodarNaMaquina(ctx context.Context, sessao, arq string) error {
	cmd, err := comandoColab(ctx, "exec", "-s", sessao, "-f", arq, "--timeout", "0")
	if err != nil {
		return err
	}
	so, _ := cmd.StdoutPipe()
	se, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return err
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
	return cmd.Wait()
}

// listaDoLog acha a lista de arquivos que o código imprime ao terminar; ok=false se ele não chegou lá.
func listaDoLog(log string) (l []arquivoRemoto, ok bool) {
	i := strings.LastIndex(log, marcaArquivos)
	if i < 0 {
		return nil, false
	}
	resto := log[i+len(marcaArquivos):]
	if j := strings.IndexByte(resto, '\n'); j >= 0 {
		resto = resto[:j]
	}
	var pares [][2]any
	if json.Unmarshal([]byte(strings.TrimSpace(resto)), &pares) != nil {
		return nil, false
	}
	for _, p := range pares {
		nome, _ := p[0].(string)
		tam, _ := p[1].(float64)
		l = append(l, arquivoRemoto{nome, tam})
	}
	return l, true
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
	st := t.Status
	if (st == "QUEUED" || st == "RUNNING") && (t.cancelado || existe(arquivoParar(t.Sessao))) {
		st = "CANCEL_REQUESTED"
	}
	return Situacao{Status: st, Falha: t.Falha, Aviso: t.Aviso, Fase: t.fase}, nil
}

func saidaColab(slug string) (Saida, error) {
	dest := pastaDownloads(slug)
	var s Saida
	t := acharTrabalho(slug)
	if t != nil {
		if t.ativo() {
			if !t.meu {
				s.Log = "[kaggolab] este trabalho está rodando em outra janela ou assistente; a saída aparece aqui quando terminar\n"
				return s, nil
			}
			s.Log, s.Telemetria = separarTelemetria(semMarcasColab(t.logTexto()))
			return s, nil
		}
	}
	listado := t != nil && t.Listado
	console := arquivoConsole
	if !listado && !existe(filepath.Join(dest, console)) { // até a 1.5.1 o console ficava em log.txt
		console = "log.txt"
	}
	if b, err := os.ReadFile(filepath.Join(dest, console)); err == nil {
		s.Log = string(b)
	} else if t != nil {
		s.Log = semMarcasColab(t.logTexto())
	}
	s.Log, s.Telemetria = separarTelemetria(s.Log)
	if listado { // só o que veio nesta execução: na pasta pode haver arquivos de outra
		for _, n := range t.Arquivos {
			if existe(filepath.Join(dest, filepath.FromSlash(n))) {
				s.Arquivos = append(s.Arquivos, Arquivo{Nome: n})
			}
		}
		return s, nil
	}
	_ = filepath.WalkDir(dest, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, _ := filepath.Rel(dest, p)
		if rel == console || strings.HasPrefix(d.Name(), prefixoParcial) {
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
	if t.ativo() {
		if t.meu {
			t.cancelar() // o executor desliga a máquina
			return nil
		}
		// está em outra janela ou assistente: deixa o pedido, e o dono interrompe e desliga. Um "colab stop" daqui se
		// perderia se a máquina ainda estivesse sendo pedida.
		t.mu.Lock()
		sessao := t.Sessao
		t.mu.Unlock()
		if err := os.WriteFile(arquivoParar(sessao), nil, 0o600); err != nil {
			return fmt.Errorf("não consegui pedir para desligar a máquina: %v", err)
		}
		return nil
	}
	muTrab.Lock()
	l := t.pendentes()
	muTrab.Unlock()
	for _, p := range l { // sair da lista sem desligar deixaria a máquina sem ninguém para lembrar dela
		if err := p.desligar(); err != nil {
			return err
		}
	}
	muTrab.Lock()
	mudarIndice(func() { // desligar pode demorar: se nesse tempo rodaram de novo com o mesmo nome, é outro trabalho
		if x := trabalhos[slug]; x != nil && x.Quando.Equal(t.Quando) && !x.ativo() {
			delete(trabalhos, slug)
		}
	})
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

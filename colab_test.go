package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// O próprio programa de teste faz o papel do comando "colab" quando esta variável aponta para uma pasta.
func TestMain(m *testing.M) {
	if d := os.Getenv("KGL_COLAB_FALSO"); d != "" {
		os.Exit(colabFalsoCLI(d, os.Args[1:]))
	}
	os.Exit(m.Run())
}

// colabFalsoCLI imita new/exec/ls/download/stop. A pasta diz como se comportar:
// ligadas/<sessão>, remoto/ (os arquivos da máquina), falhas-<comando> (quantas vezes falhar), saida (o que o exec
// imprime), demora-<comando> (em ms), texto-falha (o que imprimir quando falhar).
func colabFalsoCLI(d string, a []string) int {
	conta := func(nome string) int {
		b, _ := os.ReadFile(filepath.Join(d, nome))
		n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
		return n
	}
	f, _ := os.OpenFile(filepath.Join(d, "comandos"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	fmt.Fprintln(f, strings.Join(a, " "))
	f.Close()
	if a[0] == "whoami" {
		fmt.Println("fulano@example.com")
		return 0
	}
	sessao := a[2]
	ligada := filepath.Join(d, "ligadas", sessao)
	time.Sleep(time.Duration(conta("demora-"+a[0])) * time.Millisecond)
	if n := conta("falhas-" + a[0]); n > 0 {
		os.WriteFile(filepath.Join(d, "falhas-"+a[0]), []byte(strconv.Itoa(n-1)), 0o644)
		if b, err := os.ReadFile(filepath.Join(d, "texto-falha")); err == nil {
			fmt.Println(string(b))
		} else {
			fmt.Println("[colab] Error: sem conexão")
		}
		return 1
	}
	if a[0] != "new" && !existe(ligada) {
		fmt.Printf("[colab] Session '%s' not found.\n", sessao)
		return 1
	}
	switch a[0] {
	case "new":
		os.WriteFile(ligada, nil, 0o644)
		fmt.Println("[colab] Session READY.")
	case "exec":
		b, _ := os.ReadFile(filepath.Join(d, "saida"))
		os.Stdout.Write(b)
		return conta("codigo-exec")
	case "ls":
		l, err := os.ReadDir(filepath.Join(d, "remoto", strings.TrimPrefix(a[3], "kaggle/working")))
		if err != nil {
			fmt.Println("[colab] Error: File or directory not found: " + a[3])
			return 1
		}
		for _, e := range l {
			if e.IsDir() {
				fmt.Println(e.Name() + "/")
			} else {
				fmt.Println(e.Name())
			}
		}
	case "download":
		b, err := os.ReadFile(filepath.Join(d, "remoto", strings.TrimPrefix(a[3], "kaggle/working")))
		if err != nil {
			fmt.Println("[colab] Download failed: 404")
			return 1
		}
		os.WriteFile(a[4], b, 0o644)
	case "stop":
		os.Remove(ligada)
		fmt.Println("[colab] Session terminated.")
	}
	return 0
}

type colabFalso struct {
	t *testing.T
	d string
}

func novoColabFalso(t *testing.T) colabFalso {
	pastaDeTeste(t)
	c := colabFalso{t, t.TempDir()}
	_ = os.MkdirAll(filepath.Join(c.d, "ligadas"), 0o755)
	_ = os.MkdirAll(filepath.Join(c.d, "remoto"), 0o755)
	t.Setenv("KGL_COLAB_FALSO", c.d)
	exe, _ := os.Executable()
	colabFixo, pausaColab, esperaRede, esperaParcial = exe, 20*time.Millisecond, 3*time.Second, 3*time.Second
	muTrab.Lock()
	trabalhos, indiceVisto, encerrando = map[string]*trabalhoColab{}, marcaIndice{}, false
	muTrab.Unlock()
	t.Cleanup(func() {
		encerrarColab(20 * time.Second)
		colabFixo, pausaColab, esperaRede, esperaParcial = "", 3*time.Second, 5*time.Minute, time.Minute
		tempoPedido, prazoPedido = 10*time.Minute, 15*time.Minute
	})
	return c
}

func (c colabFalso) por(nome, txt string) {
	arq := filepath.Join(c.d, nome)
	_ = os.MkdirAll(filepath.Dir(arq), 0o755)
	if err := os.WriteFile(arq, []byte(txt), 0o644); err != nil {
		c.t.Fatal(err)
	}
}

func (c colabFalso) ligadas() int {
	l, _ := os.ReadDir(filepath.Join(c.d, "ligadas"))
	return len(l)
}

func (c colabFalso) comandos() string {
	b, _ := os.ReadFile(filepath.Join(c.d, "comandos"))
	return string(b)
}

func (c colabFalso) rodar() *trabalhoColab {
	c.t.Helper()
	e, err := rodarColab(Pedido{Titulo: "teste", Codigo: "print(1)", Internet: true, HorasMax: 1})
	if err != nil {
		c.t.Fatal(err)
	}
	return acharTrabalho(e.Slug)
}

func (c colabFalso) esperar(t *trabalhoColab) Situacao {
	c.t.Helper()
	select {
	case <-t.fim:
	case <-time.After(40 * time.Second):
		c.t.Fatal("não terminou: " + t.logTexto())
	}
	s, err := situacao(t.Slug)
	if err != nil {
		c.t.Fatal(err)
	}
	return s
}

func (c colabFalso) esperarComando(cmd string) {
	c.t.Helper()
	for i := 0; i < 400; i++ {
		if strings.Contains(c.comandos(), cmd+" ") {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	c.t.Fatal("não rodou " + cmd)
}

func nomes(s Saida) string {
	var l []string
	for _, a := range s.Arquivos {
		l = append(l, a.Nome)
	}
	return strings.Join(l, ",")
}

func TestColabNormal(t *testing.T) {
	c := novoColabFalso(t)
	c.por("remoto/a.txt", "oi")
	c.por("saida", "ok\n"+marcaArquivos+`[["a.txt", 2]]`+"\n")
	tr := c.rodar()
	if s := c.esperar(tr); s.Status != "COMPLETE" || s.Aviso != "" {
		t.Fatalf("%+v", s)
	}
	if c.ligadas() != 0 {
		t.Fatal("a máquina ficou ligada")
	}
	s, _ := saidaColab(tr.Slug)
	if nomes(s) != "a.txt" || strings.Contains(s.Log, marcaArquivos) {
		t.Fatalf("%+v", s)
	}
}

func TestColabDownloadPerdidoAvisa(t *testing.T) {
	c := novoColabFalso(t)
	c.por("remoto/novo.txt", "oi")
	c.por("saida", marcaArquivos+`[["novo.txt", 2], ["sumiu.bin", 5]]`+"\n")
	c.por("falhas-download", "2") // a terceira tentativa dá certo
	velho := filepath.Join(pastaDownloads("colab-teste"), "sumiu.bin")
	_ = os.MkdirAll(filepath.Dir(velho), 0o755)
	_ = os.WriteFile(velho, []byte("da execução anterior"), 0o644)
	tr := c.rodar()
	s := c.esperar(tr)
	if s.Status != "COMPLETE" || !strings.Contains(s.Aviso, "sumiu.bin") || strings.Contains(s.Aviso, "novo.txt") {
		t.Fatalf("%+v", s)
	}
	if sd, _ := saidaColab(tr.Slug); nomes(sd) != "novo.txt" {
		t.Fatalf("arquivos = %s", nomes(sd))
	}
	if b, _ := os.ReadFile(velho); string(b) != "da execução anterior" {
		t.Fatal("mexeu no arquivo antigo")
	}
	if !strings.Contains(s.texto(), "sumiu.bin") {
		t.Fatal("o MCP não avisa")
	}
}

func TestColabConexaoCaiuRecupera(t *testing.T) {
	c := novoColabFalso(t)
	c.por("remoto/pasta/x y.txt", "parcial")
	c.por("saida", "metade\n")
	c.por("codigo-exec", "1")
	c.por("falhas-ls", "3")
	tr := c.rodar()
	s := c.esperar(tr)
	if s.Status != "ERROR" || !strings.Contains(s.Falha, "conexão") || !strings.Contains(s.Aviso, "incompletos") {
		t.Fatalf("%+v", s)
	}
	if sd, _ := saidaColab(tr.Slug); nomes(sd) != "pasta/x y.txt" {
		t.Fatalf("arquivos = %s", nomes(sd))
	}
	if c.ligadas() != 0 || strings.Count(c.comandos(), "exec ") != 1 {
		t.Fatal(c.comandos())
	}
}

func TestColabErroDoCodigoNaoEhConexao(t *testing.T) {
	c := novoColabFalso(t)
	c.por("saida", "Traceback\n"+marcaArquivos+"[]\n")
	c.por("codigo-exec", "1")
	if s := c.esperar(c.rodar()); s.Status != "ERROR" || s.Falha != "o código terminou com erro" {
		t.Fatalf("%+v", s)
	}
}

func TestColabCancelarDuranteOPedido(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-new", "1500")
	tr := c.rodar()
	c.esperarComando("new")
	if err := pararColab(tr.Slug); err != nil {
		t.Fatal(err)
	}
	if s, _ := situacao(tr.Slug); s.Status != "CANCEL_REQUESTED" {
		t.Fatalf("%+v", s)
	}
	if s := c.esperar(tr); s.Status != "CANCEL_ACKNOWLEDGED" {
		t.Fatalf("%+v", s)
	}
	if c.ligadas() != 0 || strings.Contains(c.comandos(), "exec ") {
		t.Fatal(c.comandos())
	}
}

func TestColabFecharDesliga(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	tr := c.rodar()
	c.esperarComando("exec")
	if l := colabRodando(); len(l) != 1 || l[0] != "teste" {
		t.Fatal(l)
	}
	if m := encerrarColab(20 * time.Second); m != "" {
		t.Fatal("avisou à toa: ", m)
	}
	if s, _ := situacao(tr.Slug); s.Status != "CANCEL_ACKNOWLEDGED" || s.Falha != "o app foi fechado durante a execução" || c.ligadas() != 0 {
		t.Fatalf("%+v, ligadas %d", s, c.ligadas())
	}
}

// Quem mandou parar foi a pessoa, mesmo que o app feche logo depois; e durante o fechamento o status é "cancelando".
func TestColabFecharDepoisDeCancelar(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.por("demora-stop", "800")
	tr := c.rodar()
	c.esperarComando("exec")
	_ = pararColab(tr.Slug)
	fim := make(chan struct{})
	go func() { encerrarColab(20 * time.Second); close(fim) }()
	c.esperarComando("stop")
	if s, _ := situacao(tr.Slug); s.Status != "CANCEL_REQUESTED" {
		t.Fatalf("%+v", s)
	}
	<-fim
	if s, _ := situacao(tr.Slug); s.Status != "CANCEL_ACKNOWLEDGED" || s.Falha != "execução interrompida" {
		t.Fatalf("%+v", s)
	}
}

func TestColabFechandoRecusaTrabalhoNovo(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.por("demora-stop", "800")
	c.rodar()
	c.esperarComando("exec")
	recusarNovos()
	fim := make(chan struct{})
	go func() { encerrarColab(20 * time.Second); close(fim) }()
	c.esperarComando("stop")
	if _, err := rodarColab(Pedido{Titulo: "segundo", Codigo: "print(1)"}); err == nil || !strings.Contains(err.Error(), "fechando") {
		t.Fatal(err)
	}
	<-fim
	if l := colabRodando(); len(l) != 0 || c.ligadas() != 0 {
		t.Fatal(l, c.ligadas())
	}
}

func TestColabStopFalhouFicaPendente(t *testing.T) {
	c := novoColabFalso(t)
	c.por("saida", marcaArquivos+"[]\n")
	c.por("falhas-stop", "3")
	tr := c.rodar()
	s := c.esperar(tr)
	if s.Status != "COMPLETE" || !strings.Contains(s.Aviso, "colab stop -s kgl-") || strings.Contains(tr.logTexto(), "foi desligada") {
		t.Fatalf("%+v\n%s", s, tr.logTexto())
	}
	limparOrfas()
	if s, _ := situacao(tr.Slug); c.ligadas() != 0 || s.Aviso != "" {
		t.Fatalf("ligadas %d, %+v", c.ligadas(), s)
	}
}

func gravarHistorico(t *testing.T, l ...*trabalhoColab) {
	b, _ := json.Marshal(l)
	if err := gravarInteiro(arquivoIndice(), b); err != nil {
		t.Fatal(err)
	}
}

func TestOrfasSoDeDonoMorto(t *testing.T) {
	c := novoColabFalso(t)
	outro := exec.Command(colabFixo, "new", "-s", "kgl-outro") // um processo vivo, no papel de outro servidor MCP
	c.por("demora-new", "60000")
	if err := outro.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outro.Process.Kill(); _ = outro.Wait() }()
	for _, s := range []string{"kgl-morto", "kgl-vivo", "kgl-desconhecida"} {
		c.por("ligadas/"+s, "")
	}
	agora := time.Now()
	gravarHistorico(t,
		&trabalhoColab{Slug: "colab-morto", Titulo: "m", Quando: agora, Status: "RUNNING", Sessao: "kgl-morto", DonoPID: outro.Process.Pid, DonoInicio: 1}, // o PID foi reaproveitado
		&trabalhoColab{Slug: "colab-vivo", Titulo: "v", Quando: agora, Status: "RUNNING", Sessao: "kgl-vivo", DonoPID: outro.Process.Pid, DonoInicio: inicioProcesso(outro.Process.Pid)},
		&trabalhoColab{Slug: "colab-velho", Titulo: "a", Quando: agora, Status: "RUNNING"})
	limparOrfas()
	for s, quero := range map[string]bool{"kgl-morto": false, "kgl-vivo": true, "kgl-desconhecida": true} {
		if existe(filepath.Join(c.d, "ligadas", s)) != quero {
			t.Errorf("%s: ligada devia ser %v", s, quero)
		}
	}
	for s, quero := range map[string]string{"colab-morto": "ERROR", "colab-vivo": "RUNNING", "colab-velho": "ERROR"} {
		if st, _ := situacao(s); st.Status != quero {
			t.Errorf("%s: %s", s, st.Status)
		}
	}
}

// Cada processo grava só o que é dele: o trabalho de outro, feito depois que este leu o histórico, não some.
func TestHistoricoDivididoEntreProcessos(t *testing.T) {
	c := novoColabFalso(t)
	c.por("saida", marcaArquivos+"[]\n")
	c.por("demora-exec", "800")
	tr := c.rodar()
	c.esperarComando("exec")
	l, err := lerIndice()
	if err != nil {
		t.Fatal(err)
	}
	gravarHistorico(t, append(l, &trabalhoColab{Slug: "colab-do-outro", Titulo: "outro", Quando: time.Now(), Status: "COMPLETE"})...)
	c.esperar(tr)
	l, _ = lerIndice()
	if len(l) != 2 || acharTrabalho("colab-do-outro") == nil {
		t.Fatalf("%d no histórico", len(l))
	}
	if err := pararColab("colab-do-outro"); err != nil {
		t.Fatal(err)
	}
	if l, _ = lerIndice(); len(l) != 1 {
		t.Fatalf("apagar não gravou: %d", len(l))
	}
}

func TestColabLimiteDeTempoSalvaParciais(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.por("remoto/parcial.txt", "x")
	e, err := rodarColab(Pedido{Titulo: "teste", Codigo: "print(1)", Internet: true, HorasMax: 0.0003})
	if err != nil {
		t.Fatal(err)
	}
	s := c.esperar(acharTrabalho(e.Slug))
	if s.Status != "ERROR" || !strings.Contains(s.Falha, "limite de tempo") || c.ligadas() != 0 {
		t.Fatalf("%+v", s)
	}
	if sd, _ := saidaColab(e.Slug); nomes(sd) != "parcial.txt" {
		t.Fatalf("arquivos = %s", nomes(sd))
	}
}

func TestTamanhoDaJanela(t *testing.T) {
	for _, c := range []struct {
		escala           float64
		area             retangulo
		l, a, minL, minA int
	}{
		{1, retangulo{0, 0, 1920, 1032}, 1360, 880, 960, 600},
		{1, retangulo{0, 0, 1366, 720}, 1360, 720, 960, 600},
		{1.5, retangulo{0, 0, 1920, 1020}, 1920, 1020, 1440, 900},
		{2, retangulo{0, 0, 3840, 2080}, 2720, 1760, 1920, 1200},
	} {
		if l, a, ml, ma := tamanhoJanela(c.escala, c.area); l != c.l || a != c.a || ml != c.minL || ma != c.minA {
			t.Errorf("%v: %d %d %d %d", c, l, a, ml, ma)
		}
	}
}

// donoVivoFalso é um processo qualquer no papel de outra janela ou servidor MCP.
func (c colabFalso) donoVivoFalso() (pid int, inicio int64) {
	c.t.Helper()
	d := c.t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "demora-new"), []byte("60000"), 0o644)
	cmd := exec.Command(colabFixo, "new", "-s", "kgl-processo")
	cmd.Env = append(os.Environ(), "KGL_COLAB_FALSO="+d)
	if err := cmd.Start(); err != nil {
		c.t.Fatal(err)
	}
	c.t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return cmd.Process.Pid, inicioProcesso(cmd.Process.Pid)
}

// O dono morreu enquanto a máquina era pedida, e o "colab new" dele seguiu vivo: a máquina aparece depois.
func TestOrfaAindaSendoPedida(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-new", "1500")
	pedido := exec.Command(colabFixo, "new", "-s", "kgl-lenta")
	if err := pedido.Start(); err != nil {
		t.Fatal(err)
	}
	gravarHistorico(t, &trabalhoColab{Slug: "colab-lento", Titulo: "l", Quando: time.Now(), Status: "QUEUED", Sessao: "kgl-lenta", DonoPID: 1, DonoInicio: 1})
	limparOrfas()
	if s, _ := situacao("colab-lento"); s.Status != "ERROR" || !strings.Contains(s.Aviso, "kgl-lenta") {
		t.Errorf("sem aviso: %+v", s)
	}
	if err := pararColab("colab-lento"); err == nil || acharTrabalho("colab-lento") == nil {
		t.Error("apagou um trabalho com a máquina ainda por vir")
	}
	_ = pedido.Wait()
	limparOrfas()
	if s, _ := situacao("colab-lento"); c.ligadas() != 0 || s.Aviso != "" {
		t.Fatalf("ligadas %d, %+v", c.ligadas(), s)
	}
}

// O pedido sem dono nunca virou máquina: depois do prazo a sessão sai da lista, sem afirmar que foi desligada.
func TestOrfaPedidaHaMuitoTempo(t *testing.T) {
	c := novoColabFalso(t)
	gravarHistorico(t, &trabalhoColab{Slug: "colab-lento", Titulo: "l", Quando: time.Now().Add(-time.Hour), Status: "QUEUED", Sessao: "kgl-lenta", DonoPID: 1, DonoInicio: 1})
	limparOrfas()
	limparOrfas()
	if s, _ := situacao("colab-lento"); s.Aviso != avisoTalvezLigada || strings.Count(c.comandos(), "stop ") != 1 {
		t.Fatalf("%+v\n%s", s, c.comandos())
	}
}

// O dono morre com este app aberto: a limpeza que se repete desliga a máquina.
func TestOrfaComOAppAberto(t *testing.T) {
	c := novoColabFalso(t)
	antes := pausaOrfas
	pausaOrfas = 50 * time.Millisecond
	ctx, cancelar := context.WithCancel(context.Background())
	fim := make(chan struct{})
	go func() { cuidarDasOrfas(ctx); close(fim) }()
	defer func() { cancelar(); <-fim; pausaOrfas = antes }()
	time.Sleep(200 * time.Millisecond)
	c.por("ligadas/kgl-morto", "")
	gravarHistorico(t, &trabalhoColab{Slug: "colab-morto", Titulo: "m", Quando: time.Now(), Status: "RUNNING", Sessao: "kgl-morto", DonoPID: 1, DonoInicio: 1})
	for i := 0; i < 400 && c.ligadas() > 0; i++ {
		time.Sleep(25 * time.Millisecond)
	}
	if c.ligadas() != 0 {
		t.Fatal("a máquina ficou ligada")
	}
}

// O dono do trabalho atende o cancelamento que veio de outro processo, mesmo no meio do pedido da máquina.
func TestCancelarDeOutroProcesso(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-new", "300")
	tr := c.rodar()
	c.esperarComando("new")
	if err := os.WriteFile(arquivoParar(tr.Sessao), nil, 0o600); err != nil { // o recado que a outra janela deixa
		t.Fatal(err)
	}
	sessao := tr.Sessao
	if s := c.esperar(tr); s.Status != "CANCEL_ACKNOWLEDGED" || c.ligadas() != 0 || strings.Contains(c.comandos(), "exec ") {
		t.Fatalf("%+v\n%s", s, c.comandos())
	}
	if existe(arquivoParar(sessao)) {
		t.Fatal("o recado ficou para trás")
	}

	c.por("demora-exec", "60000")
	tr = c.rodar()
	c.esperarComando("exec")
	_ = os.WriteFile(arquivoParar(tr.Sessao), nil, 0o600)
	if s := c.esperar(tr); s.Status != "CANCEL_ACKNOWLEDGED" || c.ligadas() != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestPararTrabalhoDeOutroProcesso(t *testing.T) {
	c := novoColabFalso(t)
	pid, inicio := c.donoVivoFalso()
	gravarHistorico(t, &trabalhoColab{Slug: "colab-dele", Titulo: "d", Quando: time.Now(), Status: "QUEUED", Sessao: "kgl-dele", DonoPID: pid, DonoInicio: inicio})
	if err := pararColab("colab-dele"); err != nil {
		t.Fatal(err)
	}
	if s, _ := situacao("colab-dele"); s.Status != "CANCEL_REQUESTED" || !existe(arquivoParar("kgl-dele")) {
		t.Fatalf("%+v", s)
	}
}

// A 1.5.1 aberta regrava o colab.json dela: o histórico novo não pode perder nada, nem trazer de volta o que foi apagado.
func TestHistoricoDaVersaoAnterior(t *testing.T) {
	c := novoColabFalso(t)
	antigo := filepath.Join(filepath.Dir(arquivoIndice()), "colab.json")
	velhos := `[{"slug":"colab-a","titulo":"a","codigo":"1","status":"COMPLETE"},{"slug":"colab-b","titulo":"b","codigo":"2","status":"COMPLETE"}]`
	if err := gravarInteiro(antigo, []byte(velhos)); err != nil {
		t.Fatal(err)
	}
	if len(listarColab()) != 2 {
		t.Fatal("não trouxe o histórico antigo")
	}
	if err := pararColab("colab-b"); err != nil {
		t.Fatal(err)
	}
	c.por("saida", marcaArquivos+"[]\n")
	c.por("falhas-stop", "3")
	tr := c.rodar()
	c.esperar(tr)
	if b, _ := os.ReadFile(antigo); string(b) != velhos {
		t.Error("mexeu no arquivo antigo")
	}
	_ = gravarInteiro(antigo, []byte(velhos)) // a 1.5.1 grava a cópia dela
	if acharTrabalho(tr.Slug) == nil || acharTrabalho("colab-a") == nil || acharTrabalho("colab-b") != nil {
		t.Errorf("histórico errado: %d", len(listarColab()))
	}
	limparOrfas()
	if c.ligadas() != 0 {
		t.Fatal("a máquina ficou ligada")
	}
}

func TestPedidoSemRespostaAvisa(t *testing.T) {
	c := novoColabFalso(t)
	c.por("falhas-new", "1")
	c.por("texto-falha", "[colab] Allocation request for T4 timed out. Run `colab sessions` to check if an assignment succeeded on the server")
	if s := c.esperar(c.rodar()); s.Status != "ERROR" || s.Aviso != avisoTalvezLigada {
		t.Errorf("%+v", s)
	}
	c.por("falhas-new", "1")
	c.por("texto-falha", "[colab] Backend rejected accelerator 'T4'.")
	if s := c.esperar(c.rodar()); s.Status != "ERROR" || s.Aviso != "" {
		t.Errorf("avisou à toa: %+v", s)
	}
}

// A conexão caiu com o pedido feito: a máquina pode existir. Sem internet nenhuma, o pedido nem saiu.
func TestPedidoComConexaoPerdidaAvisa(t *testing.T) {
	c := novoColabFalso(t)
	c.por("falhas-new", "1")
	c.por("texto-falha", "requests.exceptions.ConnectionError: ('Connection aborted.', ConnectionResetError(10054, 'x'))")
	if s := c.esperar(c.rodar()); s.Status != "ERROR" || s.Aviso != avisoTalvezLigada {
		t.Errorf("%+v", s)
	}
	c.por("falhas-new", "1")
	c.por("texto-falha", "requests.exceptions.ConnectionError: Failed to establish a new connection: [Errno 11001] getaddrinfo failed")
	if s := c.esperar(c.rodar()); s.Status != "ERROR" || s.Aviso != "" {
		t.Errorf("avisou à toa: %+v", s)
	}
}

// Fechar com o Colab fora do ar: a janela precisa saber que a máquina pode ter ficado ligada.
func TestColabFecharSemConseguirDesligar(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-exec", "60000")
	c.por("falhas-stop", "3")
	c.rodar()
	c.esperarComando("exec")
	if m := encerrarColab(20 * time.Second); m == "" || c.ligadas() != 1 {
		t.Fatalf("%q, ligadas %d", m, c.ligadas())
	}
}

// O console da página decide entre "desligada" e "terminou" por este trecho dos avisos (web/app.js).
func TestAvisosQueAPaginaReconhece(t *testing.T) {
	re := regexp.MustCompile(`pode (continuar|ter ficado) ligada`)
	b, _ := os.ReadFile("web/app.js")
	if !strings.Contains(string(b), "/"+re.String()+"/") {
		t.Error("a página procura outro texto")
	}
	for _, a := range []string{avisoLigada("kgl-x"), avisoTalvezLigada} {
		if !re.MatchString(a) {
			t.Error(a)
		}
	}
}

func TestColabNomeProibidoNoWindows(t *testing.T) {
	c := novoColabFalso(t)
	c.por("saida", marcaArquivos+`[["epoca:1.txt", 7]]`+"\n")
	c.por("remoto/epoca:1.txt", "modelos")
	tr := c.rodar()
	s := c.esperar(tr)
	if sd, _ := saidaColab(tr.Slug); s.Aviso != "" || nomes(sd) != nomeLocal("epoca:1.txt") {
		t.Fatalf("%q, arquivos = %s", s.Aviso, nomes(sd))
	}
}

func TestPedidoCortadoNaoDizQueDesligou(t *testing.T) {
	c := novoColabFalso(t)
	tempoPedido = 700 * time.Millisecond
	c.por("demora-new", "60000")
	tr := c.rodar()
	if s := c.esperar(tr); s.Status != "ERROR" || s.Aviso != avisoTalvezLigada || strings.Contains(tr.logTexto(), "foi desligada") {
		t.Fatalf("%+v\n%s", s, tr.logTexto())
	}
}

func TestLogDoCodigoNaoEhCoberto(t *testing.T) {
	c := novoColabFalso(t)
	c.por("remoto/log.txt", "metricas do treino")
	c.por("saida", "ola do console\n"+marcaArquivos+`[["log.txt", 18]]`+"\n")
	tr := c.rodar()
	c.esperar(tr)
	if b, _ := os.ReadFile(filepath.Join(pastaDownloads(tr.Slug), "log.txt")); string(b) != "metricas do treino" {
		t.Fatalf("%q", b)
	}
	if s, _ := saidaColab(tr.Slug); nomes(s) != "log.txt" || !strings.Contains(s.Log, "ola do console") {
		t.Fatalf("%+v", s)
	}
}

// Trabalhos de antes da 1.5.2 não têm a lista de arquivos e guardavam o console em log.txt.
func TestSaidaDeTrabalhoAntigo(t *testing.T) {
	novoColabFalso(t)
	dest := pastaDownloads("colab-antigo")
	_ = os.MkdirAll(dest, 0o755)
	_ = os.WriteFile(filepath.Join(dest, "log.txt"), []byte("console antigo"), 0o644)
	_ = os.WriteFile(filepath.Join(dest, "a.mp4"), nil, 0o644)
	gravarHistorico(t, &trabalhoColab{Slug: "colab-antigo", Titulo: "a", Quando: time.Now(), Status: "COMPLETE"})
	if s, _ := saidaColab("colab-antigo"); nomes(s) != "a.mp4" || !strings.Contains(s.Log, "console antigo") {
		t.Fatalf("%+v", s)
	}
}

// Apagar demora (o Colab não responde) e a pessoa roda de novo com o mesmo nome: o trabalho novo fica.
func TestApagarNaoLevaOTrabalhoNovo(t *testing.T) {
	c := novoColabFalso(t)
	c.por("demora-stop", "1000")
	c.por("demora-exec", "60000")
	c.por("ligadas/kgl-velha", "")
	gravarHistorico(t, &trabalhoColab{Slug: "colab-teste", Titulo: "teste", Quando: time.Now().Add(-time.Hour), Status: "COMPLETE", Desligar: []string{"kgl-velha"}})
	apagou := make(chan error, 1)
	go func() { apagou <- pararColab("colab-teste") }()
	c.esperarComando("stop")
	c.rodar()
	if err := <-apagou; err != nil {
		t.Fatal(err)
	}
	if l := colabRodando(); len(l) != 1 {
		t.Fatal("o trabalho novo saiu do histórico")
	}
}

func TestInterrompidoNaoMostraResultadoAnterior(t *testing.T) {
	c := novoColabFalso(t)
	c.por("remoto/velho.mp4", "v")
	c.por("saida", "log velho\n"+marcaArquivos+`[["velho.mp4", 1]]`+"\n")
	c.esperar(c.rodar())
	c.por("demora-exec", "60000")
	tr := c.rodar()
	c.esperarComando("exec")
	if existe(filepath.Join(pastaDownloads(tr.Slug), arquivoConsole)) {
		t.Fatal("o console da execução anterior ficou")
	}
	l, err := lerIndice() // como o histórico fica se o processo morrer agora
	if err != nil {
		t.Fatal(err)
	}
	encerrarColab(20 * time.Second)
	_ = os.Remove(filepath.Join(pastaDownloads(tr.Slug), arquivoConsole)) // o que o fechamento normal escreveu
	l[0].DonoPID, l[0].DonoInicio = 1, 1
	muTrab.Lock()
	trabalhos, indiceVisto = map[string]*trabalhoColab{}, marcaIndice{}
	muTrab.Unlock()
	gravarHistorico(t, l...)
	if s, _ := saidaColab(tr.Slug); nomes(s) != "" || strings.Contains(s.Log, "log velho") {
		t.Fatalf("%+v", s)
	}
}

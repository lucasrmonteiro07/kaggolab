// O que garante que nenhuma máquina do Colab fique ligada sem dono: o histórico (colab-2.json) guarda a sessão e o
// processo que cuida de cada trabalho; quem fecha desliga a sua, e quem abre desliga a de um processo que morreu.
// O histórico é dividido entre a janela e os servidores MCP: cada processo só muda os trabalhos dele.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var pausaColab = 3 * time.Second // entre tentativas (variável para os testes)

var meuInicio = sync.OnceValue(func() int64 { return inicioProcesso(os.Getpid()) })

// ---------- o histórico dividido entre processos (sempre com muTrab travado) ----------

// importarAntigo traz o histórico da 1.5.1 uma única vez. O arquivo antigo fica como está.
func importarAntigo() {
	antigo := filepath.Join(filepath.Dir(arquivoIndice()), "colab.json")
	if existe(arquivoIndice()) || !existe(antigo) {
		return
	}
	defer travarIndice()()
	if existe(arquivoIndice()) { // outro processo chegou antes
		return
	}
	var l []*trabalhoColab
	if b, err := os.ReadFile(antigo); err == nil && json.Unmarshal(b, &l) == nil {
		_ = gravarInteiro(arquivoIndice(), b)
	}
}

func lerIndice() ([]*trabalhoColab, error) {
	b, err := os.ReadFile(arquivoIndice())
	if err != nil {
		return nil, err
	}
	var l []*trabalhoColab
	return l, json.Unmarshal(b, &l)
}

// aplicarIndice traz o que está no disco para a memória. Os trabalhos que este processo está rodando ficam como
// estão na memória; os outros valem como estão no disco.
func aplicarIndice(l []*trabalhoColab) {
	novo := map[string]*trabalhoColab{}
	for _, d := range l {
		if m := trabalhos[d.Slug]; m != nil && m.meu && (m.ativo() || m.Quando.Equal(d.Quando)) {
			novo[d.Slug] = m
			continue
		}
		novo[d.Slug] = d
	}
	for s, m := range trabalhos {
		if m.meu && m.ativo() {
			novo[s] = m
		}
	}
	trabalhos = novo
}

// revisarDonos: trabalho em andamento cujo processo morreu não termina mais, e a máquina dele pode estar ligada.
func revisarDonos() {
	for _, t := range trabalhos {
		if t.meu || !t.ativo() || t.donoVivo() {
			continue
		}
		t.mu.Lock()
		if t.Sessao != "" {
			t.anotarPendente(t.Sessao, t.Status == "QUEUED")
			t.Aviso, t.Sessao = avisoLigada(t.Sessao), ""
		}
		t.Status, t.Falha = "ERROR", "o app foi fechado durante a execução"
		t.mu.Unlock()
	}
}

func (t *trabalhoColab) donoVivo() bool {
	return t.DonoPID != 0 && t.DonoInicio != 0 && inicioProcesso(t.DonoPID) == t.DonoInicio
}

func (t *trabalhoColab) ativo() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.Status == "QUEUED" || t.Status == "RUNNING"
}

func carregarIndice() {
	importarAntigo()
	st, err := os.Stat(arquivoIndice())
	if err != nil {
		return
	}
	if m := (marcaIndice{st.ModTime(), st.Size()}); m != indiceVisto || time.Since(m.quando) < 2*time.Second {
		if l, err := lerIndice(); err == nil {
			aplicarIndice(l)
			indiceVisto = m
		}
	}
	revisarDonos()
}

type marcaIndice struct {
	quando time.Time
	tam    int64
}

var indiceVisto marcaIndice

// mudarIndice relê o disco, faz a mudança e grava, sem outro processo no meio.
func mudarIndice(mudar func()) {
	importarAntigo()
	defer travarIndice()()
	l, err := lerIndice()
	for i := 0; i < 10 && err != nil && !errors.Is(err, os.ErrNotExist); i++ { // outro programa com o arquivo aberto
		time.Sleep(30 * time.Millisecond)
		l, err = lerIndice()
	}
	if err == nil {
		aplicarIndice(l)
	}
	revisarDonos()
	if mudar != nil {
		mudar()
	}
	todos := make([]*trabalhoColab, 0, len(trabalhos))
	for _, t := range trabalhos {
		t.mu.Lock()
		todos = append(todos, &trabalhoColab{Slug: t.Slug, Titulo: t.Titulo, Maquina: t.Maquina, Codigo: t.Codigo, Quando: t.Quando,
			Status: t.Status, Falha: t.Falha, Aviso: t.Aviso, Internet: t.Internet, Sessao: t.Sessao, DonoPID: t.DonoPID, DonoInicio: t.DonoInicio,
			Desligar: t.Desligar, Abertas: t.Abertas, Listado: t.Listado, Arquivos: t.Arquivos})
		t.mu.Unlock()
	}
	sort.Slice(todos, func(i, j int) bool { return todos[i].Quando.After(todos[j].Quando) })
	b, _ := json.MarshalIndent(todos, "", "  ")
	for i := 0; i < 10; i++ {
		if gravarInteiro(arquivoIndice(), b) == nil {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// travarIndice usa um arquivo ao lado como trava entre processos; uma trava esquecida vence em 10 segundos.
func travarIndice() func() {
	arq := arquivoIndice() + ".trava"
	_ = os.MkdirAll(filepath.Dir(arq), 0o700)
	for limite := time.Now().Add(12 * time.Second); time.Now().Before(limite); time.Sleep(20 * time.Millisecond) {
		f, err := os.OpenFile(arq, os.O_CREATE|os.O_EXCL, 0o600)
		if err == nil {
			_ = f.Close()
			return func() { _ = os.Remove(arq) }
		}
		if st, err := os.Stat(arq); err == nil && time.Since(st.ModTime()) > 10*time.Second {
			_ = os.Remove(arq)
		}
	}
	return func() {}
}

// ---------- desligar ----------

// desligarMaquina devolve a máquina ao Colab. achou=false é o Colab dizendo que não conhece a sessão: ou ela já foi
// desligada, ou ainda está sendo pedida (o comando só anota a sessão quando a máquina é entregue).
func desligarMaquina(sessao string) (achou bool, err error) {
	for i := 0; i < 3; i++ {
		if i > 0 {
			time.Sleep(pausaColab)
		}
		var out string
		out, err = colabSimples(time.Minute, "stop", "-s", sessao)
		if err == nil || sessaoSumiu(out) {
			return err == nil, nil
		}
		if errors.Is(err, errSemLoginColab) {
			return false, err
		}
		if m := ultimasLinhas(out, 1); m != "" {
			err = errors.New(m)
		}
	}
	return false, err
}

func sessaoSumiu(saida string) bool {
	return strings.Contains(saida, "Session '") && strings.Contains(saida, "' not found")
}

func avisoLigada(sessao string) string {
	return "A máquina do Colab pode continuar ligada. O app tenta desligar sozinho enquanto estiver aberto; para desligar agora, rode no PowerShell: colab stop -s " + sessao
}

const avisoTalvezLigada = "O Colab não confirmou se criou a máquina, e ela pode ter ficado ligada. Confira no PowerShell com: colab sessions. " +
	"Se aparecer uma linha com [?] que não seja de um notebook seu aberto no site, desligue com colab stop -s e o código dessa linha."

// rePedidoPerdido: a conexão caiu depois de o pedido sair, e a máquina pode ter sido criada. Sem internet nenhuma
// ("Failed to establish a new connection") o pedido nem saiu.
var rePedidoPerdido = regexp.MustCompile(`colab sessions|Connection aborted|ConnectionResetError|RemoteDisconnected|Read timed out|ChunkedEncodingError|IncompleteRead`)

// prazoPedido: depois disso, um pedido de máquina que ficou sem dono já terminou, bem ou mal.
var prazoPedido = 15 * time.Minute

// pendente é uma sessão que pode ter ficado ligada. pedida só vem preenchida se a máquina talvez ainda não tenha
// sido entregue.
type pendente struct {
	slug, sessao string
	pedida       time.Time
}

// anotarPendente e pendentes: com muTrab travado (o mapa é dividido com a cópia que vai para o disco).
func (t *trabalhoColab) anotarPendente(sessao string, aberta bool) {
	t.Desligar = append(t.Desligar, sessao)
	if aberta {
		if t.Abertas == nil {
			t.Abertas = map[string]time.Time{}
		}
		t.Abertas[sessao] = t.Quando
	}
}

func (t *trabalhoColab) pendentes() []pendente {
	var l []pendente
	for _, s := range t.Desligar {
		l = append(l, pendente{t.Slug, s, t.Abertas[s]})
	}
	return l
}

// desligar desliga a máquina e tira a sessão do histórico. Num pedido que ainda pode terminar, "não conheço essa
// sessão" não quer dizer desligada: ela continua anotada para tentar de novo.
func (p pendente) desligar() error {
	achou, err := desligarMaquina(p.sessao)
	if err != nil {
		return errors.New(avisoLigada(p.sessao))
	}
	aviso := ""
	if !achou && !p.pedida.IsZero() {
		if time.Since(p.pedida) < prazoPedido {
			return errors.New("O Colab ainda pode entregar a máquina pedida por este trabalho. O app desliga assim que ela aparecer; tente apagar de novo em alguns minutos.")
		}
		aviso = avisoTalvezLigada
	}
	esquecerSessao(p.slug, p.sessao, aviso)
	return nil
}

// arquivoParar é o recado para o processo dono do trabalho parar. Fica fora do histórico porque o dono grava os
// trabalhos dele por cima do que está no disco.
func arquivoParar(sessao string) string {
	return filepath.Join(filepath.Dir(arquivoIndice()), "parar-"+sessao)
}

func (t *trabalhoColab) vigiarParada(ctx context.Context, sessao string) {
	for ctx.Err() == nil {
		if existe(arquivoParar(sessao)) {
			t.cancelar()
			return
		}
		dormir(ctx, time.Second)
	}
}

var muOrfas sync.Mutex

// limparOrfas desliga as máquinas que ficaram de um app que morreu ou que não deu para desligar antes. Só mexe nas
// sessões anotadas no histórico: uma "kgl-" que não está nele pode ser de outro programa.
func limparOrfas() {
	muOrfas.Lock()
	defer muOrfas.Unlock()
	var l []pendente
	muTrab.Lock()
	carregarIndice()
	for _, t := range trabalhos {
		l = append(l, t.pendentes()...)
	}
	muTrab.Unlock()
	for _, p := range l {
		_ = p.desligar()
	}
}

var pausaOrfas = time.Minute

// cuidarDasOrfas repete a limpeza enquanto o app estiver aberto: o dono de um trabalho pode morrer agora, e um
// pedido de máquina sem dono pode terminar depois.
func cuidarDasOrfas(ctx context.Context) {
	for ctx.Err() == nil {
		limparOrfas()
		dormir(ctx, pausaOrfas)
	}
}

// esquecerSessao tira a sessão das pendências; aviso fica no lugar do que mandava desligá-la.
func esquecerSessao(slug, sessao, aviso string) {
	_ = os.Remove(arquivoParar(sessao))
	muTrab.Lock()
	defer muTrab.Unlock()
	mudarIndice(func() {
		t := trabalhos[slug]
		if t == nil {
			return
		}
		t.mu.Lock()
		defer t.mu.Unlock()
		var fica []string
		for _, s := range t.Desligar {
			if s != sessao {
				fica = append(fica, s)
			}
		}
		t.Desligar = fica
		delete(t.Abertas, sessao)
		if t.Aviso == avisoLigada(sessao) {
			t.Aviso = aviso
		}
	})
}

// ---------- fechar o app ----------

// colabRodando devolve os nomes dos trabalhos do Colab que dependem deste processo.
func colabRodando() []string {
	var l []string
	for _, t := range meusAtivos() {
		l = append(l, t.Titulo)
	}
	sort.Strings(l)
	return l
}

func meusAtivos() []*trabalhoColab {
	muTrab.Lock()
	defer muTrab.Unlock()
	var l []*trabalhoColab
	for _, t := range trabalhos {
		if t.meu && t.ativo() {
			l = append(l, t)
		}
	}
	return l
}

// encerrarColab interrompe os trabalhos deste processo e espera as máquinas desligarem, até o limite. O que não
// der tempo fica anotado e é desligado na próxima abertura. Devolve o que dizer à pessoa se alguma máquina puder ter
// ficado ligada, ou "".
func encerrarColab(limite time.Duration) (recado string) {
	fim := time.After(limite)
	l := meusAtivos()
	for _, t := range l {
		t.mu.Lock()
		t.fechando = !t.cancelado // se a pessoa já tinha mandado parar, foi ela
		t.mu.Unlock()
		t.cancelar()
	}
	for _, t := range l {
		select {
		case <-t.fim:
		case <-fim:
			return recadoLigada
		}
		muTrab.Lock()
		t.mu.Lock()
		if len(t.Desligar) > 0 {
			recado = recadoLigada
		} else if t.Aviso == avisoTalvezLigada && recado == "" {
			recado = t.Aviso // sem o nome da sessão, abrir o app de novo não resolve
		}
		t.mu.Unlock()
		muTrab.Unlock()
	}
	return recado
}

const recadoLigada = "O Colab ainda não confirmou que a máquina foi desligada, e ela pode continuar gastando a sua cota.\n\nAbra o Kaggolab de novo daqui a alguns minutos: ele desliga a máquina sozinho."

// recusarNovos vale do momento em que a pessoa confirma o fechamento: todo trabalho ou já está na lista de
// encerrarColab ou é recusado.
func recusarNovos() {
	muTrab.Lock()
	encerrando = true
	muTrab.Unlock()
}

func (t *trabalhoColab) cancelar() {
	t.mu.Lock()
	t.cancelado = true
	parar := t.parar
	t.mu.Unlock()
	if parar != nil {
		parar()
	}
}

// ---------- recuperar e baixar ----------

type arquivoRemoto struct {
	nome string
	tam  float64 // -1 = não se sabe
}

const maxRecuperar = 500

// listarRemoto lista /kaggle/working pela área de arquivos da máquina, que funciona mesmo com o código parado ou a
// conexão do console perdida. Espera a rede voltar até o limite.
func listarRemoto(ctx context.Context, sessao string, espera time.Duration) ([]arquivoRemoto, error) {
	limite := time.Now().Add(espera)
	ls := func(pasta string) (string, error) {
		for {
			out, err := colabCtx(ctx, time.Minute, "ls", "-s", sessao, pasta)
			if err == nil {
				return out, nil
			}
			if strings.Contains(out, "File or directory not found") {
				return "", nil
			}
			if sessaoSumiu(out) {
				return "", errors.New("a máquina não existe mais")
			}
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			if time.Now().After(limite) {
				return "", errors.New("sem conexão com a máquina")
			}
			dormir(ctx, 3*pausaColab)
		}
	}
	var l []arquivoRemoto
	pastas := []string{""}
	for len(pastas) > 0 && len(l) < maxRecuperar {
		p := pastas[0]
		pastas = pastas[1:]
		out, err := ls("kaggle/working/" + p)
		if err != nil {
			return l, err
		}
		for _, n := range strings.Split(out, "\n") {
			n = strings.TrimRight(n, "\r")
			switch {
			case strings.TrimSpace(n) == "" || strings.HasPrefix(n, "[colab]"):
			case strings.HasSuffix(n, "/"):
				pastas = append(pastas, p+n)
			case len(l) < maxRecuperar:
				l = append(l, arquivoRemoto{p + n, -1})
			}
		}
	}
	return l, nil
}

func dormir(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// baixarDoColab traz os arquivos para a pasta do trabalho. Devolve os que chegaram e os que se perderam.
func (t *trabalhoColab) baixarDoColab(ctx context.Context, sessao, dest string, lista []arquivoRemoto) (vieram, perdidos []string) {
	for _, a := range lista {
		local := nomeLocal(a.nome) // o Windows não aceita todo nome que o Linux aceita
		alvo := filepath.Join(dest, filepath.FromSlash(local))
		if rel, err := filepath.Rel(dest, alvo); a.nome == "" || err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if ctx.Err() != nil {
			perdidos = append(perdidos, a.nome)
			continue
		}
		if a.tam > 2e9 {
			t.emitir("stderr", fmt.Sprintf("[kaggolab] %s tem %.1f GB: grande demais para baixar pelo Colab, ficou de fora\n", a.nome, a.tam/1e9))
			perdidos = append(perdidos, a.nome)
			continue
		}
		if a.tam >= 0 {
			t.emitir("stderr", fmt.Sprintf("[kaggolab] baixando %s (%.1f MB)…\n", a.nome, a.tam/1e6))
		} else {
			t.emitir("stderr", "[kaggolab] baixando "+a.nome+"…\n")
		}
		if err := baixarUmDoColab(ctx, sessao, a, alvo); err != nil {
			t.emitir("stderr", "[kaggolab] falha ao baixar "+a.nome+": "+err.Error()+"\n")
			perdidos = append(perdidos, a.nome)
			continue
		}
		vieram = append(vieram, local)
	}
	return vieram, perdidos
}

func baixarUmDoColab(ctx context.Context, sessao string, a arquivoRemoto, alvo string) error {
	if err := os.MkdirAll(filepath.Dir(alvo), 0o755); err != nil {
		return err
	}
	var err error
	for i := 0; i < 3 && ctx.Err() == nil; i++ {
		if i > 0 {
			dormir(ctx, pausaColab)
		}
		parcial := nomeParcial(alvo)
		var out string
		out, err = colabCtx(ctx, 30*time.Minute, "download", "-s", sessao, "kaggle/working/"+a.nome, parcial)
		if err == nil {
			st, e := os.Stat(parcial)
			if e != nil || st.Size() == 0 && a.tam > 0 {
				err = errors.New("o arquivo chegou vazio")
			}
		} else if m := ultimasLinhas(out, 1); m != "" {
			err = errors.New(m)
		}
		if err == nil {
			return trocarPor(parcial, alvo)
		}
		_ = os.Remove(parcial)
	}
	if err == nil {
		err = ctx.Err()
	}
	return err
}

func resumoNomes(l []string) string {
	if len(l) > 5 {
		return strings.Join(l[:5], ", ") + fmt.Sprintf(" e mais %d", len(l)-5)
	}
	return strings.Join(l, ", ")
}

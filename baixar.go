// Baixar os arquivos gerados no Kaggle para Downloads\Kaggolab\<slug>. Cada arquivo chega com um nome
// provisório e só troca o definitivo quando termina: um download cortado nunca parece um arquivo bom. O app
// anota de qual versão do notebook veio cada um, para "assistir" não mostrar o vídeo da execução anterior.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// arquivoConsole guarda a saída do console. O nome é próprio do app para não cobrir um log.txt do código.
const arquivoConsole = "_kaggolab_console.txt"

const prefixoParcial = ".kgl-parcial-"

// ---------- de qual execução é cada arquivo local ----------

type versaoVista struct {
	n      int
	quando time.Time
}

var (
	muBaixados sync.Mutex
	vistas     = map[string]versaoVista{} // última versão vista no Kaggle, por poucos segundos (o vídeo pede vários pedaços)
	muSlug     sync.Map                   // slug -> *sync.Mutex: um download por trabalho de cada vez
)

func arquivoBaixados() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".kaggolab", "baixados.json")
}

// lerBaixados: slug -> nome do arquivo -> versão do notebook. Chamar com muBaixados travado.
func lerBaixados() map[string]map[string]int {
	m := map[string]map[string]int{}
	if b, err := os.ReadFile(arquivoBaixados()); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func anotarBaixados(slug string, nomes []string, versao int) {
	if len(nomes) == 0 {
		return
	}
	muBaixados.Lock()
	defer muBaixados.Unlock()
	m := lerBaixados()
	if m == nil {
		m = map[string]map[string]int{}
	}
	if m[slug] == nil {
		m[slug] = map[string]int{}
	}
	for _, n := range nomes {
		m[slug][n] = versao // 0 = não deu para saber de qual execução é
	}
	b, _ := json.Marshal(m)
	_ = gravarInteiro(arquivoBaixados(), b)
}

// gravarInteiro grava num arquivo provisório e troca de uma vez: ninguém lê o arquivo pela metade.
func gravarInteiro(arq string, b []byte) error {
	_ = os.MkdirAll(filepath.Dir(arq), 0o700)
	tmp := arq + "." + aleatorio(4) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	err := os.Rename(tmp, arq)
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

func esquecerVersao(slug string) {
	muBaixados.Lock()
	delete(vistas, slug)
	muBaixados.Unlock()
}

// esquecerBaixados apaga o registro do trabalho (os arquivos locais ficam). Um notebook criado de novo com o mesmo
// nome volta à versão 1, e o arquivo do antigo passaria por atual.
func esquecerBaixados(slug string) {
	muBaixados.Lock()
	defer muBaixados.Unlock()
	delete(vistas, slug)
	m := lerBaixados()
	if _, tem := m[slug]; !tem {
		return
	}
	delete(m, slug)
	b, _ := json.Marshal(m)
	_ = gravarInteiro(arquivoBaixados(), b)
}

// versaoAtual devolve o número da última versão do notebook no Kaggle (0 = não consegui saber). O horário da
// última execução não serve para isso: o Kaggle devolve um valor diferente a cada consulta.
func versaoAtual(slug string) int {
	muBaixados.Lock()
	v, ok := vistas[slug]
	muBaixados.Unlock()
	if ok && time.Since(v.quando) < 20*time.Second {
		return v.n
	}
	n := 0
	if u, err := meuUsuario(); err == nil {
		if m, tem, _ := metaDe(u, slug); tem {
			n = m.CurrentVersionNumber
		}
	}
	muBaixados.Lock()
	vistas[slug] = versaoVista{n, time.Now()}
	muBaixados.Unlock()
	return n
}

// localEmDia: o arquivo já está no computador e é da última execução. Sem resposta do Kaggle (sem internet,
// notebook apagado), o que está no computador é o que há para mostrar.
func localEmDia(slug, nome, alvo string) bool {
	if !existe(alvo) {
		return false
	}
	if ehColab(slug) {
		return true
	}
	atual := versaoAtual(slug)
	if atual == 0 {
		return true
	}
	muBaixados.Lock()
	defer muBaixados.Unlock()
	return lerBaixados()[slug][nome] == atual
}

// ---------- nome no computador ----------

var (
	proibidoWindows  = regexp.MustCompile(`[<>:"|?*\\\x00-\x1f]`)
	reservadoWindows = regexp.MustCompile(`(?i)^(con|prn|aux|nul|conin\$|conout\$|(com|lpt)[0-9¹²³])\s*(\.|$)`)
)

// nomeLocal troca o que o Windows não aceita em nomes de arquivo, parte por parte. O nome trocado leva um trecho
// do hash do original: "epoca:1.txt" e "epoca?1.txt" não podem virar o mesmo arquivo.
func nomeLocal(nome string) string {
	partes := strings.Split(nome, "/")
	for i, p := range partes {
		if p == "" || p == "." || p == ".." {
			continue
		}
		n := strings.TrimRight(proibidoWindows.ReplaceAllString(p, "_"), ". ")
		if reservadoWindows.MatchString(n) {
			n = "_" + n
		}
		if n != p {
			ext := filepath.Ext(n)
			partes[i] = strings.TrimSuffix(n, ext) + "-" + hashCurto(p) + ext
		}
	}
	return strings.Join(partes, "/")
}

// caminhoLocal diz onde fica no computador um arquivo da saída; ok=false se o nome sai da pasta do trabalho.
func caminhoLocal(slug, nome string) (alvo string, ok bool) {
	if !ehColab(slug) { // no Colab, a lista já traz os nomes que estão no disco
		nome = nomeLocal(nome)
	}
	dest := pastaDownloads(slug)
	alvo = filepath.Join(dest, filepath.FromSlash(nome))
	rel, err := filepath.Rel(dest, alvo)
	return alvo, err == nil && !strings.HasPrefix(rel, "..")
}

// ---------- o download ----------

func baixarSaida(slug string, nomes []string) (string, int, error) {
	if ehColab(slug) { // o app já baixou tudo quando o trabalho terminou
		s, _ := saidaColab(slug)
		return pastaDownloads(slug), len(s.Arquivos), nil
	}
	mu, _ := muSlug.LoadOrStore(slug, &sync.Mutex{})
	mu.(*sync.Mutex).Lock()
	defer mu.(*sync.Mutex).Unlock()

	// a versão só vale para estes arquivos se nenhuma execução nova estiver em andamento
	esquecerVersao(slug)
	versao := versaoAtual(slug)
	if st, err := situacao(slug); err != nil || (st.Status != "COMPLETE" && st.Status != "ERROR" && st.Status != "CANCEL_ACKNOWLEDGED") {
		versao = 0
	}
	s, err := lerSaida(slug)
	if err != nil {
		return "", 0, err
	}
	quero := map[string]bool{}
	for _, n := range nomes {
		quero[n] = true
	}
	dest := pastaDownloads(slug)
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return "", 0, err
	}
	var salvos, falhas []string
	defer func() { anotarBaixados(slug, salvos, versao) }()
	for _, a := range s.Arquivos {
		if len(quero) > 0 && !quero[a.Nome] {
			continue
		}
		alvo, ok := caminhoLocal(slug, a.Nome)
		if !ok {
			continue // nome de arquivo fora da pasta: ignora
		}
		if err := baixarArquivo(a.URL, alvo); err != nil {
			falhas = append(falhas, fmt.Sprintf("%s (%v)", a.Nome, err))
			if errors.Is(err, errParou) { // esperar de novo em cada arquivo levaria horas
				falhas[len(falhas)-1] += ", e não tentei os seguintes"
				break
			}
			continue
		}
		salvos = append(salvos, a.Nome)
	}
	if len(quero) > 0 && len(salvos)+len(falhas) == 0 {
		return dest, 0, errors.New("esse arquivo não está mais na saída da última execução")
	}
	if s.Log != "" {
		_ = os.WriteFile(filepath.Join(dest, arquivoConsole), []byte(s.Log), 0o644)
	}
	if n := len(falhas); n > 0 {
		if n > 5 {
			falhas = append(falhas[:5], fmt.Sprintf("e mais %d", n-5))
		}
		return dest, len(salvos), fmt.Errorf("Salvei %d arquivo(s) em %s, mas não consegui baixar: %s", len(salvos), dest, strings.Join(falhas, "; "))
	}
	return dest, len(salvos), nil
}

var paradoMax = 2 * time.Minute // sem receber nada por esse tempo, desiste (o tamanho do arquivo não importa)

func baixarArquivo(url, alvo string) error {
	ctx, cancelar := context.WithCancel(context.Background())
	defer cancelar()
	vigia := time.AfterFunc(paradoMax, cancelar)
	defer vigia.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := httpVivo.Do(req)
	if err != nil {
		return motivoRede(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return errors.New(resp.Status)
	}
	if err := os.MkdirAll(filepath.Dir(alvo), 0o755); err != nil {
		return err
	}
	parcial := nomeParcial(alvo)
	f, err := os.Create(parcial)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, leitorVigiado{resp.Body, vigia})
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		_ = os.Remove(parcial)
		return motivoRede(ctx, err)
	}
	return trocarPor(parcial, alvo)
}

var errParou = errors.New("sem conexão")

// motivoRede separa o defeito de um arquivo da falta de conexão, que se repetiria em todos os seguintes.
func motivoRede(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return errParou
	}
	var espera net.Error
	var op *net.OpError
	if errors.As(err, &espera) && espera.Timeout() || errors.As(err, &op) && op.Op == "dial" {
		return fmt.Errorf("%w: %v", errParou, err)
	}
	return err
}

type leitorVigiado struct {
	r     io.Reader
	vigia *time.Timer
}

func (l leitorVigiado) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if n > 0 {
		l.vigia.Reset(paradoMax)
	}
	return n, err
}

// nomeParcial fica na mesma pasta, para a troca ser instantânea.
func nomeParcial(alvo string) string {
	return filepath.Join(filepath.Dir(alvo), prefixoParcial+aleatorio(4))
}

func trocarPor(parcial, alvo string) error {
	if err := os.Rename(parcial, alvo); err != nil {
		_ = os.Remove(parcial)
		return fmt.Errorf("não consegui trocar o arquivo antigo (está aberto em outro programa?): %v", err)
	}
	return nil
}

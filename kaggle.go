// Cliente da API do Kaggle (api.kaggle.com/v1, a mesma que a linha de comando oficial usa).
// O token vem de KAGGLE_API_TOKEN (o app lê o .env ao lado do executável) ou de %USERPROFILE%\.kaggle\access_token,
// e nunca vai para a página.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	apiBase = "https://api.kaggle.com/v1/" // variável só para os testes

	http0 = &http.Client{Timeout: 60 * time.Second}

	muUsuario sync.Mutex
	usuario   string
)

func lerToken() (string, error) {
	if t := strings.TrimSpace(os.Getenv("KAGGLE_API_TOKEN")); t != "" {
		return t, nil
	}
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".kaggle", "access_token"))
	if err != nil {
		return "", errors.New("Token do Kaggle não encontrado. Cole o token em Configurações do app.")
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", errors.New("O arquivo do token está vazio. Cole o token em Configurações do app.")
	}
	return t, nil
}

func salvarToken(t string) error {
	t = strings.TrimSpace(t)
	if !strings.HasPrefix(t, "KGAT_") || len(t) < 20 || strings.ContainsAny(t, " \r\n\t") {
		return errors.New("Isso não parece um token do Kaggle (começa com KGAT_).")
	}
	if err := salvarNoEnv("KAGGLE_API_TOKEN", t); err != nil {
		return err
	}
	muUsuario.Lock()
	usuario = ""
	muUsuario.Unlock()
	return nil
}

// erroKaggle guarda o código HTTP da recusa, para separar "não existe" de "não consegui saber".
type erroKaggle struct {
	codigo int
	msg    string
}

func (e erroKaggle) Error() string { return e.msg }

// chamar faz POST {servico}/{metodo} com JSON e decodifica a resposta em out (se não for nil).
func chamar(servico, metodo string, req any, out any) error {
	tok, err := lerToken()
	if err != nil {
		return err
	}
	corpo, _ := json.Marshal(req)
	r, _ := http.NewRequest(http.MethodPost, apiBase+servico+"/"+metodo, bytes.NewReader(corpo))
	r.Header.Set("Authorization", "Bearer "+tok)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "kaggolab/1.0")
	resp, err := http0.Do(r)
	if err != nil {
		return fmt.Errorf("sem conexão com o Kaggle: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Message
		if msg == "" {
			msg = strings.TrimSpace(string(b))
		}
		switch resp.StatusCode {
		case 401:
			msg = "O Kaggle recusou o token (expirado ou apagado). Gere outro e cole em Configurações."
		case 403:
			msg = "Sem permissão no Kaggle: " + vazio(msg, "verifique o telefone da conta")
		case 404:
			msg = "Não encontrado no Kaggle: " + vazio(msg, metodo)
		case 429:
			msg = "O Kaggle pediu para esperar (muitas chamadas). Tente de novo em instantes."
		default:
			msg = fmt.Sprintf("Kaggle respondeu %d: %s", resp.StatusCode, vazio(msg, resp.Status))
		}
		return erroKaggle{resp.StatusCode, msg}
	}
	if out == nil || len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, out)
}

func vazio(s, padrao string) string {
	if strings.TrimSpace(s) == "" {
		return padrao
	}
	return s
}

func meuUsuario() (string, error) {
	muUsuario.Lock()
	defer muUsuario.Unlock()
	if usuario != "" {
		return usuario, nil
	}
	tok, err := lerToken()
	if err != nil {
		return "", err
	}
	var r struct {
		Active   bool   `json:"active"`
		Username string `json:"username"`
	}
	if err := chamar("security.OAuthService", "IntrospectToken", map[string]string{"token": tok}, &r); err != nil {
		return "", err
	}
	if !r.Active || r.Username == "" {
		return "", errors.New("O token não está ativo. Gere outro no Kaggle e cole em Configurações.")
	}
	usuario = r.Username
	return usuario, nil
}

// ---------- cota ----------

type Cota struct {
	UsadoH     float64 `json:"usadoH"`
	ReservadoH float64 `json:"reservadoH"`
	TotalH     float64 `json:"totalH"`
}

type Conta struct {
	Usuario string `json:"usuario"`
	GPU     Cota   `json:"gpu"`
	TPU     Cota   `json:"tpu"`
	Renova  string `json:"renova"`
}

func duracaoH(s string) float64 {
	d, err := time.ParseDuration(s)
	if err != nil {
		if f, e := strconv.ParseFloat(strings.TrimSuffix(s, "s"), 64); e == nil {
			return f / 3600
		}
		return 0
	}
	return d.Hours()
}

func lerConta() (Conta, error) {
	u, err := meuUsuario()
	if err != nil {
		return Conta{}, err
	}
	type q struct {
		TimeUsed, TimeReserved, TotalTimeAllowed string
	}
	var r struct {
		QuotaRefreshTime string `json:"quotaRefreshTime"`
		GpuQuota         q      `json:"gpuQuota"`
		TpuQuota         q      `json:"tpuQuota"`
	}
	if err := chamar("kernels.KernelsApiService", "GetAcceleratorQuotaStatistics", map[string]any{}, &r); err != nil {
		return Conta{}, err
	}
	conv := func(x q) Cota {
		return Cota{duracaoH(x.TimeUsed), duracaoH(x.TimeReserved), duracaoH(x.TotalTimeAllowed)}
	}
	return Conta{Usuario: u, GPU: conv(r.GpuQuota), TPU: conv(r.TpuQuota), Renova: r.QuotaRefreshTime}, nil
}

// ---------- notebooks ----------

type Notebook struct {
	Slug      string   `json:"slug"`
	Titulo    string   `json:"titulo"`
	UltimaVez string   `json:"ultimaVez"`
	Maquina   string   `json:"maquina"`
	Tipo      string   `json:"tipo"`
	Internet  bool     `json:"internet"`
	Versao    int      `json:"versao"`
	Codigo    string   `json:"codigo,omitempty"`
	Linguagem string   `json:"linguagem,omitempty"`
	Endereco  string   `json:"endereco"`
	Anexos    []string `json:"anexos,omitempty"`
	Copia     string   `json:"copia,omitempty"`     // por que rodar isto pelo app cria uma cópia (vazio = atualiza o mesmo)
	NomeCopia string   `json:"nomeCopia,omitempty"` // título pronto da cópia (vazio = não precisa)
	SoSite    bool     `json:"soSite,omitempty"`    // o nome começa com "colab-", que o app usa para os trabalhos do Colab
}

type metaKaggle struct {
	Ref                  string `json:"ref"`
	Slug                 string `json:"slug"`
	Title                string `json:"title"`
	LastRunTime          string `json:"lastRunTime"`
	KernelType           string `json:"kernelType"`
	Language             string `json:"language"`
	EnableGpu            bool   `json:"enableGpu"`
	EnableTpu            bool   `json:"enableTpu"`
	EnableInternet       bool   `json:"enableInternet"`
	MachineShape         string `json:"machineShape"`
	IsPrivate            bool   `json:"isPrivate"`
	CurrentVersionNumber int    `json:"currentVersionNumber"`

	DatasetDataSources     []string `json:"datasetDataSources"`
	KernelDataSources      []string `json:"kernelDataSources"`
	CompetitionDataSources []string `json:"competitionDataSources"`
	ModelDataSources       []string `json:"modelDataSources"`
}

func maquinaDe(m metaKaggle) string {
	switch {
	case m.MachineShape != "" && !strings.EqualFold(m.MachineShape, "None"): // CPU vem como "None"
		return m.MachineShape
	case m.EnableTpu:
		return "TpuV5E8"
	case m.EnableGpu:
		return "NvidiaTeslaT4"
	}
	return "Cpu"
}

func paraNotebook(m metaKaggle, u string) Notebook {
	slug := m.Slug
	if slug == "" {
		slug = strings.TrimPrefix(m.Ref, u+"/")
	}
	return Notebook{
		Slug: slug, Titulo: m.Title, UltimaVez: m.LastRunTime, Maquina: maquinaDe(m),
		Tipo: m.KernelType, Internet: m.EnableInternet, Versao: m.CurrentVersionNumber,
		Endereco: "https://www.kaggle.com/code/" + u + "/" + slug,
	}
}

func listarNotebooks() ([]Notebook, error) {
	u, err := meuUsuario()
	if err != nil {
		return nil, err
	}
	var r struct {
		Kernels []metaKaggle `json:"kernels"`
	}
	if err := chamar("kernels.KernelsApiService", "ListKernels", map[string]any{"user": u, "pageSize": 100, "sortBy": "DATE_RUN"}, &r); err != nil {
		// a ordenação é só conforto: se o servidor não aceitar, lista sem ela
		if err2 := chamar("kernels.KernelsApiService", "ListKernels", map[string]any{"user": u, "pageSize": 100}, &r); err2 != nil {
			return nil, err
		}
	}
	lista := make([]Notebook, 0, len(r.Kernels))
	for _, k := range r.Kernels {
		if k.Ref == "" && k.Slug == "" {
			continue // resto de notebook apagado ou sem acesso: o Kaggle lista sem endereço
		}
		n := paraNotebook(k, u)
		if ehCache(n.Slug) {
			continue // notebook de modelos guardados: o app cuida dele sozinho
		}
		n.SoSite = ehColab(n.Slug)
		n.Maquina = "" // a listagem não traz a máquina; a página usa a que ela mesma enviou
		lista = append(lista, n)
	}
	lista = append(lista, listarColab()...)
	sort.SliceStable(lista, func(i, j int) bool { return lista[i].UltimaVez > lista[j].UltimaVez })
	return lista, nil
}

func abrirNotebook(slug string) (Notebook, error) {
	if ehColab(slug) {
		return abrirColab(slug)
	}
	u, err := meuUsuario()
	if err != nil {
		return Notebook{}, err
	}
	var r struct {
		Metadata metaKaggle `json:"metadata"`
		Blob     struct {
			Source     string `json:"source"`
			Language   string `json:"language"`
			KernelType string `json:"kernelType"`
		} `json:"blob"`
	}
	if err := chamar("kernels.KernelsApiService", "GetKernel", map[string]any{"userName": u, "kernelSlug": slug}, &r); err != nil {
		return Notebook{}, err
	}
	n := paraNotebook(r.Metadata, u)
	n.Codigo = semTelemetria(r.Blob.Source)
	n.Anexos = anexosDoNotebook(r.Metadata)
	n.Linguagem = r.Blob.Language
	if n.Copia = motivoCopia(r.Metadata); n.Copia != "" {
		n.NomeCopia = nomeDaCopia(n.Titulo, n.Slug)
	}
	if n.Tipo == "notebook" {
		n.Codigo = notebookParaScript(r.Blob.Source)
	}
	return n, nil
}

// motivoCopia diz por que o app não deve gravar por cima deste notebook: ele envia scripts Python privados, e
// isso trocaria as células e as saídas de um notebook do site, ou tiraria do ar algo público.
func motivoCopia(m metaKaggle) string {
	switch {
	case m.KernelType != "" && !strings.EqualFold(m.KernelType, "script"):
		return "é um notebook feito no site"
	case m.Language != "" && !strings.EqualFold(m.Language, "python"):
		return "não é Python"
	case !m.IsPrivate:
		return "é público"
	}
	return ""
}

const sufixoCopia = " Kaggolab"

// nomeDaCopia monta o título da cópia (o Kaggle aceita até 50 letras). Quando precisa cortar, inclui um trecho
// do hash do notebook original: dois nomes com o mesmo começo não podem cair na mesma cópia.
func nomeDaCopia(titulo, slug string) string {
	titulo = strings.TrimSpace(titulo)
	if len([]rune(titulo)) > 50-len(sufixoCopia) {
		h := " " + hashCurto(slug)
		titulo = cortarTitulo(titulo, 50-len(sufixoCopia)-len(h)) + h
	}
	return titulo + sufixoCopia
}

func hashCurto(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:3])
}

func cortarTitulo(titulo string, max int) string {
	if r := []rune(titulo); len(r) > max {
		titulo = string(r[:max])
	}
	return strings.TrimSpace(titulo)
}

// metaDe lê os dados do notebook. Se ele não existe (o Kaggle responde "sem permissão"), existe=false sem erro;
// qualquer outra falha volta como erro, porque não dá para saber se o nome está livre.
func metaDe(u, slug string) (m metaKaggle, existe bool, err error) {
	var r struct {
		Metadata metaKaggle `json:"metadata"`
	}
	err = chamar("kernels.KernelsApiService", "GetKernel", map[string]any{"userName": u, "kernelSlug": slug}, &r)
	var ek erroKaggle
	switch {
	case errors.As(err, &ek) && (ek.codigo == 403 || ek.codigo == 404):
		return metaKaggle{}, false, nil
	case err != nil:
		return metaKaggle{}, false, err
	case r.Metadata.Slug == "" && r.Metadata.Ref == "":
		return metaKaggle{}, false, errors.New("o Kaggle respondeu sem os dados do notebook")
	}
	return r.Metadata, true, nil
}

var pausaConferir = 2 * time.Second // antes da segunda tentativa

// motivoNoNome diz por que o app não pode gravar neste nome (vazio = pode). Sem resposta certa do Kaggle, dá erro.
func motivoNoNome(u, slug string) (string, error) {
	m, tem, err := metaDe(u, slug)
	if err != nil {
		time.Sleep(pausaConferir)
		m, tem, err = metaDe(u, slug)
	}
	if err != nil {
		return "", fmt.Errorf("Não enviei: não consegui conferir se já existe um notebook com esse nome no Kaggle. Tente de novo em instantes. (%w)", err)
	}
	if !tem {
		return "", nil
	}
	return motivoCopia(m), nil
}

// notebookParaScript junta as células de código de um .ipynb num script (as de texto viram comentário).
func notebookParaScript(src string) string {
	var nb struct {
		Cells []struct {
			CellType string `json:"cell_type"`
			Source   any    `json:"source"`
		} `json:"cells"`
	}
	if json.Unmarshal([]byte(src), &nb) != nil || len(nb.Cells) == 0 {
		return src
	}
	var b strings.Builder
	for i, c := range nb.Cells {
		txt := ""
		switch s := c.Source.(type) {
		case string:
			txt = s
		case []any:
			for _, l := range s {
				if ls, ok := l.(string); ok {
					txt += ls
				}
			}
		}
		if i > 0 {
			b.WriteString("\n\n")
		}
		if c.CellType == "code" {
			b.WriteString("# %%\n" + txt)
		} else {
			b.WriteString("# %% [markdown]\n")
			for _, l := range strings.Split(txt, "\n") {
				b.WriteString("# " + l + "\n")
			}
		}
	}
	return b.String()
}

// ---------- rodar ----------

type Pedido struct {
	Slug     string   `json:"slug"`
	Titulo   string   `json:"titulo"`
	Codigo   string   `json:"codigo"`
	Maquina  string   `json:"maquina"` // Cpu, NvidiaTeslaT4, TpuV5E8 ou outro nome do Kaggle
	Internet bool     `json:"internet"`
	HorasMax float64  `json:"horasMax"`
	Anexos   []string `json:"anexos"`   // datasets, modelos, competições e notebooks do Kaggle (links ou referências)
	Provedor string   `json:"provedor"` // "kaggle" (padrão) ou "colab"
	Guardar  bool     `json:"guardar"`  // guarda os modelos baixados na conta e reaproveita na próxima vez (cache.go)
}

type Enviado struct {
	Titulo   string `json:"titulo"` // pode mudar no envio (cópia, nome que começa com "Colab")
	Slug     string `json:"slug"`
	Versao   int    `json:"versao"`
	Endereco string `json:"endereco"`
	Aviso    string `json:"aviso,omitempty"`
}

var naoSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugDe(titulo string) string {
	s := strings.ToLower(titulo)
	troca := strings.NewReplacer("á", "a", "à", "a", "ã", "a", "â", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")
	s = naoSlug.ReplaceAllString(troca.Replace(s), "-")
	s = strings.Trim(s, "-")
	if len(s) > 50 {
		s = strings.Trim(s[:50], "-")
	}
	return s
}

func rodar(p Pedido) (Enviado, error) {
	if p.Provedor == "colab" {
		return rodarColab(p)
	}
	u, err := meuUsuario()
	if err != nil {
		return Enviado{}, err
	}
	p.Titulo = strings.TrimSpace(p.Titulo)
	if len(p.Titulo) < 5 {
		return Enviado{}, errors.New("Dê um nome com pelo menos 5 letras (o Kaggle exige).")
	}
	if strings.TrimSpace(p.Codigo) == "" {
		return Enviado{}, errors.New("Não há código para rodar.")
	}
	anexos, ruins := classificarAnexos(p.Anexos)
	if len(ruins) > 0 {
		return Enviado{}, fmt.Errorf("Não entendi estes anexos: %s. Cole o link da página do Kaggle (dataset, modelo, competição ou notebook).", strings.Join(ruins, ", "))
	}
	if err := checarSintaxe(p.Codigo); err != nil {
		return Enviado{}, err
	}
	slug := p.Slug
	if slug == "" {
		slug = slugDe(p.Titulo)
	}
	avisos := []string{}
	if ehColab(slug) { // "colab-" no começo é como o app reconhece os trabalhos do Colab
		p.Titulo = "Kaggle " + cortarTitulo(p.Titulo, 50-len("Kaggle "))
		slug = slugDe(p.Titulo)
		avisos = append(avisos, "O trabalho foi enviado como “"+p.Titulo+"”: no Kaggle, o nome não pode começar com “Colab”.")
	}
	motivo, err := motivoNoNome(u, slug)
	if err != nil {
		return Enviado{}, err
	}
	if motivo != "" {
		p.Titulo = nomeDaCopia(p.Titulo, slug)
		slug = slugDe(p.Titulo)
		outro, err := motivoNoNome(u, slug)
		if err != nil {
			return Enviado{}, err
		}
		if outro != "" {
			return Enviado{}, errors.New("Já existe um notebook com esse nome que o app não pode substituir (" + motivo + "). Escolha outro nome.")
		}
		avisos = append(avisos, "Já existe um notebook com esse nome no Kaggle e ele "+motivo+". Para não substituir, enviei uma cópia privada: “"+p.Titulo+"”.")
	}
	texto := comTelemetria(p.Codigo)
	if p.Guardar && !ehCache(slug) {
		texto = comTelemetria(p.Codigo, trechoCache(slug, p.Codigo))
		if cachePronto(slug) {
			ref := u + "/" + slugCache(slug)
			ja := false
			for _, n := range anexos.Notebooks {
				ja = ja || n == ref
			}
			if !ja {
				anexos.Notebooks = append(anexos.Notebooks, ref)
			}
		}
	}
	req := map[string]any{
		"slug":           u + "/" + slug,
		"newTitle":       p.Titulo,
		"text":           texto,
		"language":       "python",
		"kernelType":     "script",
		"isPrivate":      true,
		"enableInternet": p.Internet,
		"enableGpu":      false,
		"enableTpu":      false,
		// listas sempre enviadas, mesmo vazias: o que está no app é o que vale (tirar um anexo também conta)
		"datasetDataSources":     nn(anexos.Datasets),
		"modelDataSources":       nn(anexos.Modelos),
		"competitionDataSources": nn(anexos.Competicoes),
		"kernelDataSources":      nn(anexos.Notebooks),
	}
	switch {
	case p.Maquina == "" || p.Maquina == "Cpu":
	case strings.HasPrefix(strings.ToLower(p.Maquina), "tpu"):
		req["enableTpu"] = true
		req["machineShape"] = p.Maquina
	default:
		req["enableGpu"] = true
		req["machineShape"] = p.Maquina
	}
	if strings.HasPrefix(strings.ToLower(p.Maquina), "tpu") && p.HorasMax > 9 {
		p.HorasMax = 9 // a sessão de TPU do Kaggle vai até 9 h
	}
	if p.HorasMax > 0 {
		req["sessionTimeoutSeconds"] = int(p.HorasMax * 3600)
	}
	var r struct {
		Ref, URL, Error string
		VersionNumber   int `json:"versionNumber"`

		InvalidDatasetSources     []string `json:"invalidDatasetSources"`
		InvalidCompetitionSources []string `json:"invalidCompetitionSources"`
		InvalidKernelSources      []string `json:"invalidKernelSources"`
		InvalidModelSources       []string `json:"invalidModelSources"`
	}
	if err := chamar("kernels.KernelsApiService", "SaveKernel", req, &r); err != nil {
		return Enviado{}, err
	}
	if r.Error != "" {
		if strings.Contains(r.Error, "Maximum batch GPU session count") {
			return Enviado{}, errors.New("O Kaggle só deixa 2 trabalhos de GPU ao mesmo tempo (contando os que estão na fila). Espere um terminar ou apague um que esteja parado na fila.")
		}
		if strings.Contains(r.Error, "Maximum batch TPU session count") {
			return Enviado{}, errors.New("O Kaggle já tem o máximo de trabalhos de TPU seus ao mesmo tempo. Espere um terminar.")
		}
		return Enviado{}, errors.New("Kaggle: " + r.Error)
	}
	if r.Ref != "" {
		if i := strings.LastIndex(r.Ref, "/"); i >= 0 {
			slug = r.Ref[i+1:]
		}
	}
	esquecerVersao(slug)
	if r.VersionNumber == 1 { // notebook novo: o que foi baixado com esse nome é de outro, apagado
		esquecerBaixados(slug)
	}
	env := Enviado{Titulo: p.Titulo, Slug: slug, Versao: r.VersionNumber, Endereco: "https://www.kaggle.com/code/" + u + "/" + slug}
	var invalidos []string
	invalidos = append(invalidos, r.InvalidDatasetSources...)
	invalidos = append(invalidos, r.InvalidModelSources...)
	invalidos = append(invalidos, r.InvalidCompetitionSources...)
	invalidos = append(invalidos, r.InvalidKernelSources...)
	if len(invalidos) > 0 {
		avisos = append(avisos, "O Kaggle não aceitou estes anexos (não existem ou você não tem acesso; em competição, é preciso aceitar as regras no site): "+strings.Join(invalidos, ", "))
	}
	env.Aviso = strings.Join(avisos, " ")
	return env, nil
}

func nn(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// ---------- acompanhar ----------

type Situacao struct {
	Status string `json:"status"` // QUEUED, RUNNING, COMPLETE, ERROR, CANCEL_REQUESTED, CANCEL_ACKNOWLEDGED, NEW_SCRIPT
	Falha  string `json:"falha"`
	Aviso  string `json:"aviso,omitempty"` // terminou, mas algo precisa de atenção (só no Colab)
	Fase   string `json:"fase,omitempty"`  // o que o app está fazendo agora (só no Colab)
}

func situacao(slug string) (Situacao, error) {
	if ehColab(slug) {
		return situacaoColab(slug)
	}
	u, err := meuUsuario()
	if err != nil {
		return Situacao{}, err
	}
	var r struct {
		Status         any    `json:"status"`
		FailureMessage string `json:"failureMessage"`
	}
	if err := chamar("kernels.KernelsApiService", "GetKernelSessionStatus", map[string]any{"userName": u, "kernelSlug": slug}, &r); err != nil {
		return Situacao{}, err
	}
	nomes := []string{"QUEUED", "RUNNING", "COMPLETE", "ERROR", "CANCEL_REQUESTED", "CANCEL_ACKNOWLEDGED", "NEW_SCRIPT"}
	st := "QUEUED" // o servidor omite o campo quando é o valor 0 (na fila)
	switch v := r.Status.(type) {
	case string:
		st = strings.ToUpper(v)
	case float64:
		if int(v) >= 0 && int(v) < len(nomes) {
			st = nomes[int(v)]
		}
	}
	return Situacao{Status: st, Falha: r.FailureMessage}, nil
}

type Arquivo struct {
	Nome string `json:"nome"`
	URL  string `json:"-"`
}

type Saida struct {
	Log        string          `json:"log"`
	Arquivos   []Arquivo       `json:"arquivos"`
	Telemetria json.RawMessage `json:"telemetria,omitempty"`
	Cache      bool            `json:"cache,omitempty"` // a execução deixou modelos para guardar (cache.go)
}

func lerSaida(slug string) (Saida, error) {
	if ehColab(slug) {
		return saidaColab(slug)
	}
	u, err := meuUsuario()
	if err != nil {
		return Saida{}, err
	}
	var s Saida
	token := ""
	for pag := 0; pag < 20; pag++ {
		req := map[string]any{"userName": u, "kernelSlug": slug, "pageSize": 200}
		if token != "" {
			req["pageToken"] = token
		}
		var r struct {
			Files []struct {
				URL      string `json:"url"`
				FileName string `json:"fileName"`
			} `json:"files"`
			Log           string `json:"log"`
			NextPageToken string `json:"nextPageToken"`
		}
		if err := chamar("kernels.KernelsApiService", "ListKernelSessionOutput", req, &r); err != nil {
			return Saida{}, err
		}
		if s.Log == "" {
			s.Log = logLegivel(r.Log)
		}
		for _, f := range r.Files {
			if strings.HasPrefix(f.FileName, pastaCache+"/") { // modelos guardados: não são "arquivos gerados"
				s.Cache = s.Cache || f.FileName == pastaCache+"/manifesto.json"
				continue
			}
			s.Arquivos = append(s.Arquivos, Arquivo{Nome: f.FileName, URL: f.URL})
		}
		if r.NextPageToken == "" {
			break
		}
		token = r.NextPageToken
	}
	s.Log, s.Telemetria = separarTelemetria(s.Log)
	return s, nil
}

// logLegivel: o Kaggle guarda o log como lista JSON de {stream_name, time, data}.
func logLegivel(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var linhas []struct {
		Stream string  `json:"stream_name"`
		Time   float64 `json:"time"`
		Data   string  `json:"data"`
	}
	if json.Unmarshal([]byte(raw), &linhas) != nil {
		// às vezes vem com vírgula sobrando no fim
		if json.Unmarshal([]byte(strings.TrimSuffix(strings.TrimSuffix(raw, "]"), ",")+"]"), &linhas) != nil {
			return raw
		}
	}
	var b strings.Builder
	for _, l := range linhas {
		b.WriteString(l.Data)
	}
	return semRuidoKaggle(b.String())
}

// semRuidoKaggle tira do log os avisos da conversão que o próprio Kaggle faz depois do script
// (nbconvert/mistune), que não têm nada a ver com o código do usuário.
func semRuidoKaggle(s string) string {
	ls := strings.Split(s, "\n")
	out := make([]string, 0, len(ls))
	for i := 0; i < len(ls); i++ {
		l := ls[i]
		if strings.Contains(l, "[NbConvertApp]") {
			continue
		}
		if strings.Contains(l, "SyntaxWarning: invalid escape sequence") && (strings.Contains(l, "/mistune") || strings.Contains(l, "/nbconvert")) {
			// o aviso ocupa esta linha e a próxima (a linha de código citada)
			if i+1 < len(ls) && strings.HasPrefix(ls[i+1], " ") {
				i++
			}
			continue
		}
		out = append(out, l)
	}
	return strings.TrimRight(strings.Join(out, "\n"), "\n") + "\n"
}

func pastaDownloads(slug string) string {
	home, _ := os.UserHomeDir()
	novo := filepath.Join(home, "Downloads", "Kaggolab", slug)
	// trabalhos de antes da troca de nome, se a pasta antiga não pôde ser movida
	if !existe(novo) {
		if antigo := filepath.Join(home, "Downloads", "Aurora GPU", slug); existe(antigo) {
			return antigo
		}
	}
	return novo
}

func apagarNotebook(slug string) error {
	if ehColab(slug) {
		return pararColab(slug)
	}
	u, err := meuUsuario()
	if err != nil {
		return err
	}
	if err := chamar("kernels.KernelsApiService", "DeleteKernel", map[string]any{"userName": u, "kernelSlug": slug}, nil); err != nil {
		return err
	}
	esquecerBaixados(slug)
	if !ehCache(slug) { // os modelos guardados do trabalho vão junto (se houver)
		_ = chamar("kernels.KernelsApiService", "DeleteKernel", map[string]any{"userName": u, "kernelSlug": slugCache(slug)}, nil)
	}
	return nil
}

func existe(caminho string) bool {
	_, err := os.Stat(caminho)
	return err == nil
}

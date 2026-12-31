// Kaggolab: roda código nas máquinas grátis do Kaggle (GPU T4, TPU, CPU) e do Google Colab sem abrir o navegador.
// A interface fica embutida no executável e roda numa janela WebView2; as chamadas ao Kaggle passam por
// um servidor local (127.0.0.1, porta aleatória, chave por sessão), para a janela não travar esperando a rede.
package main

import (
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

//go:embed web
var webFS embed.FS

const titulo = "Kaggolab"

var chave string

func novaChave() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func servidor(host string) http.Handler {
	sub, _ := fs.Sub(webFS, "web")
	if d := os.Getenv("KAGGOLAB_WEB"); d != "" { // desenvolvimento: serve a interface direto da pasta
		sub = os.DirFS(d)
	}
	arquivos := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host { // nenhum outro site alcança o app (DNS rebinding)
			http.Error(w, "acesso negado", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self'; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			api(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/vivo/") {
			vivo(w, r)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/midia/") {
			midia(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
			return
		}
		arquivos.ServeHTTP(w, r)
	})
}

func responder(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		corpo := map[string]any{"erro": err.Error()}
		var es ErroSintaxe
		if errors.As(err, &es) && es.Linha > 0 {
			corpo["linha"] = es.Linha
		}
		_ = json.NewEncoder(w).Encode(corpo)
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

func api(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost || subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Chave")), []byte(chave)) != 1 {
		http.Error(w, "acesso negado", http.StatusForbidden)
		return
	}
	var p struct {
		Slug    string   `json:"slug"`
		Token   string   `json:"token"`
		Nomes   []string `json:"nomes"`
		Caminho string   `json:"caminho"`
		Pedido  Pedido   `json:"pedido"`
		Alvo    string   `json:"alvo"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		responder(w, nil, err)
		return
	}
	switch strings.TrimPrefix(r.URL.Path, "/api/") {
	case "conta":
		v, err := lerConta()
		responder(w, v, err)
	case "listar":
		v, err := listarNotebooks()
		responder(w, v, err)
	case "abrir":
		v, err := abrirNotebook(p.Slug)
		responder(w, v, err)
	case "rodar":
		v, err := rodar(p.Pedido)
		responder(w, v, err)
	case "situacao":
		v, err := situacao(p.Slug)
		responder(w, v, err)
	case "saida":
		v, err := lerSaida(p.Slug)
		responder(w, v, err)
	case "baixar":
		dest, n, err := baixarSaida(p.Slug, p.Nomes)
		if err == nil {
			abrirPasta(dest)
		}
		responder(w, map[string]any{"pasta": dest, "quantos": n}, err)
	case "guardarCache":
		cs, err := guardarCache(p.Slug)
		responder(w, map[string]string{"cache": cs}, err)
	case "apagar":
		responder(w, map[string]bool{"ok": true}, apagarNotebook(p.Slug))
	case "token":
		err := salvarToken(p.Token)
		if err == nil {
			_, err = meuUsuario()
		}
		responder(w, map[string]bool{"ok": err == nil}, err)
	case "pasta":
		dest := pastaDownloads(p.Slug)
		if _, err := os.Stat(dest); err != nil {
			dest = filepath.Dir(dest)
			_ = os.MkdirAll(dest, 0o755)
		}
		abrirPasta(dest)
		responder(w, map[string]string{"pasta": dest}, nil)
	case "colab":
		responder(w, estadoColab(), nil)
	case "colabLogin":
		u, err := colabLoginIniciar()
		if err == nil {
			_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
		}
		responder(w, map[string]string{"endereco": u}, err)
	case "colabCodigo":
		v, err := colabLoginCodigo(p.Token)
		responder(w, v, err)
	case "mcp":
		responder(w, infoMCP(), nil)
	case "mcpConectar":
		v, err := conectarMCP(p.Alvo)
		responder(w, v, err)
	case "versao":
		responder(w, checarVersao(), nil)
	case "site":
		if !strings.HasPrefix(p.Caminho, "https://www.kaggle.com/") && !strings.HasPrefix(p.Caminho, "https://github.com/"+repoGitHub+"/") {
			responder(w, nil, errString("endereço não permitido"))
			return
		}
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", p.Caminho).Start()
		responder(w, map[string]bool{"ok": true}, nil)
	default:
		http.NotFound(w, r)
	}
}

// midia serve um arquivo gerado para o player da página: /midia/<slug>/<nome>?k=<chave>.
// Baixa para Downloads\Kaggolab\<slug> e serve do disco (com Range, para o vídeo) enquanto o arquivo for da
// última execução; depois de rodar de novo, baixa o novo (baixar.go).
func midia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(chave)) != 1 {
		http.Error(w, "acesso negado", http.StatusForbidden)
		return
	}
	partes := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/midia/"), "/", 2)
	if len(partes) != 2 || partes[0] == "" || partes[1] == "" || strings.ContainsAny(partes[0], `/\.`) {
		http.NotFound(w, r)
		return
	}
	slug, nome := partes[0], partes[1]
	alvo, ok := caminhoLocal(slug, nome)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// um pedaço do meio é a continuação de um vídeo que já está tocando: segue no mesmo arquivo
	faixa := r.Header.Get("Range")
	continua := faixa != "" && !strings.HasPrefix(faixa, "bytes=0-") && existe(alvo)
	if !continua && !localEmDia(slug, nome, alvo) {
		if _, _, err := baixarSaida(slug, []string{nome}); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
	}
	w.Header().Set("Content-Security-Policy", "default-src 'none'; media-src 'self'")
	http.ServeFile(w, r, alvo)
}

type errString string

func (e errString) Error() string { return string(e) }

func abrirPasta(p string) { _ = exec.Command("explorer", p).Start() }

func escutar() (net.Listener, string, error) {
	// porta fixa para o rascunho (localStorage) sobreviver entre aberturas; se estiver ocupada, qualquer uma
	ln, err := net.Listen("tcp", "127.0.0.1:47831")
	if err != nil {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return nil, "", err
	}
	return ln, ln.Addr().String(), nil
}

// Console ao vivo: o Kaggle publica o log de uma execução em andamento como Server-Sent Events em
// /v1/kernels/logs/stream/<dono>/<slug> (o mesmo que "kaggle kernels logs --follow" usa). O app repassa esse
// fluxo para a página, numerando os eventos: se a conexão cair, o Kaggle reenvia tudo do começo e a página
// pula o que já mostrou.
package main

import (
	"bufio"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

var httpVivo = &http.Client{} // sem timeout: o fluxo dura a execução inteira

func vivo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "método não permitido", http.StatusMethodNotAllowed)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(chave)) != 1 {
		http.Error(w, "acesso negado", http.StatusForbidden)
		return
	}
	slug := strings.TrimPrefix(r.URL.Path, "/vivo/")
	if slug == "" || strings.ContainsAny(slug, `/\.?#% `) {
		http.NotFound(w, r)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "sem streaming", http.StatusInternalServerError)
		return
	}
	if ehColab(slug) {
		vivoColab(w, r, fl, slug)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	enviar := func(evento, dado string) {
		if evento != "" {
			fmt.Fprintf(w, "event: %s\n", evento)
		}
		fmt.Fprintf(w, "data: %s\n\n", dado)
		fl.Flush()
	}
	erro := func(msg string) { b, _ := json.Marshal(msg); enviar("erro", string(b)) }

	u, err := meuUsuario()
	if err != nil {
		erro(err.Error())
		return
	}
	tok, err := lerToken()
	if err != nil {
		erro(err.Error())
		return
	}
	req, _ := http.NewRequestWithContext(r.Context(), http.MethodGet, apiBase+"kernels/logs/stream/"+u+"/"+slug, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "text/event-stream, */*")
	req.Header.Set("User-Agent", "kaggolab/1.0")
	resp, err := httpVivo.Do(req)
	if err != nil {
		erro("sem conexão com o Kaggle")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		erro("o Kaggle não liberou o log ao vivo (" + resp.Status + ")")
		return
	}
	if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "text/event-stream") {
		enviar("fim", "{}") // a execução já acabou: a página pega o log completo pela saída
		return
	}
	enviar("pronto", "{}")
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	i := 0
	for sc.Scan() {
		l := sc.Text()
		if !strings.HasPrefix(l, "data:") {
			continue
		}
		p := strings.TrimSpace(l[5:])
		if p == "END_OF_LOG" {
			enviar("fim", "{}")
			return
		}
		var ev struct {
			Stream string `json:"stream_name"`
			Data   string `json:"data"`
		}
		if json.Unmarshal([]byte(p), &ev) != nil {
			ev.Data = p
		}
		b, _ := json.Marshal(map[string]any{"i": i, "s": ev.Stream, "d": ev.Data})
		i++
		enviar("", string(b))
	}
	// o Kaggle fechou sem o fim: a página reconecta sozinha e pula o que já viu
}

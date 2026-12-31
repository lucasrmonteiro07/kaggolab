package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// vivoColab: no Colab o próprio app guarda a saída do trabalho; repassa o que já veio e espera o resto.
func vivoColab(w http.ResponseWriter, r *http.Request, fl http.Flusher, slug string) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	t := acharTrabalho(slug)
	if t == nil {
		fmt.Fprint(w, "event: fim\ndata: {}\n\n")
		fl.Flush()
		return
	}
	fmt.Fprint(w, "event: pronto\ndata: {}\n\n")
	fl.Flush()
	i := 0
	for {
		novos, acabou, aviso := t.eventosDesde(i)
		for _, e := range novos {
			b, _ := json.Marshal(map[string]any{"i": i, "s": e.S, "d": e.D})
			fmt.Fprintf(w, "data: %s\n\n", b)
			i++
		}
		fl.Flush()
		if acabou {
			fmt.Fprint(w, "event: fim\ndata: {}\n\n")
			fl.Flush()
			return
		}
		select {
		case <-aviso:
		case <-time.After(3 * time.Second):
			if !t.meu { // rodando em outro processo: quem conta que acabou é o histórico no disco
				if t = acharTrabalho(slug); t == nil {
					fmt.Fprint(w, "event: fim\ndata: {}\n\n")
					fl.Flush()
					return
				}
			}
		case <-r.Context().Done():
			return
		}
	}
}

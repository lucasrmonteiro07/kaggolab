// Versão do app e aviso de versão nova (consulta a última release pública no GitHub, no máximo a cada 6 h).
package main

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const versaoApp = "1.4.1"

const repoGitHub = "lucasrmonteiro07/kaggolab"

type Versao struct {
	Atual    string `json:"atual"`
	Nova     string `json:"nova,omitempty"`
	Endereco string `json:"endereco,omitempty"`
}

var (
	muVersao     sync.Mutex
	versaoCache  Versao
	versaoQuando time.Time
)

func checarVersao() Versao {
	muVersao.Lock()
	defer muVersao.Unlock()
	if !versaoQuando.IsZero() && time.Since(versaoQuando) < 6*time.Hour {
		return versaoCache
	}
	v := Versao{Atual: versaoApp}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/"+repoGitHub+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "kaggolab/"+versaoApp)
	cli := &http.Client{Timeout: 8 * time.Second}
	if r, err := cli.Do(req); err == nil {
		var rel struct {
			Tag  string `json:"tag_name"`
			URL  string `json:"html_url"`
			Rasc bool   `json:"draft"`
			Pre  bool   `json:"prerelease"`
		}
		if r.StatusCode == 200 && json.NewDecoder(r.Body).Decode(&rel) == nil && !rel.Rasc && !rel.Pre {
			if t := strings.TrimPrefix(rel.Tag, "v"); maisNova(t, versaoApp) && strings.HasPrefix(rel.URL, "https://github.com/") {
				v.Nova, v.Endereco = t, rel.URL
			}
		}
		r.Body.Close()
	}
	versaoCache, versaoQuando = v, time.Now()
	return v
}

// maisNova compara versões "1.2.3" número a número.
func maisNova(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

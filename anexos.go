// Anexos: dados do Kaggle (datasets, modelos, competições e saída de outros notebooks) que o Kaggle monta em
// /kaggle/input antes de rodar. Aceita o link copiado do navegador ou a referência curta.
package main

import (
	"net/url"
	"strings"
)

type Anexos struct {
	Datasets, Modelos, Competicoes, Notebooks []string
}

func (a Anexos) vazio() bool {
	return len(a.Datasets)+len(a.Modelos)+len(a.Competicoes)+len(a.Notebooks) == 0
}

// classificarAnexos separa cada item pelo tipo. Devolve também os que não deu para entender.
func classificarAnexos(itens []string) (Anexos, []string) {
	var a Anexos
	var ruins []string
	visto := map[string]bool{}
	add := func(lista *[]string, ref string) {
		if !visto[ref] {
			visto[ref] = true
			*lista = append(*lista, ref)
		}
	}
	for _, bruto := range itens {
		s := strings.TrimSpace(bruto)
		if s == "" {
			continue
		}
		if u, err := url.Parse(s); err == nil && u.Host != "" {
			s = u.Path
		}
		s = strings.Trim(s, "/ ")
		s = strings.TrimPrefix(s, "www.kaggle.com/")
		s = strings.TrimPrefix(s, "kaggle.com/")
		if i := strings.IndexAny(s, "?#"); i >= 0 {
			s = s[:i]
		}
		p := strings.Split(strings.Trim(s, "/"), "/")
		tipo := ""
		switch p[0] {
		case "datasets", "competitions", "c", "models", "code":
			tipo, p = p[0], p[1:]
		}
		// os links de modelo às vezes trazem os nomes das partes: .../frameworks/x/variations/y/versions/1
		limpo := p[:0]
		for _, x := range p {
			switch x {
			case "frameworks", "variations", "versions", "data", "input", "output":
				continue
			}
			if x != "" {
				limpo = append(limpo, x)
			}
		}
		p = limpo
		switch {
		case tipo == "datasets" && len(p) >= 2:
			add(&a.Datasets, p[0]+"/"+p[1])
		case (tipo == "competitions" || tipo == "c") && len(p) >= 1:
			add(&a.Competicoes, p[0])
		case tipo == "code" && len(p) >= 2:
			add(&a.Notebooks, p[0]+"/"+p[1])
		case tipo == "models" && len(p) >= 4:
			add(&a.Modelos, strings.Join(p[:min(5, len(p))], "/"))
		case tipo == "" && len(p) == 1:
			add(&a.Competicoes, p[0])
		case tipo == "" && len(p) == 2:
			add(&a.Datasets, p[0]+"/"+p[1])
		case tipo == "" && (len(p) == 4 || len(p) == 5):
			add(&a.Modelos, strings.Join(p, "/"))
		default:
			ruins = append(ruins, strings.TrimSpace(bruto))
		}
	}
	return a, ruins
}

// anexosDoNotebook faz o caminho de volta (ao abrir um notebook), no formato que classificarAnexos entende.
func anexosDoNotebook(m metaKaggle) []string {
	var r []string
	r = append(r, m.DatasetDataSources...)
	r = append(r, m.ModelDataSources...)
	r = append(r, m.CompetitionDataSources...)
	for _, k := range m.KernelDataSources {
		r = append(r, "code/"+k)
	}
	return r
}

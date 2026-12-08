package main

import (
	"reflect"
	"strings"
	"testing"
)

func TestClassificarAnexos(t *testing.T) {
	a, ruins := classificarAnexos([]string{
		"https://www.kaggle.com/datasets/zillow/zecon?select=x.csv",
		"zillow/zecon", // repetido
		"https://www.kaggle.com/competitions/titanic/data",
		"house-prices",
		"https://www.kaggle.com/models/google/gemma/frameworks/transformers/variations/2b/versions/1",
		"google/gemma-3/transformers/gemma-3-1b-it/1",
		"https://www.kaggle.com/code/fulano/meu-notebook",
		"a/b/c",
	})
	quero := Anexos{
		Datasets:    []string{"zillow/zecon"},
		Competicoes: []string{"titanic", "house-prices"},
		Modelos:     []string{"google/gemma/transformers/2b/1", "google/gemma-3/transformers/gemma-3-1b-it/1"},
		Notebooks:   []string{"fulano/meu-notebook"},
	}
	if !reflect.DeepEqual(a, quero) {
		t.Fatalf("anexos = %+v", a)
	}
	if len(ruins) != 1 || ruins[0] != "a/b/c" {
		t.Fatalf("ruins = %v", ruins)
	}
	volta, _ := classificarAnexos(anexosDoNotebook(metaKaggle{
		DatasetDataSources: quero.Datasets, ModelDataSources: quero.Modelos,
		CompetitionDataSources: quero.Competicoes, KernelDataSources: quero.Notebooks,
	}))
	if !reflect.DeepEqual(volta, quero) {
		t.Fatalf("ida e volta = %+v", volta)
	}
}

func TestSintaxe(t *testing.T) {
	if acharPython() == nil {
		t.Skip("sem Python neste computador")
	}
	if err := checarSintaxe("import os\n!pip install x\n%time 1\nprint(1)\n"); err != nil {
		t.Fatalf("código válido recusado: %v", err)
	}
	err := checarSintaxe("x = 1\nprint(x\n")
	es, ok := err.(ErroSintaxe)
	if !ok || es.Linha == 0 || !strings.Contains(es.Msg, "linha") {
		t.Fatalf("erro esperado, veio %v", err)
	}
	// o próprio coletor de telemetria tem que ser Python válido
	if err := checarSintaxe(telemetriaPy); err != nil {
		t.Fatalf("telemetria inválida: %v", err)
	}
	log := "a\n" + marcaVivo + `{"t":0}` + "\nb\n" + marcaTelemetria + `{"a":[]}` + "\n"
	limpo, tele := separarTelemetria(log)
	if strings.Contains(limpo, "__AURORA") || string(tele) != `{"a":[]}` {
		t.Fatalf("separar: %q %s", limpo, tele)
	}
}

func TestWrapperColab(t *testing.T) {
	if acharPython() == nil {
		t.Skip("sem Python neste computador")
	}
	if err := checarSintaxe(wrapperColab("print('oi')\n!pip install x\n")); err != nil {
		t.Fatalf("wrapper do Colab inválido: %v", err)
	}
	for slug, quer := range map[string]bool{"colab-video": true, "video-colab": false} {
		if ehColab(slug) != quer {
			t.Fatalf("ehColab(%q)", slug)
		}
	}
}

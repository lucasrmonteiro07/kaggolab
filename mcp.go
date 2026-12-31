// Modo MCP: "Kaggolab.exe --mcp" vira um servidor MCP (stdio, JSON-RPC por linha) para o Claude e outros
// assistentes rodarem código nas máquinas do Kaggle com o mesmo token e as mesmas regras do app.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
}

var ferramentasMCP = []map[string]any{
	{
		"name":        "gpu_rodar",
		"description": "Roda um script Python numa máquina do Kaggle (GPU 2× Tesla T4, TPU v5e-8 ou CPU) ou do Google Colab (GPU T4, TPU v5e-1 ou CPU) e, por padrão, espera terminar e devolve o log e a lista de arquivos gerados. Salve os resultados em /kaggle/working (vale também no Colab). A fila de GPU do Kaggle pode levar minutos; o Colab entrega a máquina na hora, mas precisa de login feito no app Kaggolab e o trabalho só continua enquanto este servidor estiver aberto. Use pip com subprocess ou '!pip install ...'.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"codigo":      map[string]any{"type": "string", "description": "Código Python completo."},
				"titulo":      map[string]any{"type": "string", "description": "Nome do trabalho (5+ letras). O mesmo nome atualiza o mesmo notebook."},
				"maquina":     map[string]any{"type": "string", "enum": []string{"gpu", "tpu", "cpu"}, "description": "Padrão: gpu (2× T4 no Kaggle, 1× T4 no Colab)."},
				"provedor":    map[string]any{"type": "string", "enum": []string{"kaggle", "colab"}, "description": "Padrão: kaggle (30 h/semana de GPU, roda mesmo com tudo fechado). colab: sem fila, conta Google logada no app; anexos e internet desligada não se aplicam."},
				"internet":    map[string]any{"type": "boolean", "description": "Padrão: true."},
				"anexos":      map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Links ou referências de datasets, modelos, competições ou notebooks do Kaggle; ficam em /kaggle/input."},
				"horas_max":   map[string]any{"type": "number", "description": "Tempo máximo da execução, em horas (padrão 3)."},
				"esperar_min": map[string]any{"type": "number", "description": "Quanto esperar pelo fim, em minutos (padrão 30; 0 = só enviar)."},
			},
			"required": []string{"codigo"},
		},
	},
	{
		"name":        "gpu_situacao",
		"description": "Mostra o status de um trabalho enviado (QUEUED, RUNNING, COMPLETE, ERROR).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"slug": map[string]any{"type": "string"}}, "required": []string{"slug"}},
	},
	{
		"name":        "gpu_saida",
		"description": "Devolve o log e os arquivos da última execução de um trabalho. Com baixar=true, salva os arquivos em Downloads\\Kaggolab\\<slug> e devolve a pasta.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{
			"slug":   map[string]any{"type": "string"},
			"baixar": map[string]any{"type": "boolean"},
		}, "required": []string{"slug"}},
	},
	{
		"name":        "gpu_cota",
		"description": "Horas de GPU e TPU usadas e livres nesta semana do Kaggle.",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	},
	{
		"name":        "gpu_listar",
		"description": "Lista os notebooks da conta do Kaggle (mais recentes primeiro).",
		"inputSchema": map[string]any{"type": "object", "properties": map[string]any{}},
	},
}

func servirMCP(in io.Reader, out io.Writer) {
	var mu sync.Mutex
	var pendentes sync.WaitGroup
	defer pendentes.Wait() // stdin fechou: termina as chamadas em andamento antes de sair
	responder := func(id json.RawMessage, result any, rpcErr map[string]any) {
		msg := map[string]any{"jsonrpc": "2.0", "id": id}
		if rpcErr != nil {
			msg["error"] = rpcErr
		} else {
			msg["result"] = result
		}
		b, _ := json.Marshal(msg)
		mu.Lock()
		out.Write(append(b, '\n'))
		mu.Unlock()
	}
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var m rpcMsg
		if json.Unmarshal(sc.Bytes(), &m) != nil || m.Method == "" {
			continue
		}
		if len(m.ID) == 0 {
			continue // notificação (ex.: notifications/initialized)
		}
		switch m.Method {
		case "initialize":
			var p struct {
				ProtocolVersion string `json:"protocolVersion"`
			}
			_ = json.Unmarshal(m.Params, &p)
			responder(m.ID, map[string]any{
				"protocolVersion": vazio(p.ProtocolVersion, "2025-06-18"),
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "kaggolab", "version": versaoApp},
				"instructions":    "Roda código Python nas máquinas grátis do Kaggle (GPU T4 ×2, TPU, CPU) da conta configurada no Kaggolab.",
			}, nil)
		case "ping":
			responder(m.ID, map[string]any{}, nil)
		case "tools/list":
			responder(m.ID, map[string]any{"tools": ferramentasMCP}, nil)
		case "tools/call":
			id, params := m.ID, m.Params
			pendentes.Add(1)
			go func() { // chamadas longas (esperar a GPU) não travam as outras
				defer pendentes.Done()
				var p struct {
					Name      string          `json:"name"`
					Arguments json.RawMessage `json:"arguments"`
				}
				_ = json.Unmarshal(params, &p)
				txt, err := chamarFerramenta(p.Name, p.Arguments)
				if err != nil {
					responder(id, map[string]any{"content": []map[string]any{{"type": "text", "text": err.Error()}}, "isError": true}, nil)
					return
				}
				responder(id, map[string]any{"content": []map[string]any{{"type": "text", "text": txt}}}, nil)
			}()
		default:
			responder(m.ID, nil, map[string]any{"code": -32601, "message": "método desconhecido: " + m.Method})
		}
	}
}

func chamarFerramenta(nome string, args json.RawMessage) (string, error) {
	var a struct {
		Codigo     string   `json:"codigo"`
		Titulo     string   `json:"titulo"`
		Maquina    string   `json:"maquina"`
		Provedor   string   `json:"provedor"`
		Internet   *bool    `json:"internet"`
		Anexos     []string `json:"anexos"`
		HorasMax   float64  `json:"horas_max"`
		EsperarMin *float64 `json:"esperar_min"`
		Slug       string   `json:"slug"`
		Baixar     bool     `json:"baixar"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return "", fmt.Errorf("argumentos inválidos: %v", err)
		}
	}
	switch nome {
	case "gpu_cota":
		c, err := lerConta()
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("GPU: %.1f h usadas de %.0f h · TPU: %.1f h usadas de %.0f h · renova em %s",
			c.GPU.UsadoH, c.GPU.TotalH, c.TPU.UsadoH, c.TPU.TotalH, c.Renova), nil
	case "gpu_listar":
		l, err := listarNotebooks()
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for _, n := range l {
			fmt.Fprintf(&b, "%s · %s · %s\n", n.Slug, n.Titulo, n.UltimaVez)
		}
		return vazio(b.String(), "nenhum notebook"), nil
	case "gpu_situacao":
		s, err := situacao(a.Slug)
		if err != nil {
			return "", err
		}
		return s.texto(), nil
	case "gpu_saida":
		return textoSaida(a.Slug, a.Baixar)
	case "gpu_rodar":
		maq := map[string]string{"": "NvidiaTeslaT4", "gpu": "NvidiaTeslaT4", "tpu": "TpuV5E8", "cpu": "Cpu"}[strings.ToLower(a.Maquina)]
		if maq == "" {
			return "", fmt.Errorf("máquina desconhecida: %s (use gpu, tpu ou cpu)", a.Maquina)
		}
		if strings.TrimSpace(a.Titulo) == "" {
			a.Titulo = "kaggolab mcp " + time.Now().Format("0102-150405")
		}
		internet := a.Internet == nil || *a.Internet
		if a.HorasMax <= 0 {
			a.HorasMax = 3
		}
		prov := strings.ToLower(strings.TrimSpace(a.Provedor))
		switch prov {
		case "", "kaggle":
			prov = "kaggle"
		case "colab":
			if e := estadoColab(); !e.Logado {
				return "", fmt.Errorf("o Colab não está conectado: abra o app Kaggolab, clique em Colab no topo e entre com a conta Google (ou use provedor kaggle)")
			}
			a.Anexos = nil
		default:
			return "", fmt.Errorf("provedor desconhecido: %s (use kaggle ou colab)", a.Provedor)
		}
		env, err := rodar(Pedido{Titulo: a.Titulo, Codigo: a.Codigo, Maquina: maq, Internet: internet, HorasMax: a.HorasMax, Anexos: a.Anexos, Provedor: prov})
		if err != nil {
			return "", err
		}
		cab := fmt.Sprintf("enviado: %s (versão %d) · %s", env.Slug, env.Versao, env.Endereco)
		if env.Aviso != "" {
			cab += "\naviso: " + env.Aviso
		}
		espera := 30.0
		if a.EsperarMin != nil {
			espera = *a.EsperarMin
		}
		if espera <= 0 {
			return cab + "\nUse gpu_situacao e gpu_saida com esse slug.", nil
		}
		ini, limite := time.Now(), time.Now().Add(time.Duration(espera*float64(time.Minute)))
		visto := false
		for time.Now().Before(limite) {
			time.Sleep(10 * time.Second)
			s, err := situacao(env.Slug)
			if err != nil {
				continue
			}
			switch s.Status {
			case "QUEUED", "RUNNING":
				visto = true
				continue
			case "COMPLETE", "ERROR", "CANCEL_ACKNOWLEDGED":
				// logo depois de enviar, o Kaggle ainda pode responder com o status da versão anterior
				if !visto && time.Since(ini) < 45*time.Second {
					continue
				}
				saida, err := textoSaida(env.Slug, false)
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("%s\nstatus: %s · %s\n\n%s", cab, s.texto(), time.Since(ini).Round(time.Second), saida), nil
			}
		}
		return cab + fmt.Sprintf("\nAinda não terminou depois de %.0f min (pode estar na fila). Use gpu_situacao e gpu_saida com esse slug.", espera), nil
	}
	return "", fmt.Errorf("ferramenta desconhecida: %s", nome)
}

func textoSaida(slug string, baixar bool) (string, error) {
	s, err := lerSaida(slug)
	if err != nil {
		return "", err
	}
	log := s.Log
	if len(log) > 30000 {
		log = "[… início cortado …]\n" + log[len(log)-30000:]
	}
	var b strings.Builder
	b.WriteString("log:\n" + vazio(log, "(vazio)\n"))
	b.WriteString(fmt.Sprintf("\narquivos (%d):", len(s.Arquivos)))
	for i, f := range s.Arquivos {
		if i == 200 {
			b.WriteString(fmt.Sprintf("\n… e mais %d", len(s.Arquivos)-200))
			break
		}
		b.WriteString("\n- " + f.Nome)
	}
	if baixar && len(s.Arquivos) > 0 {
		dest, n, err := baixarSaida(slug, nil)
		if err != nil {
			return "", err
		}
		b.WriteString(fmt.Sprintf("\n\n%d arquivo(s) salvos em %s", n, dest))
	}
	return b.String(), nil
}

func (s Situacao) texto() string {
	txt := strings.TrimSpace(s.Status + " " + s.Falha)
	if s.Fase != "" {
		txt += " (" + s.Fase + ")"
	}
	if s.Aviso != "" {
		txt += "\naviso: " + s.Aviso
	}
	return txt
}

func rodarMCP() {
	go cuidarDasOrfas(context.Background())
	servirMCP(os.Stdin, os.Stdout)
	encerrarColab(20 * time.Second)
}

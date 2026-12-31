<p align="center">
  <img src="docs/banner.png" alt="Kaggolab: Kaggle e Google Colab num app só" width="100%">
</p>

<p align="center">
  <a href="https://github.com/lucasrmonteiro07/kaggolab/releases/latest"><img alt="Baixar" src="https://img.shields.io/github/v/release/lucasrmonteiro07/kaggolab?label=baixar&color=20beff&style=for-the-badge"></a>
  <img alt="Windows 10 e 11" src="https://img.shields.io/badge/Windows-10%20%7C%2011-0b0e13?style=for-the-badge&logo=windows&logoColor=white">
  <img alt="Go" src="https://img.shields.io/badge/Go-WebView2-00ADD8?style=for-the-badge&logo=go&logoColor=white">
  <a href="LICENSE"><img alt="Licença MIT" src="https://img.shields.io/badge/licen%C3%A7a-MIT-f9ab00?style=for-the-badge"></a>
</p>

<p align="center">
  <b>Escreva Python, escolha a máquina, clique em <i>Ligar e rodar</i>.</b><br>
  O Kaggolab liga uma GPU grátis no Kaggle ou no Colab, mostra a máquina trabalhando ao vivo<br>
  e traz de volta tudo o que o seu código gerou. Sem navegador, sem notebook, sem copiar e colar.
</p>

<p align="center">
  <img src="docs/tela-video.png" alt="Kaggolab gerando vídeo com IA em duas GPUs Tesla T4 do Kaggle" width="92%">
</p>

---

## Por que usar

|  | |
|---|---|
| ⚡ **Duas nuvens, um botão** | Kaggle (2× T4, TPU v5e-8) e Google Colab (T4, TPU v5e-1) lado a lado, cada um com o seu logo. |
| 🛟 **Plano B para fila travada** | Se a GPU do Kaggle ficar na fila além do tempo que você escolher, o trabalho sai da fila e roda no Colab (ou na CPU do Kaggle). Modelos de vídeo pesados trocam sozinhos por um modelo menor, com os mesmos prompts. |
| 🖥️ **A máquina na sua frente** | Placas, ventoinhas e LEDs seguem o estado real. Uso, VRAM, temperatura e potência de cada GPU, CPU e RAM, com gráficos. |
| 📜 **Console ao vivo** | A saída do script aparece enquanto ele roda, nos dois serviços. |
| 📦 **Resultados no seu PC** | Tudo o que o código salvar em `/kaggle/working` vem para `Downloads\Kaggolab\<trabalho>`. Vídeos e imagens abrem num player dentro do app. |
| ✅ **Erro antes de gastar cota** | A sintaxe é conferida com o Python local antes de enviar, e a linha com problema fica marcada. |
| 🤖 **Feito para agentes** | `Kaggolab.exe --mcp` vira um servidor MCP: o Claude e outros agentes rodam código na GPU por você. |

## O que dá para fazer

<table>
<tr>
<td width="50%" valign="top">

**Modelos prontos** no menu *Modelos*:

- Teste de GPU (placas, memória e TFLOPS)
- Vídeo com IA: **LTX-Video**, **Wan 2.1** e **AnimateDiff** (este na CPU, sem fila e sem cota)
- Imagem com **SDXL Turbo**
- Instalar pacotes e rodar
- Comandos de terminal (`git clone`, `wget`…)

Também abre `.py` e `.ipynb` do computador e anexa datasets, modelos e competições do Kaggle pelo link.

</td>
<td width="50%" valign="top">

<img src="docs/exemplo-ltx.gif" alt="Vídeo gerado pelo modelo LTX-Video numa GPU T4" width="100%">
<sub>Gerado com o modelo <i>LTX-Video</i> numa T4 do Kaggle: 2 vídeos de 832×480 em 7 minutos.</sub>

</td>
</tr>
</table>

## Kaggle ou Colab?

|  | <img src="web/logos/kaggle.svg" height="18" alt="Kaggle"> | <img src="web/logos/colab.svg" height="18" alt=""> **Colab** |
|---|---|---|
| **GPU** | 2× Tesla T4, 16 GB cada | 1× Tesla T4, 15 GB |
| **TPU** | v5e-8 (até 9 h por vez) | v5e-1 |
| **CPU** | 4 vCPU · 30 GB, sem cota | 2 vCPU · 12 GB |
| **Cota** | 30 h de GPU e 20 h de TPU por semana, mostradas no topo | a do Colab grátis, variável |
| **Fila** | pode esperar quando a GPU está concorrida | a máquina sai na hora |
| **Dados** | anexa datasets, modelos e competições | — |
| **Fica aberto?** | não: roda no Kaggle mesmo com o app fechado | sim: ao fechar, o app pergunta e desliga a máquina |

### Plano B

Com **Plano B após 15 min** ligado (o padrão), um trabalho de GPU ou TPU que ficar na fila do Kaggle por mais tempo que isso:

1. o app pede uma máquina no **Colab** ou, sem login no Colab, usa a **CPU do Kaggle**, que não tem fila;
2. só quando ela começa a rodar o trabalho sai da fila do Kaggle (o notebook recém-criado é apagado; um notebook com versões anteriores nunca é apagado). Se o Colab não entregar a máquina, o trabalho continua na fila;
3. se for um modelo de vídeo pesado (LTX-Video ou Wan 2.1), troca pelo **AnimateDiff-Lightning** com os mesmos prompts: numa T4 do Colab, 2 vídeos saem em ~3 min.

Trabalhos com datasets, modelos ou competições do Kaggle anexados não vão para o Colab, que não tem esses dados: eles ficam na fila.

Enquanto espera, a tela mostra quanto falta para o plano B assumir. O app também avisa quando há uma versão nova aqui no GitHub.

### Guardar modelos

Com **Guardar modelos** ligado (o padrão, só no Kaggle), os pesos que um trabalho baixa ficam guardados num notebook privado da sua conta, que o app esconde da lista. Na próxima execução eles são copiados para a máquina antes do seu código começar, sem baixar de novo.

- **O que é guardado:** o cache do Hugging Face (`~/.cache/huggingface`), o do torch hub (`~/.cache/torch`) e qualquer pasta marcada no script com uma linha `# kaggolab: guardar /caminho/da/pasta`. Os modelos de vídeo já marcam a pasta de pesos do Wan2GP.
- **Quando é guardado:** só quando a execução baixou algo novo (10 MB ou mais). O app roda o notebook de cache na CPU do Kaggle, sem gastar cota.
- **O que nunca é guardado:** o token do Hugging Face que o `login()` grava no cache.
- **Limite:** a saída de um trabalho no Kaggle vai até 20 GB. O que passar disso fica de fora e continua sendo baixado. O LTX-Video, com cerca de 20,6 GB de pesos, cabe só em parte.
- **Apagar:** apagar um trabalho apaga também os modelos guardados dele.

Medido num teste com um modelo de 1 GB na CPU do Kaggle: ler os modelos guardados vai a ~270 MB/s; baixar do Hugging Face vai a ~130 MB/s. O ganho é maior com modelos grandes e com fontes mais lentas que o Hugging Face.

<p align="center">
  <img src="docs/tela-colab.png" alt="Trabalho rodando na GPU T4 do Google Colab" width="92%">
</p>

## Começar

> Precisa de **Windows 10 ou 11** com o Microsoft Edge WebView2 (já vem no Windows 11).

1. **Baixe** o `Kaggolab.exe` em [Releases](https://github.com/lucasrmonteiro07/kaggolab/releases/latest) e abra. Não precisa instalar.
2. **Kaggle:** em kaggle.com › *Settings* › *API Tokens* › *Generate New Token*, copie o token (começa com `KGAT_`) e cole no botão ⚙️ do app. Para liberar a GPU, a conta precisa ter o telefone verificado.
3. **Colab** (opcional): instale a linha de comando do Colab e clique em **Entrar no Colab**:

   ```powershell
   uv tool install google-colab-cli
   ```

   O Google mostra um código; é só colar no app.

Pronto: escreva o código (ou escolha um modelo), escolha **Kaggle** ou **Colab** e a máquina, e clique em **Ligar e rodar** (ou `Ctrl+Enter`).

## Credenciais

Nenhuma credencial fica no código nem no repositório.

| O quê | Onde fica |
|---|---|
| Token do Kaggle | `.env` ao lado do `Kaggolab.exe` (no `.gitignore`), ou `%USERPROFILE%\.kaggle\access_token`, ou a variável `KAGGLE_API_TOKEN` |
| Login do Google (Colab) | cofre de credenciais do Windows, guardado pelo próprio Colab CLI |

O token nunca chega à página: a interface conversa só com um servidor local em `127.0.0.1`, com porta aleatória e chave por sessão. Veja o modelo em [`.env.example`](.env.example).

## Como funciona

```mermaid
flowchart LR
  UI["Janela WebView2<br/>(web/)"] -- "/api, /vivo<br/>chave por sessão" --> GO["Servidor local em Go<br/>127.0.0.1"]
  GO -- "API REST v1<br/>SaveKernel, logs ao vivo" --> K[("Kaggle<br/>T4 ×2 · TPU · CPU")]
  GO -- "google-colab-cli<br/>new · exec · download · stop" --> C[("Google Colab<br/>T4 · TPU · CPU")]
  GO -. "--mcp (stdio)" .- A["Claude e outros agentes"]
```

- **Kaggle:** o código vira um notebook privado, enviado pela API oficial (`api.kaggle.com/v1`). O console ao vivo vem do stream de log que a própria linha de comando do Kaggle usa.
- **Colab:** o app liga uma máquina com `colab new`, roda o script com `colab exec`, baixa os arquivos e desliga a máquina no fim.
- **Medidor:** uma linha no início do script mede GPU (`nvidia-smi`), CPU e RAM a cada 3 s. Ela sai do log e do código quando você reabre o trabalho.

## Usar com o Claude (MCP)

No app, clique em **Assistentes** no topo: ele mostra se o Claude Desktop, o Claude Code e o Cursor já estão conectados e conecta cada um com um clique (guarda uma cópia do arquivo de configuração antes de mexer). Para outro assistente, a mesma tela dá o JSON pronto para colar.

Pelo terminal, o equivalente é:

```bash
claude mcp add kaggolab -s user -- "C:\caminho\Kaggolab.exe" --mcp
```

| Ferramenta | Faz |
|---|---|
| `gpu_rodar` | envia código para GPU, TPU ou CPU, no Kaggle ou no Colab (`provedor`), e, se quiser, espera terminar |
| `gpu_situacao` | estado do trabalho (fila, rodando, concluído, erro) |
| `gpu_saida` | log e arquivos gerados, com opção de baixar |
| `gpu_cota` | horas de GPU e TPU que sobram na semana |
| `gpu_listar` | trabalhos recentes |

## Compilar

```powershell
go install github.com/tc-hib/go-winres@latest
go-winres make --arch amd64
go build -ldflags "-H windowsgui -s -w" -o Kaggolab.exe .
go test ./...
```

- Para testar sem janela, compile sem `-H windowsgui` e rode `Kaggolab.exe --so-servidor`: ele imprime o endereço da interface com a chave.
- O ícone é gerado por [`winres/gerar_icone.py`](winres/gerar_icone.py) (Pillow).

<details>
<summary><b>Estrutura do projeto</b></summary>

| Arquivo | Papel |
|---|---|
| `main.go`, `main_windows.go` | servidor local, janela WebView2, instância única, modo MCP |
| `kaggle.go` | cliente da API do Kaggle: enviar, situação, saída, cota, lista |
| `baixar.go` | baixa os arquivos gerados e sabe de qual versão do notebook eles são |
| `colab.go`, `vivo_colab.go` | trabalhos no Colab pelo `google-colab-cli` e console ao vivo |
| `colab_vida.go` | histórico do Colab dividido entre janela e MCP, e máquinas que sobraram ligadas |
| `vivo.go` | repassa o log ao vivo do Kaggle para a página (SSE) |
| `telemetria.go` | medidor de GPU, CPU e RAM injetado no script |
| `sintaxe.go` | checagem de sintaxe com o Python local |
| `anexos.go` | datasets, modelos e competições do Kaggle por link |
| `mcp.go` | servidor MCP por stdio |
| `mcpsetup.go` | conecta o Kaggolab ao Claude Desktop, Claude Code e Cursor |
| `cache.go` | guardar modelos: restaura e guarda pastas de pesos num notebook de cache privado |
| `web/maquina.js` | desenho da máquina: ventoinhas no ritmo do uso, LED pela temperatura, núcleos e RAM |
| `web/interface.js` | teclado nos seletores, console e tela dos assistentes |
| `config.go` | `.env` e migração de pastas |
| `versao.go` | versão do app e aviso de versão nova no GitHub |
| `web/planob.js` | plano B quando a fila do Kaggle trava |
| `testes/` | testes da interface no Node, com servidor e tela falsos (o `go test` já os chama) |
| `web/` | interface (HTML, CSS e JS puros) e os modelos prontos em `web/modelos/` |

</details>

## Aviso

Projeto independente, sem ligação com o Kaggle ou com o Google. *Kaggle* e *Google Colab* são marcas dos seus donos. Use as máquinas grátis com moderação e dentro dos termos de uso de cada serviço.

## Licença

[MIT](LICENSE)

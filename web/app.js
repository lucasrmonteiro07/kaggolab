"use strict";
// Kaggolab: interface. Toda chamada ao Kaggle passa pelo Go (/api/*) com a chave desta sessão.

const chave = new URLSearchParams(location.hash.slice(1)).get("k") || sessionStorage.getItem("k") || "";
sessionStorage.setItem("k", chave); // sobrevive a um recarregar da janela
history.replaceState(null, "", "/");
const $ = (id) => document.getElementById(id);

async function api(acao, dados = {}) {
  const r = await fetch("/api/" + acao, { method: "POST", headers: { "X-Chave": chave, "Content-Type": "application/json" }, body: JSON.stringify(dados) });
  let j = null;
  try { j = await r.json(); } catch { /* resposta sem corpo */ }
  if (!r.ok) { const e = new Error((j && j.erro) || ("erro " + r.status)); if (j && j.linha) e.linha = j.linha; throw e; }
  return j;
}

const toastT = {};
// acao = { rotulo, fazer }: um botão no aviso (ex.: desfazer), que fica mais tempo na tela. Ele tem lugar próprio:
// um aviso comum que chegue depois aparece junto e não leva o botão embora
function toast(msg, ruim = false, acao = null) {
  const id = acao ? "toastAcao" : "toast", t = $(id);
  if (acao) {
    $("toastBt").textContent = acao.rotulo;
    $("toastBt").onclick = () => { t.classList.remove("on"); acao.fazer(); };
  }
  $(id + "Txt").textContent = msg; t.classList.toggle("ruim", ruim); t.classList.add("on");
  $(id + "Ic").setAttribute("d", ruim ? "M12 8v5M12 16.5v.5M10.3 3.9 2.4 18a2 2 0 0 0 1.7 3h15.8a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0z" : "M20 6 9 17l-5-5");
  t.setAttribute("role", ruim ? "alert" : "status");
  clearTimeout(toastT[id]); toastT[id] = setTimeout(() => t.classList.remove("on"), acao ? 12000 : ruim ? 6000 : 3000);
}

// ---------- modelos ----------
const MODELOS = [
  { nome: "Teste de GPU", desc: "Mostra as placas, a memória e mede a velocidade", titulo: "teste de gpu", maquina: "NvidiaTeslaT4", limite: 1,
    codigo: `import shutil, subprocess, time, torch

if shutil.which("nvidia-smi"):
    print(subprocess.run(["nvidia-smi"], capture_output=True, text=True).stdout)
else:
    print("Esta máquina não tem GPU (nvidia-smi não existe). Escolha uma GPU antes de rodar este teste.")
print("PyTorch", torch.__version__, "| CUDA:", torch.cuda.is_available(), "| placas:", torch.cuda.device_count())

for i in range(torch.cuda.device_count()):
    p = torch.cuda.get_device_properties(i)
    print(f"  GPU {i}: {p.name}, {p.total_memory / 1e9:.1f} GB")

if torch.cuda.is_available():
    a = torch.randn(8192, 8192, device="cuda", dtype=torch.float16)
    torch.cuda.synchronize(); t = time.time()
    for _ in range(20):
        a @ a
    torch.cuda.synchronize()
    tflops = 20 * 2 * 8192**3 / (time.time() - t) / 1e12
    print(f"Multiplicação de matrizes FP16: {tflops:.1f} TFLOPS")

open("/kaggle/working/resultado.txt", "w").write("GPU ok\\n" if torch.cuda.is_available() else "sem GPU\\n")
` },
  { nome: "Teste de CPU", desc: "Mostra processador, núcleos, RAM e disco e mede a velocidade", titulo: "teste de cpu", maquina: "Cpu", limite: 1,
    codigo: `import os, platform, shutil, subprocess, time
import numpy as np

def linha(rotulo, valor):
    print(f"{rotulo:<14} {valor}")

modelo = next((l.split(":", 1)[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), platform.processor())
mem = {l.split(":")[0]: int(l.split()[1]) for l in open("/proc/meminfo")}
disco = shutil.disk_usage("/kaggle/working")

linha("Processador", modelo)
linha("Núcleos", f"{os.cpu_count()} (vCPU)")
linha("RAM", f"{mem['MemTotal'] / 1e6:.1f} GB no total, {mem['MemAvailable'] / 1e6:.1f} GB livres")
linha("Disco", f"{disco.total / 1e9:.0f} GB no total, {disco.free / 1e9:.0f} GB livres")
linha("Sistema", f"{platform.platform()} · Python {platform.python_version()}")
UTEIS = ("Architecture", "Thread(s) per core", "Core(s) per socket", "Socket(s)", "L3 cache", "Hypervisor vendor")
for l in subprocess.run(["lscpu"], capture_output=True, text=True).stdout.splitlines():
    if l.startswith(UTEIS):
        print("  " + " ".join(l.split()))
avx = [f for f in ("avx2", "avx512f", "amx_tile") if f" {f} " in open("/proc/cpuinfo").read()]
linha("Instruções", ", ".join(avx) or "sem AVX2")
print()

# um núcleo: laço em Python puro
t = time.time(); x = 0
for i in range(20_000_000):
    x += i
um = 20 / (time.time() - t)
linha("Um núcleo", f"{um:.1f} milhões de somas por segundo (Python puro)")

# todos os núcleos: multiplicação de matrizes FP32 com NumPy
n = 4096
a = np.random.rand(n, n).astype(np.float32)
a @ a  # aquece
t = time.time()
for _ in range(5):
    a @ a
gflops = 5 * 2 * n**3 / (time.time() - t) / 1e9
linha("Todos núcleos", f"{gflops:.0f} GFLOPS (matrizes FP32, NumPy)")

open("/kaggle/working/resultado_cpu.txt", "w").write(
    f"{modelo}\\n{os.cpu_count()} vCPU · {mem['MemTotal'] / 1e6:.1f} GB RAM\\n"
    f"um núcleo: {um:.1f} M somas/s · todos: {gflops:.0f} GFLOPS\\n")
` },
  { nome: "Vídeo com IA (Wan 2.1)", desc: "Vídeo curto a partir de texto, um por placa nas 2 GPUs", titulo: "video com ia", maquina: "NvidiaTeslaT4", limite: 3,
    arquivo: "modelos/video_wan.py", menor: "modelos/video_cpu.py" },
  { nome: "Vídeo com IA (LTX-Video)", desc: "O mais rápido na GPU: 2 vídeos de ~2 s, prompts longos em inglês", titulo: "video ltx", maquina: "NvidiaTeslaT4", limite: 3,
    arquivo: "modelos/video_ltx.py", menor: "modelos/video_cpu.py" },
  { nome: "Vídeo rápido na CPU (AnimateDiff)", desc: "2 s de vídeo sem fila e sem gastar cota (~20 min)", titulo: "video rapido cpu", maquina: "Cpu", limite: 1,
    arquivo: "modelos/video_cpu.py" },
  { nome: "Gerar imagem (SDXL Turbo)", desc: "Cria imagens a partir de um texto e salva como PNG", titulo: "gerar imagem sdxl", maquina: "NvidiaTeslaT4", limite: 1,
    codigo: `import torch
from diffusers import AutoPipelineForText2Image

PROMPTS = [
    "uma aurora boreal sobre montanhas nevadas, foto realista",
    "um café aconchegante numa rua de Porto Alegre à noite, chuva, luzes",
]

pipe = AutoPipelineForText2Image.from_pretrained(
    "stabilityai/sdxl-turbo", torch_dtype=torch.float16, variant="fp16"
).to("cuda")

for i, prompt in enumerate(PROMPTS, 1):
    img = pipe(prompt=prompt, num_inference_steps=4, guidance_scale=0.0).images[0]
    img.save(f"/kaggle/working/imagem_{i}.png")
    print("salvo:", f"imagem_{i}.png", "-", prompt)
` },
  { nome: "Instalar pacotes e rodar", desc: "pip install no começo, depois o seu código", titulo: "meu script", maquina: "NvidiaTeslaT4", limite: 3,
    codigo: `import subprocess, sys

def pip(*pacotes):
    subprocess.run([sys.executable, "-m", "pip", "install", "-q", *pacotes], check=True)

pip("rich")  # troque pelos pacotes que precisar

from rich import print
print("[bold green]Pacotes instalados.[/] Agora o seu código:")

# ...
` },
  { nome: "Comandos de terminal", desc: "Roda comandos de shell (git clone, wget, etc.)", titulo: "comandos shell", maquina: "NvidiaTeslaT4", limite: 1,
    codigo: `import subprocess

COMANDOS = """
nvidia-smi --query-gpu=name,memory.total --format=csv
df -h /kaggle/working
python --version
"""

for cmd in filter(None, map(str.strip, COMANDOS.splitlines())):
    print(f"$ {cmd}", flush=True)
    subprocess.run(cmd, shell=True, cwd="/kaggle/working")
` },
];

// ---------- estado ----------
const estado = {
  slug: "",            // notebook aberto no editor (vazio = novo)
  execSlug: "",        // notebook mostrado no painel de execução
  maquina: "NvidiaTeslaT4",
  acompanhando: "",    // slug sendo acompanhado
  timer: null, relogio: null, inicio: 0, vistoAtivo: false, enviadoEm: 0,
  arquivos: [], endereco: "", conta: null,
  provedor: "kaggle",  // onde o próximo trabalho roda: kaggle | colab
  colab: null,         // { instalado, logado, email, erro }
  vezEditor: 0,        // muda a cada troca do que está no editor
  base: "",            // o código como foi aberto ou enviado: se o editor for diferente, há edição a proteger
};
const ehColab = (slug) => /^colab-/.test(slug || "");
const provDe = (slug) => (ehColab(slug) ? "colab" : "kaggle");

const ROTULO = { ENVIADO: "Enviado", QUEUED: "Na fila", RUNNING: "Rodando", COMPLETE: "Concluído", ERROR: "Erro",
  CANCEL_REQUESTED: "Cancelando", CANCEL_ACKNOWLEDGED: "Cancelado", NEW_SCRIPT: "Ainda não rodou" };
const FINAIS = new Set(["COMPLETE", "ERROR", "CANCEL_ACKNOWLEDGED", "NEW_SCRIPT"]);
const NOME_MAQ = { NvidiaTeslaT4: "GPU T4", TpuV5E8: "TPU", Cpu: "CPU" };

// ---------- conta e cota ----------
function horas(h) {
  if (h < 1 / 60 && h > 0) return "< 1 min";
  const min = Math.floor(h * 60 + 1e-6); // arredonda para baixo: nunca mostra "29h60"
  const hh = Math.floor(min / 60), mm = min % 60;
  return mm ? `${hh}h${String(mm).padStart(2, "0")}` : `${hh}h`;
}
function pintarCota(el, c) {
  const usado = c.usadoH + c.reservadoH, pct = c.totalH ? Math.min(100, usado / c.totalH * 100) : 0;
  el.querySelector("b").textContent = `${horas(c.totalH - usado)} livres de ${horas(c.totalH)}`;
  el.querySelector("i").style.width = pct + "%";
  el.classList.toggle("alto", pct > 80);
  el.title = `Usado: ${horas(c.usadoH)} · reservado por execuções em andamento: ${horas(c.reservadoH)}`;
}
async function carregarConta() {
  try {
    const c = await api("conta");
    estado.conta = c;
    $("usuario").textContent = "@" + c.usuario;
    pintarCota($("cotaGPU"), c.gpu);
    pintarCota($("cotaTPU"), c.tpu);
    if (c.renova) {
      const d = new Date(c.renova);
      $("renova").textContent = "renova " + d.toLocaleDateString("pt-BR", { weekday: "short", day: "2-digit", month: "2-digit" }) + " " + d.toLocaleTimeString("pt-BR", { hour: "2-digit", minute: "2-digit" });
    }
    return true;
  } catch (e) {
    $("usuario").textContent = "sem conexão";
    toast(e.message, true);
    if (/token/i.test(e.message)) abrirConfig();
    return false;
  }
}

// ---------- lista ----------
function quando(iso) {
  if (!iso) return "nunca rodou";
  const s = (Date.now() - new Date(iso)) / 1000;
  if (s < 0) return new Date(iso).toLocaleString("pt-BR");
  if (s < 60) return "agora";
  if (s < 3600) return `há ${Math.floor(s / 60)} min`;
  if (s < 86400) return `há ${Math.floor(s / 3600)} h`;
  if (s < 86400 * 7) return `há ${Math.floor(s / 86400)} dias`;
  return new Date(iso).toLocaleDateString("pt-BR");
}
function chip(m, slug) {
  m = m || localStorage.getItem("maq:" + slug) || "";
  const colab = ehColab(slug) ? `<span class="chip colab">Colab</span>` : "";
  if (!m) return colab;
  const cls = /^tpu/i.test(m) ? "tpu" : m === "Cpu" ? "cpu" : "";
  return colab + `<span class="chip ${cls}">${NOME_MAQ[m] || m}</span>`;
}
const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c]));

async function carregarLista() {
  const ul = $("lista");
  try {
    const l = await api("listar");
    if (!l.length) { ul.innerHTML = `<li class="vazio">Nenhum ainda. Escreva um código e clique em Rodar.</li>`; return; }
    ul.innerHTML = l.map((n) => n.soSite ? `<li data-site="${esc(n.slug)}" tabindex="0" role="button" title="O nome começa com “colab-”, que o Kaggolab usa para os trabalhos do Colab: este abre no site do Kaggle"><b>${esc(n.titulo)}</b><small><span class="chip cpu">abre no site</span>${quando(n.ultimaVez)}</small></li>` : `<li data-slug="${esc(n.slug)}" tabindex="0" role="button" class="${n.slug === estado.slug ? "ativo" : ""}"${n.slug === estado.slug ? ' aria-current="true"' : ""}><b>${esc(n.titulo)}</b><small>${chip(n.maquina, n.slug)}${quando(n.ultimaVez)}</small></li>`).join("");
  } catch (e) {
    ul.innerHTML = `<li class="vazio">${esc(e.message)}</li>`;
  }
}
$("lista").addEventListener("click", (ev) => {
  const li = ev.target.closest("li[data-slug], li[data-site]");
  if (li) abrirItem(li);
});
function abrirItem(li) {
  if (li.dataset.site) api("site", { caminho: `https://www.kaggle.com/code/${estado.conta ? estado.conta.usuario : ""}/${li.dataset.site}` }).catch((e) => toast(e.message, true));
  else abrir(li.dataset.slug);
}
$("lista").addEventListener("keydown", (ev) => {
  const li = ev.target.closest("li[data-slug], li[data-site]"); if (!li) return;
  if (ev.key === "Enter" || ev.key === " ") { ev.preventDefault(); abrirItem(li); }
  else if (ev.key === "ArrowDown" || ev.key === "ArrowUp") { ev.preventDefault(); (ev.key === "ArrowDown" ? li.nextElementSibling : li.previousElementSibling)?.focus(); }
});

// ---------- editor ----------
const ta = $("codigo");
function numerar() {
  const n = ta.value.split("\n").length;
  let s = ""; for (let i = 1; i <= n; i++) s += i + "\n";
  $("numeros").textContent = s;
  $("numeros").scrollTop = ta.scrollTop;
}
ta.addEventListener("input", () => { numerar(); guardarRascunho(); });
ta.addEventListener("scroll", () => { $("numeros").scrollTop = ta.scrollTop; });
ta.addEventListener("keydown", (e) => {
  if (e.key === "Tab" && !e.ctrlKey && !e.altKey) {
    e.preventDefault();
    const { selectionStart: a, selectionEnd: b, value: v } = ta;
    if (e.shiftKey) {
      const ini = v.lastIndexOf("\n", a - 1) + 1;
      const tira = v.slice(ini, ini + 4).match(/^ {1,4}/);
      if (tira) { ta.setRangeText("", ini, ini + tira[0].length, "end"); ta.selectionStart = ta.selectionEnd = Math.max(ini, a - tira[0].length); }
    } else {
      ta.setRangeText("    ", a, b, "end");
    }
    numerar(); guardarRascunho();
  } else if (e.key === "Enter" && !e.ctrlKey) {
    // mantém a indentação da linha de cima (e acrescenta depois de ":")
    const { selectionStart: a, value: v } = ta;
    const ini = v.lastIndexOf("\n", a - 1) + 1;
    let ind = v.slice(ini, a).match(/^\s*/)[0];
    if (/:\s*$/.test(v.slice(ini, a))) ind += "    ";
    if (ind) { e.preventDefault(); ta.setRangeText("\n" + ind, a, ta.selectionEnd, "end"); numerar(); guardarRascunho(); }
  }
});

function slugDe(t) {
  return t.toLowerCase().normalize("NFD").replace(/[̀-ͯ]/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 50).replace(/-+$/, "");
}
// no Kaggle o nome não pode virar "colab-…" (é como o app reconhece os trabalhos do Colab): o envio põe "Kaggle " na frente
function slugKaggle(nome) { const s = slugDe(nome); return ehColab(s) ? slugDe("Kaggle " + nome) : s; }
function infoSlug() {
  const base = estado.provedor === "colab" ? slugDe($("nome").value) : slugKaggle($("nome").value);
  if (estado.provedor === "colab") {
    const s = ehColab(estado.slug) ? estado.slug : base ? "colab-" + base : "";
    $("slugInfo").textContent = s ? `Colab · ${s}${ehColab(estado.slug) ? "" : " (novo)"}` : "";
    return;
  }
  const s = ehColab(estado.slug) ? base : estado.slug || base;
  const u = estado.conta ? estado.conta.usuario : "";
  $("slugInfo").textContent = s ? `${u ? u + "/" : ""}${s}${estado.slug && !ehColab(estado.slug) ? "" : " (novo)"}` : "";
}
$("nome").addEventListener("input", () => { infoSlug(); guardarRascunho(); });

function escolherMaquina(v) {
  estado.maquina = v;
  for (const b of $("maquina").querySelectorAll("button")) b.setAttribute("aria-checked", String(b.dataset.v === v));
  ajustarLimite(v);
  if (typeof atualizarPlanoB === "function") atualizarPlanoB();
  guardarRascunho();
  // sem máquina ligada, a imagem mostra a máquina escolhida (desligada); o console do último trabalho continua
  if (!estado.acompanhando && (estado.vmMaq !== v || estado.vmProv !== estado.provedor)) {
    montarVM(v, estado.provedor); estadoVM("desligada"); $("tempo").textContent = "00:00";
    if (!estado.execSlug) termInicial();
  }
}
// a TPU do Kaggle vai até 9 h por sessão; CPU e GPU até 12 h (no Colab grátis, até 12 h)
const LIMITE_MAX = { TpuV5E8: 9 };
function ajustarLimite(v, sugerido) {
  const max = (estado.provedor === "kaggle" && LIMITE_MAX[v]) || 12, sel = $("limite");
  for (const o of sel.options) { o.disabled = +o.value > max; o.title = o.disabled ? "acima do máximo do Kaggle para esta máquina" : ""; }
  if (sugerido) sel.value = String(Math.min(sugerido, max));
  if (+sel.value > max) sel.value = String(max);
}
$("maquina").addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) escolherMaquina(b.dataset.v); });

// ---------- Kaggle ou Colab ----------
const ROTULOS_MAQ = {
  kaggle: { NvidiaTeslaT4: ["GPU T4 ×2", "2 × 16 GB"], TpuV5E8: ["TPU v5e-8", "8 chips"], Cpu: ["CPU", "sem cota"] },
  colab: { NvidiaTeslaT4: ["GPU T4", "1 × 15 GB"], TpuV5E8: ["TPU v5e-1", "1 chip"], Cpu: ["CPU", "2 vCPU"] },
};
function escolherProvedor(v, salvar = true) {
  estado.provedor = v === "colab" ? "colab" : "kaggle";
  const colab = estado.provedor === "colab";
  for (const b of $("provedor").querySelectorAll("button")) b.setAttribute("aria-checked", String(b.dataset.v === estado.provedor));
  for (const b of $("maquina").querySelectorAll("button")) {
    const [nome, sub] = ROTULOS_MAQ[estado.provedor][b.dataset.v];
    b.querySelector("span").textContent = nome; b.querySelector("small").textContent = sub;
  }
  // no Colab a máquina sempre tem internet e não há "Dados do Kaggle"
  $("internet").disabled = colab; if (colab) $("internet").checked = true;
  // guardar modelos usa notebooks do Kaggle: no Colab não vale
  $("guardar").disabled = colab; $("campoGuardar").classList.toggle("desligada", colab);
  $("anexos").disabled = colab;
  $("anexos").closest(".linha-anexos").classList.toggle("desligada", colab);
  $("anexos").title = colab ? "Os dados do Kaggle só podem ser anexados quando roda no Kaggle" : "";
  $("campoLimite").title = colab
    ? "Tempo máximo da execução: se passar, o Kaggolab desliga a máquina do Colab."
    : "Tempo máximo da execução: se passar, o Kaggle desliga a máquina. A cota só gasta o tempo usado de verdade.";
  ajustarLimite(estado.maquina);
  if (typeof atualizarPlanoB === "function") atualizarPlanoB();
  infoSlug();
  if (!estado.acompanhando && estado.vmProv !== estado.provedor) {
    montarVM(estado.maquina, estado.provedor); estadoVM("desligada"); $("tempo").textContent = "00:00";
    if (!estado.execSlug) { termInicial(); $("termTitulo").textContent = colab ? "console · colab-vm" : "console · kaggle-vm"; }
  }
  if (salvar) guardarRascunho();
  if (colab && estado.colab && !estado.colab.logado) abrirColab();
}
$("provedor").addEventListener("click", (e) => { const b = e.target.closest("button"); if (b) escolherProvedor(b.dataset.v); });
$("internet").addEventListener("change", guardarRascunho);
$("guardar").addEventListener("change", guardarRascunho);
$("limite").addEventListener("change", guardarRascunho);

function guardarRascunho() {
  try {
    localStorage.setItem("rascunho", JSON.stringify(rascunhoAtual()));
  } catch { /* sem espaço: ignora */ }
}
function rascunhoAtual() {
  return { slug: estado.slug, nome: $("nome").value, codigo: ta.value, maquina: estado.maquina, internet: $("internet").checked, guardar: $("guardar").checked, limite: $("limite").value, anexos: $("anexos").value, provedor: estado.provedor, planoB: $("planoB").checked, planoBMin: $("planoBMin").value, editado: ta.value !== estado.base };
}
// toda troca do que está no editor passa por aqui: se havia código não salvo, ele fica guardado e dá para desfazer
// salvo = false: o que entra é um rascunho com edição, que continua protegido
function trocarConteudo(aplicar, msg = "", salvo = true) {
  const editado = ta.value.trim() && ta.value !== estado.base ? rascunhoAtual() : null;
  if (editado) { try { localStorage.setItem("rascunhoAnterior", JSON.stringify(editado)); } catch { /* sem espaço: o desfazer usa a memória */ } }
  aplicar();
  estado.vezEditor++;
  estado.base = salvo ? ta.value : null;
  numerar(); infoSlug(); marcarLista(); guardarRascunho();
  if (editado) toast((msg ? msg + " " : "") + "O código que estava no editor foi guardado.", false, { rotulo: "Desfazer", fazer: () => trocarConteudo(() => aplicarRascunho(editado), "", false) });
  else if (msg) toast(msg);
}
function lerAnterior() {
  try { return JSON.parse(localStorage.getItem("rascunhoAnterior") || "null"); } catch { return null; }
}
function recuperarAnterior() {
  const r = lerAnterior(); // lido antes: a troca pode guardar outro no lugar
  if (r) trocarConteudo(() => aplicarRascunho(r), "Código anterior recuperado.", false);
}
function restaurarRascunho() {
  let r = null;
  try { r = JSON.parse(localStorage.getItem("rascunho") || "null"); } catch { /* ignora */ }
  if (!r) { escolherProvedor("kaggle", false); aplicarModelo(MODELOS[0]); return; }
  aplicarRascunho(r);
  estado.base = r.editado === false ? ta.value : null; // null: não se sabe, então protege
  guardarRascunho(); // aplicar o rascunho já o gravou, ainda sem a base
}
function aplicarRascunho(r) {
  estado.slug = r.slug || "";
  escolherProvedor(r.provedor || provDe(r.slug), false);
  $("nome").value = r.nome || ""; ta.value = modeloAtual(r.codigo || "");
  $("internet").checked = r.internet !== false; $("guardar").checked = r.guardar !== false; $("limite").value = r.limite || "12";
  $("anexos").value = r.anexos || ""; infoAnexos();
  $("planoB").checked = r.planoB !== false; if (r.planoBMin) $("planoBMin").value = r.planoBMin;
  escolherMaquina(r.maquina || "NvidiaTeslaT4");
  numerar(); infoSlug();
}

function novo() {
  if (!estado.acompanhando) { mostrarExecucao("", "", "", "NvidiaTeslaT4"); $("tempo").textContent = "00:00"; limparMedidores(); termInicial(); }
  trocarConteudo(() => {
    estado.slug = ""; $("nome").value = ""; ta.value = "";
    escolherMaquina("NvidiaTeslaT4"); $("internet").checked = true;
    $("anexos").value = ""; infoAnexos();
  });
  $("nome").focus();
}
$("btNovo").addEventListener("click", novo);

async function aplicarModelo(m) {
  let codigo = m.codigo;
  if (m.arquivo) {
    try { const r = await fetch(m.arquivo); if (!r.ok) throw new Error(); codigo = await r.text(); }
    catch { toast("Não consegui carregar esse modelo.", true); return; }
  }
  trocarConteudo(() => {
    estado.slug = ""; $("nome").value = m.titulo; ta.value = codigo;
    escolherMaquina(m.maquina); $("internet").checked = true;
    if (m.limite) ajustarLimite(m.maquina, m.limite);
  });
}
const ROTULO_MAQ = { NvidiaTeslaT4: ["gpu", "GPU"], TpuV5E8: ["tpu", "TPU"], Cpu: ["cpu", "CPU"] };
$("menuModelos").innerHTML = MODELOS.map((m, i) => {
  const [c, r] = ROTULO_MAQ[m.maquina] || ["gpu", "GPU"];
  return `<button role="menuitem" tabindex="-1" data-i="${i}"><span class="item-topo">${esc(m.nome)}<span class="chip ${c}">${r}</span></span><small>${esc(m.desc)}</small></button>`;
}).join("") + `<button role="menuitem" tabindex="-1" id="btAnterior" hidden><span class="item-topo">Recuperar código anterior</span><small id="anteriorDesc"></small></button>`;
// menu no padrão de teclado: setas, Home/End, Esc devolve o foco ao botão
function abrirMenu(foco = 0) {
  const m = $("menuModelos"), r = lerAnterior();
  $("btAnterior").hidden = !r;
  $("anteriorDesc").textContent = r ? `O último código não salvo que saiu do editor${r.nome ? `: “${r.nome}”` : ""}` : "";
  const itens = [...m.querySelectorAll("[role=menuitem]:not([hidden])")];
  // mede antes de mostrar: com o menu aberto por inteiro, a barra de rolagem já teria mudado os botões de lugar
  const centro = m.closest(".centro").getBoundingClientRect(), bt = $("btModelos").getBoundingClientRect();
  m.classList.remove("a-direita");
  // rola por dentro em vez de esticar a página
  m.style.maxHeight = Math.max(160, Math.round(Math.min(centro.bottom, globalThis.innerHeight || Infinity) - bt.bottom - 14)) + "px";
  m.hidden = false; $("btModelos").setAttribute("aria-expanded", "true");
  // abre para a esquerda do botão; se faltar espaço nessa direção (janela estreita), abre para a direita
  m.classList.toggle("a-direita", bt.right - m.offsetWidth < centro.left);
  requestAnimationFrame(() => m.classList.add("aberto"));
  itens.at(foco)?.focus();
}
function fecharMenu(devolver = false) {
  const m = $("menuModelos");
  if (m.hidden) return;
  m.classList.remove("aberto"); m.hidden = true; $("btModelos").setAttribute("aria-expanded", "false");
  if (devolver) $("btModelos").focus();
}
$("btModelos").addEventListener("click", (e) => { e.stopPropagation(); $("menuModelos").hidden ? abrirMenu() : fecharMenu(); });
$("btModelos").addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown") { e.preventDefault(); abrirMenu(0); }
  if (e.key === "ArrowUp") { e.preventDefault(); abrirMenu(-1); }
});
$("menuModelos").addEventListener("keydown", (e) => {
  const itens = [...$("menuModelos").querySelectorAll("[role=menuitem]:not([hidden])")], i = itens.indexOf(document.activeElement);
  const ir = (k) => { e.preventDefault(); itens[(k + itens.length) % itens.length].focus(); };
  if (e.key === "ArrowDown") ir(i + 1);
  else if (e.key === "ArrowUp") ir(i - 1);
  else if (e.key === "Home") ir(0);
  else if (e.key === "End") ir(-1);
  else if (e.key === "Escape") { e.preventDefault(); fecharMenu(true); }
  else if (e.key === "Tab") fecharMenu();
});
$("menuModelos").addEventListener("click", (e) => { const b = e.target.closest("button"); if (!b) return; fecharMenu(true); if (b.id === "btAnterior") recuperarAnterior(); else aplicarModelo(MODELOS[+b.dataset.i]); });
document.addEventListener("click", () => fecharMenu());

// abrir arquivo .py / .ipynb do computador
$("btArquivo").addEventListener("click", () => $("arquivo").click());
$("arquivo").addEventListener("change", async () => {
  const f = $("arquivo").files[0]; $("arquivo").value = "";
  if (!f) return;
  let txt = await f.text();
  if (/\.ipynb$/i.test(f.name)) {
    try {
      const nb = JSON.parse(txt);
      txt = nb.cells.map((c) => {
        const s = Array.isArray(c.source) ? c.source.join("") : (c.source || "");
        if (c.cell_type === "code") return "# %%\n" + s.split("\n").map((l) => (/^\s*[!%]/.test(l) ? shellParaPython(l) : l)).join("\n");
        return "# %% [markdown]\n" + s.split("\n").map((l) => "# " + l).join("\n");
      }).join("\n\n");
    } catch { toast("Não consegui ler esse .ipynb", true); return; }
  }
  trocarConteudo(() => {
    estado.slug = ""; ta.value = txt;
    $("nome").value = f.name.replace(/\.(py|ipynb|txt)$/i, "").replace(/[_-]+/g, " ").slice(0, 50);
  }, `Arquivo carregado: ${f.name}.`);
});
// "!pip install x" e "%cd pasta" de notebook viram Python que roda num script
function shellParaPython(l) {
  const ind = l.match(/^\s*/)[0], s = l.trim();
  if (s.startsWith("!")) return `${ind}__import__("subprocess").run(${JSON.stringify(s.slice(1))}, shell=True)`;
  if (/^%cd\s+/.test(s)) return `${ind}__import__("os").chdir(${JSON.stringify(s.replace(/^%cd\s+/, ""))})`;
  if (/^%(pip)\s+/.test(s)) return `${ind}__import__("subprocess").run(${JSON.stringify("pip " + s.replace(/^%pip\s+/, ""))}, shell=True)`;
  return ind + "# " + s;
}

// ---------- a máquina virtual ----------
const MAQ = {
  NvidiaTeslaT4: { id: "kaggle-vm · gpu-t4x2", spec: "4 vCPU · 29 GB RAM · 2× NVIDIA Tesla T4 16 GB", tipo: "gpu", placas: 2, nome: "GPU T4 ×2", vram: 16 },
  TpuV5E8: { id: "kaggle-vm · tpu-v5e-8", spec: "TPU v5e · 8 chips · 128 GB HBM", tipo: "tpu", nome: "TPU v5e-8", nucleos: 8 },
  Cpu: { id: "kaggle-vm · cpu", spec: "4 vCPU · 30 GB RAM", tipo: "cpu", nome: "CPU", vcpu: 4, ram: 30 },
};
const MAQ_COLAB = {
  NvidiaTeslaT4: { id: "colab-vm · gpu-t4", spec: "2 vCPU · 12 GB RAM · 1× NVIDIA Tesla T4 15 GB", tipo: "gpu", placas: 1, nome: "GPU T4 do Colab", vram: 15 },
  TpuV5E8: { id: "colab-vm · tpu-v5e-1", spec: "TPU v5e · 1 chip · 16 GB HBM", tipo: "tpu", nome: "TPU v5e-1 do Colab", nucleos: 1 },
  Cpu: { id: "colab-vm · cpu", spec: "2 vCPU · 12 GB RAM", tipo: "cpu", nome: "CPU do Colab", vcpu: 2, ram: 12 },
};
const ESTADO_VM = { ENVIADO: "fila", QUEUED: "fila", RUNNING: "ligada", COMPLETE: "concluida", ERROR: "erro", CANCEL_REQUESTED: "erro", CANCEL_ACKNOWLEDGED: "erro" };
const TEXTO_VM = { desligada: "desligada", fila: "na fila", ligada: "ligada", concluida: "concluída", erro: "erro" };
const MEDIDAS = [["uso", "Uso"], ["vram", "VRAM (GB)"], ["temp", "Temp."], ["pot", "Potência"]];
const MEDIDAS_TPU = [["uso", "Uso médio"], ["hbm", "HBM (GB)"], ["ativos", "Chips em uso"], ["pico", "Chip mais carregado"]];

function maqInfo(m, prov = estado.vmProv) { const t = prov === "colab" ? MAQ_COLAB : MAQ; return t[m] || t.NvidiaTeslaT4; }

function montarVM(m, prov = estado.provedor) {
  estado.vmProv = prov === "colab" ? "colab" : "kaggle";
  const q = maqInfo(m, estado.vmProv);
  estado.vmMaq = m;
  $("vmNome").textContent = q.id;
  $("vmSpec").textContent = q.spec;
  let html = "";
  if (q.tipo === "gpu") {
    for (let i = 0; i < q.placas; i++) {
      html += `<div class="slot">
        <div class="slot-rotulo"><span>GPU ${i} · PCIe slot ${i + 1}</span><span id="gpuNome${i}">Tesla T4</span></div>
        <div class="placa" data-i="${i}"><span class="suporte" aria-hidden="true"></span><div class="placa-corpo">
          ${ventoinhaHTML("gpu" + i)}
          <div class="placa-nome"><b>TESLA T4</b><small>${q.vram} GB GDDR6 · 70 W</small><span class="carga" aria-hidden="true"><i></i></span></div>
          ${ventoinhaHTML("gpu" + i)}
        </div></div>
        <div class="medidas">${MEDIDAS.map(([k, r]) => `<div class="med vazio" id="med-${i}-${k}"><span>${r}</span><b>—</b><svg viewBox="0 0 100 20" preserveAspectRatio="none"><polyline points=""/></svg></div>`).join("")}</div>
      </div>`;
    }
  } else if (q.tipo === "cpu") {
    // placa-mãe: pentes de RAM, o processador no soquete e o cooler
    html = `<div class="slot">
      <div class="slot-rotulo"><span>Processador · soquete 0</span><span>${q.vcpu} vCPU · 2.2 GHz</span></div>
      <div class="mobo">
        <div class="dimms" title="${q.ram} GB de RAM">${Array.from({ length: q.ram > 16 ? 4 : 2 }, (_, k) => `<i style="animation-delay:${(k * 0.2).toFixed(1)}s"><b></b></i>`).join("")}<small>${q.ram} GB RAM</small></div>
        <div class="soquete"><div class="cpu-pkg"><div class="ihs">
          <b>vCPU ×${q.vcpu}</b><small>x86-64 · 2.2 GHz</small>
          <div class="nucleos">${Array.from({ length: q.vcpu }, (_, k) => `<div class="nucleo" style="animation-delay:${(k * 0.17).toFixed(2)}s"><i></i></div>`).join("")}</div>
        </div></div></div>
        <div class="cooler">${ventoinhaHTML("cpu")}<small>CPU FAN</small></div>
      </div>
    </div>`;
  } else if (q.tipo === "tpu") {
    // placa da TPU: um chip por núcleo, cada um com a carga (duty cycle) e a memória HBM em uso
    const n = q.nucleos || 1, col = Math.min(4, n);
    html = `<div class="slot">
      <div class="slot-rotulo"><span>Acelerador TPU · ${n} chip${n > 1 ? "s" : ""}</span><span>${q.nome} · 16 GB HBM por chip</span></div>
      <div class="tpu-placa"><div class="tpu-chips" style="--col:${col}">${Array.from({ length: n }, (_, k) => `<div class="tpu-chip" data-k="${k}" style="animation-delay:${((Math.floor(k / col) + k % col) * 0.14).toFixed(2)}s"><span class="tpu-carga" aria-hidden="true"></span><b>${k}</b><span class="tpu-hbm" aria-hidden="true"><i></i></span></div>`).join("")}</div></div>
      <div class="medidas">${MEDIDAS_TPU.map(([k, r]) => `<div class="med vazio" id="med-tpu-${k}"><span>${r}</span><b>—</b><svg viewBox="0 0 100 20" preserveAspectRatio="none"><polyline points=""/></svg></div>`).join("")}</div>
    </div>`;
  } else {
    const n = q.nucleos || 4, col = Math.min(4, n);
    html = `<div class="slot">
      <div class="slot-rotulo"><span>${q.tipo === "tpu" ? "Acelerador TPU" : "Processador"}</span><span>${q.nome}</span></div>
      <div class="chip-placa ${q.tipo}"><div class="nucleos" style="grid-template-columns: repeat(${col}, 26px)">${Array.from({ length: n }, (_, k) => `<div class="nucleo" style="animation-delay:${((Math.floor(k / col) + k % col) * 0.14).toFixed(2)}s"></div>`).join("")}</div></div>
    </div>`;
  }
  $("slots").innerHTML = html;
  $("vm").classList.remove("medindo");
  limparMedidores();
  animarVentoinhas();
}

function estadoVM(e) {
  if ($("vm").dataset.estado !== e) $("vm").classList.remove("medindo");
  $("vm").dataset.estado = e; document.body.dataset.vm = e;
  ventoinhasPorEstado(e);
  $("vmEstado").textContent = TEXTO_VM[e] || e;
  document.querySelector(".vm-relogio small").textContent = e === "fila" ? "na fila há" : e === "ligada" ? "tempo ligada" : e === "desligada" ? "tempo ligada" : "tempo total";
}

function limparMedidores() {
  for (const id of ["medCPU", "medRAM"]) { const el = $(id); el.querySelector("b").textContent = "–"; el.querySelector("i").style.width = "0"; }
  $("vmNota").textContent = "As medidas aparecem durante a execução.";
}

function spark(svg, valores, max) {
  const v = valores.filter((x) => x != null);
  if (v.length < 2) { svg.querySelector("polyline").setAttribute("points", ""); return; }
  const m = max || Math.max(...v, 1);
  const pts = valores.map((x, i) => x == null ? null : `${(i / (valores.length - 1) * 100).toFixed(1)},${(20 - Math.min(1, x / m) * 18 - 1).toFixed(1)}`).filter(Boolean);
  svg.querySelector("polyline").setAttribute("points", pts.join(" "));
}

function fmtDur(s) { const m = Math.floor(s / 60); return m ? `${m} min ${s % 60} s` : `${s} s`; }

// t = { gpus: [{nome, mem}], a: [[seg, cpu%, ramGB, [[uso%, vramMB, tempC, potW], ...]], ...], ram: totalGB }
function aplicarTelemetria(t, aoVivo = false) {
  if (!t || !t.a) {
    if (aoVivo) return;
    limparMedidores();
    $("vmNota").textContent = "Este trabalho foi enviado sem o medidor do Kaggolab: sem medidas da máquina.";
    return;
  }
  const a = t.a, maxReal = (arr) => arr.reduce((m, x) => (x != null && x > m ? x : m), -Infinity);
  const ultimo = (arr) => { for (let i = arr.length - 1; i >= 0; i--) if (arr[i] != null) return arr[i]; return -Infinity; };
  const max = aoVivo ? ultimo : maxReal, sufixo = aoVivo ? "" : " máx";
  const media = (arr) => { const v = arr.filter((x) => x != null); return v.length ? v.reduce((s, x) => s + x, 0) / v.length : null; };
  (t.gpus || []).forEach((g, i) => {
    const nome = $("gpuNome" + i); if (nome) nome.textContent = g.nome.replace(/^NVIDIA\s*/i, "");
    const serie = (k) => a.map((x) => (x[3] && x[3][i] ? x[3][i][k] : null));
    const uso = serie(0), vram = serie(1), temp = serie(2), pot = serie(3);
    const set = (k, txt, valores, escala) => {
      const el = $(`med-${i}-${k}`); if (!el) return;
      el.classList.toggle("vazio", txt == null);
      el.querySelector("b").textContent = txt ?? "—";
      spark(el.querySelector("svg"), valores, escala);
    };
    const mu = max(uso), mv = max(vram), mt = max(temp), mp = max(pot);
    set("uso", isFinite(mu) ? `${Math.round(mu)}%${sufixo}` : null, uso, 100);
    set("vram", isFinite(mv) ? `${(mv / 1024).toFixed(1)}/${((g.mem || 15360) / 1024).toFixed(0)}` : null, vram, g.mem || null);
    set("temp", isFinite(mt) ? `${Math.round(mt)} °C` : null, temp, 95);
    set("pot", isFinite(mp) ? `${Math.round(mp)} W` : null, pot, 75);
    const mUso = media(uso);
    if (mUso != null && $(`med-${i}-uso`)) $(`med-${i}-uso`).title = `média ${Math.round(mUso)}%`;
    cargaGPU(i, aoVivo ? mu : (mUso ?? mu), mt, aoVivo);
  });
  const cpu = aoVivo ? ultimo(a.map((x) => x[1])) : media(a.map((x) => x[1])), ram = max(a.map((x) => x[2]));
  if (cpu != null && isFinite(cpu)) { $("medCPU").querySelector("b").textContent = `${Math.round(cpu)}%${aoVivo ? "" : " méd"}`; $("medCPU").querySelector("i").style.width = Math.min(100, cpu) + "%"; }
  if (isFinite(ram) && t.ram) { $("medRAM").querySelector("b").textContent = `${ram.toFixed(1)}/${Math.round(t.ram)} GB`; $("medRAM").querySelector("i").style.width = Math.min(100, ram / t.ram * 100) + "%"; }
  cargaCPU(cpu, ram, t.ram, aoVivo);
  if (t.tpus && t.tpus.n) aplicarTPU(t, max, media, aoVivo, sufixo);
  const dur = a.length ? a[a.length - 1][0] : 0;
  const tipo = maqInfo(estado.vmMaq).tipo;
  const semGPU = tipo === "gpu" && !(t.gpus || []).length;
  const semTPU = tipo === "tpu" && !(t.tpus && t.tpus.n);
  if (aoVivo) { $("vmNota").textContent = semGPU ? "Ao vivo · nenhuma GPU detectada até agora." : semTPU ? `Ao vivo · ${fmtDur(dur)} · a TPU aparece quando o código começar a usá-la.` : `Ao vivo · atualiza a cada 9 s · ${fmtDur(dur)} de execução`; return; }
  $("vmNota").textContent = semGPU ? "Nenhuma GPU foi detectada nessa execução." : semTPU ? "O código não chegou a usar a TPU (ou ela não informou as medidas)." : `Medido a cada 3 s durante ${fmtDur(dur)} de execução (máximos; passe o mouse para a média).`;
}

// TPU: uso (duty cycle) e HBM por chip, vindos do runtime da TPU (libtpu) pela linha do medidor
function aplicarTPU(t, max, media, aoVivo, sufixo) {
  const a = t.a, n = t.tpus.n, hbmTot = t.tpus.hbm || 16;
  const chip = (k, j) => a.map((x) => (x[4] && x[4][k] && x[4][k][j] != null ? x[4][k][j] : null));
  const usoMedio = a.map((x) => (x[4] && x[4].length ? x[4].reduce((s, c) => s + (c[0] || 0), 0) / x[4].length : null));
  const hbmSoma = a.map((x) => (x[4] && x[4].length ? x[4].reduce((s, c) => s + (c[1] || 0), 0) : null));
  const ativos = a.map((x) => (x[4] && x[4].length ? x[4].filter((c) => (c[0] || 0) >= 5).length : null));
  const porChip = Array.from({ length: n }, (_, k) => {
    const u = chip(k, 0), h = chip(k, 1);
    return [aoVivo ? max(u) : media(u), max(h)];
  });
  const set = (k, txt, valores, escala) => {
    const el = $("med-tpu-" + k); if (!el) return;
    el.classList.toggle("vazio", txt == null); el.querySelector("b").textContent = txt ?? "—";
    spark(el.querySelector("svg"), valores, escala);
  };
  const mu = max(usoMedio), mh = max(hbmSoma), ma = max(ativos);
  set("uso", isFinite(mu) ? `${Math.round(mu)}%${sufixo}` : null, usoMedio, 100);
  set("hbm", isFinite(mh) ? `${mh.toFixed(1)}/${Math.round(hbmTot * n)}` : null, hbmSoma, hbmTot * n);
  set("ativos", isFinite(ma) ? `${ma} de ${n}` : null, ativos, n);
  const pico = porChip.reduce((m, c, k) => (c[0] != null && isFinite(c[0]) && (m < 0 || c[0] > porChip[m][0]) ? k : m), -1);
  set("pico", pico >= 0 ? `chip ${pico} · ${Math.round(porChip[pico][0])}%` : null, chip(Math.max(0, pico), 0), 100);
  cargaTPU(porChip, hbmTot, aoVivo);
}

// ---------- ao vivo ----------
// O app repassa o log que o Kaggle publica durante a execução. Cada evento vem numerado: se a conexão cair,
// o Kaggle reenvia tudo do começo e aqui se pula o que já foi mostrado.
const MARCA_VIVO = "__AURORA_VIVO__", MARCA_FINAL = "__AURORA_TELEMETRIA__";
const vivo = { fonte: null, slug: "", vistos: 0, resto: { stdout: "", stderr: "" }, serie: [], gpus: [], ram: 0, div: null, fila: [], medir: false, agendado: 0 };
function desligarVivo() { descarregarVivo(); vivo.fonte?.close(); vivo.fonte = null; vivo.slug = ""; }
function ruidoKaggle(l) { return l.includes("[NbConvertApp]") || (l.includes("SyntaxWarning: invalid escape sequence") && /mistune|nbconvert/.test(l)); }
function ligarVivo(slug) {
  if (vivo.slug === slug) return;
  desligarVivo();
  Object.assign(vivo, { slug, vistos: 0, resto: { stdout: "", stderr: "" }, serie: [], gpus: [], ram: 0, tpus: null, div: null, fila: [], medir: false });
  const f = new EventSource(`/vivo/${encodeURIComponent(slug)}?k=${encodeURIComponent(chave)}`);
  vivo.fonte = f;
  f.addEventListener("pronto", () => { if (!vivo.div) termLinha("kaggolab", "conectado ao console da máquina"); });
  f.addEventListener("fim", () => { if (vivo.fonte === f) { f.close(); vivo.fonte = null; } });
  f.addEventListener("erro", (e) => {
    f.close(); if (vivo.fonte === f) vivo.fonte = null;
    try { termLinha("kaggle", JSON.parse(e.data) + " · a saída completa chega quando terminar"); } catch { /* ignora */ }
  });
  f.onmessage = (e) => {
    if (vivo.fonte !== f) return;
    let ev; try { ev = JSON.parse(e.data); } catch { return; }
    if (ev.i < vivo.vistos) return;
    vivo.vistos = ev.i + 1;
    const canal = ev.s === "stderr" ? "stderr" : "stdout";
    const partes = (vivo.resto[canal] + (ev.d || "")).split("\n");
    vivo.resto[canal] = partes.pop();
    for (const l of partes) linhaVivo(l, canal);
  };
}
function linhaVivo(l, canal) {
  const i = l.indexOf(MARCA_VIVO);
  if (i >= 0) {
    try {
      const v = JSON.parse(l.slice(i + MARCA_VIVO.length));
      if (v.n && v.n.length) vivo.gpus = v.n;
      if (v.rt) vivo.ram = v.rt;
      if (v.tn) vivo.tpus = v.tn;
      vivo.serie.push([v.t, v.c, v.r, v.g || [], v.tp || null]);
      if (vivo.serie.length > 400) vivo.serie.shift();
      vivo.medir = true; agendarVivo();
    } catch { /* amostra quebrada: ignora */ }
    return;
  }
  // o aviso da conversão do Kaggle ocupa duas linhas: a do aviso e a do código citado (começa com espaço)
  if (vivo.pular) { vivo.pular = false; if (/^\s/.test(l)) return; }
  if (ruidoKaggle(l)) { vivo.pular = l.includes("SyntaxWarning"); return; }
  if (l.includes(MARCA_FINAL)) return;
  vivo.fila.push([l, canal]); agendarVivo();
}
// as linhas entram na tela juntas, uma vez por quadro: um log de milhares de linhas não trava a janela. Com a
// janela escondida não há quadros, e o relógio faz o papel.
function agendarVivo() {
  if (vivo.agendado) return;
  vivo.agendado = setTimeout(descarregarVivo, 250);
  requestAnimationFrame(() => { if (vivo.agendado) descarregarVivo(); });
}
function descarregarVivo() {
  clearTimeout(vivo.agendado); vivo.agendado = 0;
  if (vivo.medir) { vivo.medir = false; aplicarTelemetria({ gpus: vivo.gpus, a: vivo.serie, ram: vivo.ram, tpus: vivo.tpus }, true); }
  const linhas = vivo.fila.slice(-3000); vivo.fila = [];
  if (!linhas.length) return;
  const term = $("term"), perto = noFimTerm();
  if (!vivo.div || !vivo.div.isConnected) {
    vivo.div = document.createElement("div"); vivo.div.className = "vivo";
    term.querySelector(".cursor")?.remove();
    term.appendChild(vivo.div);
  }
  const bloco = document.createDocumentFragment();
  for (const [l, canal] of linhas) bloco.appendChild(linhaTerm(l, canal));
  vivo.div.appendChild(bloco);
  while (vivo.div.childNodes.length > 3000) vivo.div.firstChild.remove();
  rolarTerm(perto); // só rola sozinho se a pessoa não subiu para ler
}
function linhaTerm(l, canal) {
  const s = document.createElement("span");
  if (/^(Traceback|\w*(Error|Exception)\b)|^\s*File ".+", line \d+/.test(l)) s.className = "falha";
  else if (/warn(ing)?\b/i.test(l)) s.className = "aviso";
  else if (canal === "stderr") s.className = "err";
  s.textContent = l + "\n";
  return s;
}

// ---------- dados do Kaggle (anexos) ----------
function listaAnexos() { return $("anexos").value.split(/[,;\n]+/).map((x) => x.trim()).filter(Boolean); }
function infoAnexos() {
  const n = listaAnexos().length;
  $("anexosInfo").textContent = n ? `${n} anexo${n > 1 ? "s" : ""}` : "";
}
$("anexos").addEventListener("input", () => { infoAnexos(); guardarRascunho(); });

function irParaLinha(n) {
  const linhas = ta.value.split("\n");
  if (n < 1 || n > linhas.length) return;
  const ini = linhas.slice(0, n - 1).reduce((s, l) => s + l.length + 1, 0);
  ta.focus();
  ta.setSelectionRange(ini, ini + linhas[n - 1].length);
  const alt = parseFloat(getComputedStyle(ta).lineHeight) || 19;
  ta.scrollTop = Math.max(0, (n - 4) * alt);
}

// ---------- console ----------
function hora() {
  const s = Math.max(0, Math.floor((Date.now() - (estado.inicio || Date.now())) / 1000));
  return String(Math.floor(s / 60)).padStart(2, "0") + ":" + String(s % 60).padStart(2, "0");
}
function termLimpar() { vivo.fila = []; vivo.medir = false; $("term").innerHTML = ""; $("btNovas").hidden = true; }
// segue a saída só se a pessoa estiver no fim; se ela subiu para ler, avisa que chegou coisa nova
function noFimTerm() { const t = $("term"); return t.scrollHeight - t.scrollTop - t.clientHeight < 40; }
function rolarTerm(estavaNoFim) {
  const t = $("term");
  if (estavaNoFim) { t.scrollTop = t.scrollHeight; $("btNovas").hidden = true; } else $("btNovas").hidden = false;
}
function termLinha(fonte, texto, cls = "") {
  descarregarVivo(); // o que já chegou vem antes desta linha
  const term = $("term"), fim = noFimTerm();
  term.querySelector(".cursor")?.remove();
  const d = document.createElement("div");
  d.className = cls;
  d.innerHTML = `<span class="t">${hora()}</span> <span class="tag src-${fonte}">${fonte}</span> ${esc(texto)}`;
  term.appendChild(d);
  if (estado.acompanhando) term.insertAdjacentHTML("beforeend", `<span class="cursor"></span>`);
  rolarTerm(fim || fonte === "kaggolab");
}
function termSaida(txt) {
  const term = $("term"), fim = noFimTerm();
  term.querySelector(".cursor")?.remove();
  const d = document.createElement("div");
  d.className = "saida"; d.textContent = txt.replace(/\n+$/, "");
  term.appendChild(d);
  rolarTerm(fim);
}
function termInicial() {
  termLimpar();
  const q = maqInfo(estado.maquina, estado.provedor);
  $("term").innerHTML = `<div class="t">Kaggolab · console da máquina virtual</div><div class="t">roda no ${estado.provedor === "colab" ? "Google Colab" : "Kaggle"} · máquina escolhida: ${esc(q.nome)} (${esc(q.spec)})</div><div class="t">escreva o código e clique em “Ligar e rodar”.</div>`;
}

// ---------- abrir notebook existente ----------
function marcarLista() {
  for (const li of $("lista").querySelectorAll("li[data-slug]")) li.classList.toggle("ativo", li.dataset.slug === estado.slug);
}
let vezAbrir = 0;
async function abrir(slug) {
  const vez = ++vezAbrir;
  try {
    const n = await api("abrir", { slug });
    if (vez !== vezAbrir) return; // clicou em outro enquanto este carregava
    const m = MAQ[n.maquina] ? n.maquina : (/^tpu/i.test(n.maquina) ? "TpuV5E8" : n.maquina === "Cpu" ? "Cpu" : "NvidiaTeslaT4");
    // um notebook do site abre como cópia: o app envia scripts, e isso trocaria as células dele
    const nome = n.copia ? n.nomeCopia || n.titulo.slice(0, 41).trim() + " Kaggolab" : n.titulo;
    trocarConteudo(() => {
      estado.slug = n.copia ? "" : n.slug;
      escolherProvedor(provDe(n.slug), false);
      $("nome").value = nome; ta.value = modeloAtual(n.codigo || "");
      escolherMaquina(m);
      if (!ehColab(n.slug)) $("internet").checked = n.internet;
      $("anexos").value = (n.anexos || []).join(", "); infoAnexos();
      const e = typeof lerEnvio === "function" && lerEnvio(n.slug);
      if (e && podePlanoB(e.pedido) && e.estado !== "assumido") { $("planoB").checked = e.ativo; $("planoBMin").value = String(e.minutos); }
    }, n.copia ? `“${n.titulo}” ${n.copia}: abri uma cópia, e rodar não mexe no original.` : "");
    localStorage.setItem("maq:" + n.slug, m);
    // o que estava na tela para de escrever nela (quem avisa o fim dele é o vigia)
    if (estado.acompanhando !== n.slug) { clearTimeout(estado.timer); pararRelogio(); estado.acompanhando = ""; desligarVivo(); }
    mostrarExecucao(n.slug, n.titulo, n.endereco, m);
    const s = await api("situacao", { slug: n.slug });
    if (vez !== vezAbrir || estado.execSlug !== n.slug) return;
    mostrarSituacao(n.slug, n.titulo, s, n.ultimaVez);
  } catch (e) { toast(e.message, true); }
}
// o trabalho aberto: acompanha se está em andamento, ou mostra a última execução
function mostrarSituacao(slug, titulo, s, ultimaVez) {
  if (!FINAIS.has(s.status)) { acompanhar(slug, false); return; }
  const e = typeof lerEnvio === "function" && lerEnvio(slug);
  if (e && !ehColab(slug) && !e.visto && Date.now() - e.quando < 60000) { // enviado agora: este fim ainda pode ser o da versão anterior
    termLimpar(); termLinha("kaggolab", "enviado agora há pouco: esperando a situação da nova execução");
    estado.enviadoEm = e.quando; acompanhar(slug, true); return;
  }
  clearTimeout(estado.timer); pararRelogio(); estado.acompanhando = "";
  estadoVM(ESTADO_VM[s.status] || "desligada"); $("tempo").textContent = "—";
  termLimpar(); termLinha("kaggolab", `última execução de “${titulo}”${ultimaVez ? " · " + quando(ultimaVez) : ""}`);
  if (s.falha) termLinha("erro", s.falha);
  if (e) { talvezPlanoB(slug, s.status); encerrarEnvio(slug); }
  carregarSaida(slug, s.status, s.aviso);
}

// ---------- rodar ----------
async function rodarAgora() {
  if ($("btRodar").disabled || document.querySelector("dialog[open]")) return; // já está enviando ou perguntando
  const nome = $("nome").value.trim();
  if (nome.length < 5) { toast("Dê um nome com pelo menos 5 letras.", true); $("nome").focus(); return; }
  if (!ta.value.trim()) { toast("Não há código para rodar.", true); return; }
  const alvo = estado.provedor === "colab" ? (ehColab(estado.slug) ? estado.slug : "colab-" + slugDe(nome)) : (!ehColab(estado.slug) && estado.slug) || slugKaggle(nome);
  if (estado.acompanhando && estado.acompanhando === alvo) {
    toast("Essa máquina já está ligada com esse trabalho. Espere terminar.", true); return;
  }
  if (estado.maquina === "Cpu" && PEDE_GPU.test(ta.value)) {
    const r = await escolha("Este código pede uma GPU",
      "A máquina escolhida é a CPU, que não tem placa de vídeo: comandos como nvidia-smi e .cuda vão falhar. Quer rodar numa GPU?",
      [["nao", "Cancelar"], ["cpu", "Rodar na CPU mesmo"], ["gpu", "Usar a GPU T4", "primario"]]);
    if (r === "gpu") escolherMaquina("NvidiaTeslaT4");
    else if (r !== "cpu") return;
  }
  const bt = $("btRodar"); const POWER_HTML = bt.innerHTML; bt.disabled = true; bt.classList.add("ocupado"); bt.innerHTML = `<span class="giro" aria-hidden="true"></span> Enviando…`;
  // tudo é lido antes de esperar qualquer resposta: a pessoa pode abrir outro trabalho enquanto este vai
  const colab = estado.provedor === "colab", slugPedido = colab === ehColab(estado.slug) ? estado.slug : ""; // o mesmo nome no outro serviço vira outro trabalho
  const pedido = { slug: slugPedido, titulo: nome, codigo: ta.value, maquina: estado.maquina, internet: $("internet").checked, horasMax: +$("limite").value, anexos: colab ? [] : listaAnexos(), provedor: estado.provedor, guardar: !colab && $("guardar").checked };
  const planoB = [$("planoB").checked, +$("planoBMin").value], vez = estado.vezEditor;
  try {
    if (colab && !(estado.colab && estado.colab.logado)) { await carregarColab(); if (!estado.colab?.logado) { abrirColab(); throw new Error("Entre com a sua conta Google para rodar no Colab."); } }
    if (colab) bt.textContent = "Ligando a máquina…";
    const r = await api("rodar", { pedido });
    const mesmo = vez === estado.vezEditor; // se a pessoa abriu outro trabalho durante o envio, o editor é dele
    if (mesmo) {
      estado.slug = r.slug;
      if (r.titulo && r.titulo !== nome && $("nome").value.trim() === nome) $("nome").value = r.titulo; // o envio precisou mudar o nome
      estado.base = pedido.codigo; infoSlug(); guardarRascunho();
    }
    if (pedido.guardar) localStorage.setItem("guardar:" + r.slug, "1"); else localStorage.removeItem("guardar:" + r.slug);
    if (typeof guardarEnvio === "function") guardarEnvio(r.slug, r.versao, { ...pedido, titulo: r.titulo || nome }, ...(mesmo ? [] : planoB));
    estado.enviadoEm = Date.now();
    localStorage.setItem("inicio:" + r.slug, String(estado.enviadoEm));
    localStorage.setItem("maq:" + r.slug, pedido.maquina);
    mostrarExecucao(r.slug, nome, r.endereco, pedido.maquina);
    estado.inicio = estado.enviadoEm;
    termLimpar();
    termLinha("kaggolab", colab
      ? `enviando “${nome}” para o Google Colab · ${maqInfo(pedido.maquina, "colab").nome}`
      : `enviando “${nome}” para ${maqInfo(pedido.maquina, "kaggle").nome} · versão ${r.versao}${pedido.internet ? " · com internet" : ""}`);
    if (r.aviso) { termLinha("erro", r.aviso); toast(r.aviso, true); }
    if (pedido.anexos.length && pedido.maquina !== "Cpu" && planoB[0] && !modeloDoCodigo(pedido.codigo)) termLinha("planob", "com dados do Kaggle anexados, o plano B não leva o trabalho para o Colab: ele espera na fila");
    acompanhar(r.slug, true);
    carregarLista();
  } catch (e) {
    toast(e.message, true);
    if (e.linha && vez === estado.vezEditor) irParaLinha(e.linha);
  }
  finally { bt.disabled = false; bt.classList.remove("ocupado"); bt.innerHTML = POWER_HTML; }
}
$("btRodar").addEventListener("click", rodarAgora);
document.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && e.ctrlKey) { e.preventDefault(); if (!e.repeat) rodarAgora(); }
  if (e.key === "F5") { e.preventDefault(); atualizarTudo(); }
});

// ---------- acompanhar ----------
function mostrarExecucao(slug, titulo, endereco, maquina) {
  estado.execSlug = slug || "";
  estado.endereco = endereco || "";
  const prov = slug ? provDe(slug) : estado.provedor;
  $("btSite").disabled = !endereco || prov === "colab"; $("btApagar").disabled = !slug;
  $("btSite").title = prov === "colab" ? "Trabalhos do Colab rodam direto pelo Kaggolab, sem página no site" : "";
  $("btApagar").title = prov === "colab" ? "Desliga a máquina do Colab ou tira o trabalho do histórico" : "Apaga o notebook do Kaggle";
  $("termTitulo").textContent = slug ? `console · ${slug}` : prov === "colab" ? "console · colab-vm" : "console · kaggle-vm";
  $("arquivos").innerHTML = `<li class="vazio">nenhum ainda</li>`; $("btBaixar").disabled = true;
  montarVM(maquina || estado.maquina, prov);
  estadoVM("desligada");
}
function relogio() {
  const s = Math.max(0, Math.floor((Date.now() - estado.inicio) / 1000));
  const h = Math.floor(s / 3600), m = Math.floor(s / 60) % 60, ss = s % 60;
  $("tempo").textContent = (h ? h + ":" : "") + String(m).padStart(2, "0") + ":" + String(ss).padStart(2, "0");
}
function pararRelogio() { clearInterval(estado.relogio); estado.relogio = null; }

function narrar(st, falha) {
  const q = maqInfo(estado.vmMaq), fonte = estado.vmProv === "colab" ? "colab" : "kaggle";
  if (st === "QUEUED") termLinha(fonte, fonte === "colab" ? `pedindo uma máquina ao Google (${q.nome})` : `na fila · esperando uma ${q.nome} livre`);
  else if (st === "RUNNING") {
    termLinha(fonte, "máquina alocada");
    if (q.tipo === "gpu") for (let i = 0; i < q.placas; i++) termLinha("vm", `ligando GPU ${i} · Tesla T4 ${q.vram} GB … ok`);
    else termLinha("vm", `ligando ${q.nome} … ok`);
    termLinha("vm", "executando script.py · saída ao vivo");
  } else if (st === "COMPLETE") termLinha("vm", "script terminou · coletando saída");
  else if (st === "ERROR") termLinha("erro", "o script terminou com erro" + (falha ? `: ${falha}` : ""));
  else if (st === "CANCEL_REQUESTED") termLinha(fonte, "cancelando" + (fonte === "colab" ? ": a máquina está sendo desligada" : ""));
  else if (st.startsWith("CANCEL")) termLinha("erro", "execução cancelada");
}

function acompanhar(slug, recemEnviado, semEspera = false) {
  clearTimeout(estado.timer); pararRelogio(); desligarVivo();
  estado.acompanhando = slug; estado.vistoAtivo = false; estado.ultimo = "";
  const guardado = localStorage.getItem("inicio:" + slug);
  estado.inicio = +(guardado || Date.now());
  relogio(); estado.relogio = setInterval(relogio, 1000);
  estadoVM("fila");
  if (!recemEnviado) { termLimpar(); termLinha("kaggolab", guardado ? "retomando o acompanhamento" : "acompanhando a partir de agora"); }
  const passo = async () => {
    if (estado.acompanhando !== slug) return;
    let s;
    try { s = await api("situacao", { slug }); }
    catch (e) { estado.timer = setTimeout(passo, 10000); return; }
    if (estado.acompanhando !== slug) return;
    if (s.status === "QUEUED" || s.status === "RUNNING") { estado.vistoAtivo = true; if (typeof marcarVisto === "function") marcarVisto(slug); }
    // logo depois de enviar, o Kaggle ainda pode responder com o resultado da versão anterior
    if (FINAIS.has(s.status) && !estado.vistoAtivo && recemEnviado && !semEspera && Date.now() - estado.enviadoEm < 60000) { estado.timer = setTimeout(passo, 4000); return; }
    if (s.status !== estado.ultimo) { estado.ultimo = s.status; narrar(s.status, s.falha); }
    estadoVM(ESTADO_VM[s.status] || "desligada");
    if (s.fase) $("vmNota").textContent = s.fase[0].toUpperCase() + s.fase.slice(1) + "…";
    if (typeof talvezPlanoB === "function") talvezPlanoB(slug, s.status); // se assumir, passa a acompanhar o trabalho novo
    if (s.status === "RUNNING") ligarVivo(slug);
    if (FINAIS.has(s.status)) {
      desligarVivo();
      pararRelogio(); estado.acompanhando = "";
      $("term").querySelector(".cursor")?.remove();
      if (typeof encerrarEnvio === "function") encerrarEnvio(slug);
      await carregarSaida(slug, s.status, s.aviso);
      carregarConta(); carregarLista();
      avisarFim(s);
      return;
    }
    estado.timer = setTimeout(passo, s.status === "RUNNING" ? 5000 : 8000);
  };
  estado.timer = setTimeout(passo, recemEnviado ? 3000 : 0);
}

// nome: só quando o trabalho não está na tela
function avisarFim(s, nome = "") {
  const ok = s.status === "COMPLETE", quem = nome ? `“${nome}”` : "A execução";
  const txt = ok ? (nome ? `${quem} terminou.` : "Execução concluída.") : s.status === "CANCEL_ACKNOWLEDGED" ? `${quem}: cancelamento concluído.`
    : `${quem} terminou com erro.${nome ? "" : " Veja o console."}`;
  toast(txt + (s.aviso ? " " + s.aviso : ""), !ok || !!s.aviso);
  notificar("Kaggolab", txt + (s.aviso ? " " + s.aviso : ""));
}
function notificar(titulo, body) {
  try { if (document.hidden && Notification.permission === "granted") new Notification(titulo, { body }); } catch { /* ignora */ }
}

// os modelos que a execução baixou vão para o notebook de cache da conta (uma vez por envio, na CPU, sem cota)
async function guardarModelos(slug, s) {
  if (!localStorage.getItem("guardar:" + slug)) return;
  localStorage.removeItem("guardar:" + slug);
  if (!s.cache) return;
  const dizer = (fonte, txt) => { if (estado.execSlug === slug) termLinha(fonte, txt); };
  try {
    const r = await api("guardarCache", { slug });
    if (r.cache) dizer("kaggolab", "guardando os modelos na sua conta (na CPU, sem gastar cota): a próxima execução começa sem baixar");
  } catch (e) { dizer("erro", "não consegui guardar os modelos: " + e.message); }
}

async function carregarSaida(slug, status, aviso = "") {
  try {
    const s = await api("saida", { slug });
    if (estado.execSlug !== slug) return; // a tela já mostra outro trabalho
    descarregarVivo();
    $("term").querySelector(".vivo")?.remove();
    if (s.log && s.log.trim()) termSaida(s.log); else termLinha("vm", "(o script não imprimiu nada)");
    aplicarTelemetria(s.telemetria);
    guardarModelos(slug, s);
    estado.arquivos = s.arquivos || [];
    const ul = $("arquivos");
    if (!estado.arquivos.length) { ul.innerHTML = `<li class="vazio">nenhum (salve em /kaggle/working para aparecer aqui)</li>`; $("btBaixar").disabled = true; }
    else {
      ul.innerHTML = estado.arquivos.map((a, i) => {
        const tipo = tipoMidia(a.nome);
        const ver = tipo ? `<button class="ver" data-ver="${i}">${tipo === "video" ? "assistir" : "ver"}</button>` : "";
        return `<li><span title="${esc(a.nome)}">${esc(a.nome)}</span>${ver}<button data-i="${i}">baixar</button></li>`;
      }).join("");
      const primeiro = estado.arquivos.findIndex((a) => tipoMidia(a.nome) === "video");
      if (primeiro >= 0 && status === "COMPLETE") termLinha("kaggolab", `vídeo pronto: clique em “assistir” ao lado de ${estado.arquivos[primeiro].nome}`);
      $("btBaixar").disabled = false;
    }
    if (aviso) termLinha("erro", aviso);
    if (status) termLinha(status === "COMPLETE" ? "vm" : "erro", `${/pode (continuar|ter ficado) ligada/.test(aviso) ? "terminou" : "desligada"} · ${estado.arquivos.length} arquivo(s) gerado(s)`);
  } catch (e) {
    termLinha("erro", e.message);
  }
}

async function baixar(nomes) {
  const slug = estado.execSlug; if (!slug) return;
  toast("Baixando…");
  try {
    const r = await api("baixar", { slug, nomes });
    toast(`${r.quantos} arquivo(s) salvos em Downloads\\Kaggolab\\${slug}`);
  } catch (e) { toast(e.message, true); }
}
$("arquivos").addEventListener("click", (e) => {
  const v = e.target.closest("button[data-ver]");
  if (v) { assistir(estado.arquivos[+v.dataset.ver].nome); return; }
  const b = e.target.closest("button[data-i]"); if (b) baixar([estado.arquivos[+b.dataset.i].nome]);
});
function tipoMidia(nome) {
  if (/\.(mp4|webm|mov)$/i.test(nome)) return "video";
  if (/\.(png|jpe?g|gif|webp)$/i.test(nome)) return "imagem";
  return "";
}
function assistir(nome) {
  const url = `/midia/${encodeURIComponent(estado.execSlug)}/${nome.split("/").map(encodeURIComponent).join("/")}?k=${encodeURIComponent(chave)}`;
  const caixa = $("midiaCaixa");
  caixa.innerHTML = tipoMidia(nome) === "video"
    ? `<video src="${url}" controls autoplay loop playsinline></video>`
    : `<img src="${url}" alt="${esc(nome)}">`;
  $("midiaNome").textContent = nome;
  $("dlgMidia").showModal();
}
$("dlgMidia").addEventListener("close", () => { $("midiaCaixa").innerHTML = ""; });
$("btBaixar").addEventListener("click", () => baixar([]));
$("btPasta").addEventListener("click", () => api("pasta", { slug: estado.execSlug || "" }).catch((e) => toast(e.message, true)));
$("btSite").addEventListener("click", () => estado.endereco && api("site", { caminho: estado.endereco }).catch((e) => toast(e.message, true)));
$("btCopiarLog").addEventListener("click", async () => { try { await navigator.clipboard.writeText($("term").innerText); toast("Console copiado."); } catch { toast("Não consegui copiar.", true); } });

$("btApagar").addEventListener("click", async () => {
  const slug = estado.execSlug; if (!slug) return;
  const colab = ehColab(slug), rodando = estado.acompanhando === slug;
  const ok = colab
    ? await confirmar(rodando ? "Desligar a máquina do Colab?" : "Tirar do histórico?", rodando
      ? `O trabalho “${slug}” para agora e a máquina do Colab é desligada. O que ainda não foi salvo se perde.`
      : `“${slug}” sai da lista do Kaggolab. Os arquivos já baixados em Downloads\\Kaggolab ficam.`)
    : await confirmar("Apagar do Kaggle?", `O notebook “${slug}” e todas as versões e arquivos gerados serão apagados do Kaggle. Isso não tem volta. Os arquivos já baixados no computador ficam.`);
  if (!ok) return;
  try {
    await api("apagar", { slug });
    if (typeof encerrarEnvio === "function" && !(colab && rodando)) encerrarEnvio(slug);
    if (colab && rodando) { toast("Desligando a máquina do Colab…"); return; } // o acompanhamento mostra o fim
    if (estado.acompanhando === slug) { clearTimeout(estado.timer); pararRelogio(); estado.acompanhando = ""; desligarVivo(); }
    toast(colab ? "Tirado do histórico." : "Apagado do Kaggle.");
    localStorage.removeItem("inicio:" + slug); localStorage.removeItem("maq:" + slug);
    if (estado.slug === slug) {
      // o código fica guardado: apagar o notebook não precisa levar junto o texto
      const apagado = { ...rascunhoAtual(), slug: "" };
      estado.slug = ""; // o rascunho guardado também não pode apontar para o que foi apagado
      novo();
      if (apagado.codigo.trim()) toast(colab ? "Tirado do histórico." : "Apagado do Kaggle.", false, { rotulo: "Recuperar o código", fazer: () => trocarConteudo(() => aplicarRascunho(apagado), "", false) });
    }
    mostrarExecucao("", "", "", estado.maquina); $("tempo").textContent = "00:00"; termInicial();
    carregarLista();
  } catch (e) { toast(e.message, true); }
});

// o "Teste de GPU" antigo (sem checar se há placa) volta do rascunho ou do Kaggle: troca pelo atual,
// que roda também na CPU. Só troca se o começo do código for exatamente o do modelo antigo.
const TESTE_ANTIGO = 'import subprocess, time, torch\n\nprint(subprocess.run(["nvidia-smi"], capture_output=True, text=True).stdout)\n';
function modeloAtual(codigo) {
  if (!codigo.startsWith(TESTE_ANTIGO)) return codigo;
  const novo = MODELOS[0].codigo;
  return novo.slice(0, novo.indexOf("print(\"PyTorch\"")) + codigo.slice(codigo.indexOf("print(\"PyTorch\""));
}

// o código usa a GPU de um jeito que quebra na CPU
const PEDE_GPU = /nvidia-smi|\.cuda\(|device\s*=\s*["']cuda|\.to\(\s*["']cuda|torch\.cuda\.synchronize|\bcupy\b|\bcudf\b/;

// diálogo com botões à escolha; devolve o valor do botão (ou "" se fechar com Esc)
function escolha(titulo, texto, botoes) {
  return new Promise((ok) => {
    const d = $("dlgConfirma"), menu = d.querySelector("menu"), original = menu.innerHTML;
    menu.replaceChildren(...botoes.map(([v, rot, cls]) => { const b = document.createElement("button"); b.value = v; b.textContent = rot; if (cls) b.className = cls; return b; }));
    $("confTitulo").textContent = titulo; $("confTexto").textContent = texto;
    d.returnValue = ""; d.showModal(); menu.lastElementChild.focus();
    d.addEventListener("close", () => { menu.innerHTML = original; ok(d.returnValue); }, { once: true });
  });
}

function confirmar(titulo, texto) {
  return new Promise((ok) => {
    const d = $("dlgConfirma");
    $("confTitulo").textContent = titulo; $("confTexto").textContent = texto;
    d.returnValue = ""; d.showModal();
    d.addEventListener("close", () => ok(d.returnValue === "sim"), { once: true });
  });
}

for (const b of document.querySelectorAll("dialog [data-fechar]")) b.addEventListener("click", () => b.closest("dialog").close("cancelar"));

// ---------- configurações (token) ----------
function abrirConfig() { $("token").value = ""; $("tokenErro").textContent = ""; $("dlgConfig").showModal(); $("token").focus(); }
$("btConfig").addEventListener("click", abrirConfig);
$("btSalvarToken").addEventListener("click", async (e) => {
  e.preventDefault();
  try {
    await api("token", { token: $("token").value });
    $("dlgConfig").close(); toast("Token salvo.");
    atualizarTudo();
  } catch (err) { $("tokenErro").textContent = err.message; }
});

// ---------- conta Google (Colab) ----------
async function carregarColab() {
  try { estado.colab = await api("colab"); } catch (e) { estado.colab = { erro: e.message }; }
  const c = estado.colab, b = $("btColab");
  b.classList.toggle("logado", !!c.logado);
  // só o nome da conta (antes do @) cabe no topo; o e-mail inteiro fica na dica
  const conta = (c.email || "").split("@")[0];
  $("colabTxt").textContent = c.logado ? (conta || "conectado") : c.instalado === false ? "Colab indisponível" : "Entrar no Colab";
  $("btColab").title = c.logado ? `Colab conectado: ${c.email || "conta Google"}` : "Conta Google usada no Colab";
  b.title = c.logado ? "Conta Google usada no Colab: " + (c.email || "") : c.erro || "Entrar com a conta Google para rodar no Colab";
}
function abrirColab() {
  const c = estado.colab || {};
  if (c.logado) { toast("Colab conectado" + (c.email ? " como " + c.email : "") + "."); return; }
  if (c.instalado === false) { toast(c.erro || "O Colab CLI não está instalado neste computador.", true); return; }
  $("colabCodigo").value = ""; $("colabErro").textContent = ""; $("btColabEntrar").disabled = true;
  $("dlgColab").showModal();
}
$("btColab").addEventListener("click", abrirColab);
$("btColabAbrir").addEventListener("click", async (e) => {
  e.preventDefault();
  const b = e.currentTarget; b.disabled = true; $("colabErro").textContent = "";
  try { await api("colabLogin"); $("colabCodigo").focus(); }
  catch (err) { $("colabErro").textContent = err.message; }
  finally { b.disabled = false; }
});
$("colabCodigo").addEventListener("input", () => { $("btColabEntrar").disabled = $("colabCodigo").value.trim().length < 10; });
$("btColabEntrar").addEventListener("click", async (e) => {
  e.preventDefault();
  const b = $("btColabEntrar"); b.disabled = true; b.textContent = "Conferindo…"; $("colabErro").textContent = "";
  try {
    const c = await api("colabCodigo", { token: $("colabCodigo").value.trim() });
    $("dlgColab").close(); await carregarColab();
    toast("Colab conectado" + (c.email ? " como " + c.email : "") + ".");
  } catch (err) { $("colabErro").textContent = err.message; }
  finally { b.textContent = "Entrar"; b.disabled = $("colabCodigo").value.trim().length < 10; }
});

async function atualizarTudo() {
  carregarColab();
  if (await carregarConta()) { infoSlug(); carregarLista(); }
}
$("btAtualizar").addEventListener("click", atualizarTudo);

// ---------- início ----------
restaurarRascunho();
mostrarExecucao("", "", "", estado.maquina);
termInicial();
atualizarTudo().then(() => {
  if (!estado.slug) return;
  api("situacao", { slug: estado.slug }).then((s) => {
    const m = localStorage.getItem("maq:" + estado.slug) || estado.maquina;
    mostrarExecucao(estado.slug, $("nome").value, estado.conta && !ehColab(estado.slug) ? `https://www.kaggle.com/code/${estado.conta.usuario}/${estado.slug}` : "", m);
    mostrarSituacao(estado.slug, $("nome").value, s);
  }).catch(() => { /* ainda não existe no Kaggle */ });
});
try { if (Notification.permission === "default") Notification.requestPermission(); } catch { /* ignora */ }
setInterval(() => { if (!document.hidden) carregarConta(); }, 120000);

// ---------- versão nova no GitHub ----------
api("versao").then((v) => {
  if (!v || !v.nova) return;
  const b = document.createElement("button");
  b.className = "novidade"; b.textContent = "Nova versão " + v.nova;
  b.title = `Abrir a página da versão ${v.nova} no GitHub (esta é a ${v.atual})`;
  b.addEventListener("click", () => api("site", { caminho: v.endereco }).catch((e) => toast(e.message, true)));
  $("btColab").before(b);
}).catch(() => { /* sem internet: ignora */ });

"use strict";
// Plano B: se a GPU/TPU do Kaggle ficar na fila além do tempo escolhido, o trabalho sai da fila e roda
// no Colab (que entrega a máquina na hora) ou, sem login no Colab, na CPU do Kaggle. Modelos de vídeo
// pesados trocam pelo modelo menor (AnimateDiff), levando os mesmos prompts.
// Usa o estado e as funções de app.js (scripts clássicos dividem o mesmo escopo global).

function atualizarPlanoB() {
  const vale = estado.provedor === "kaggle" && estado.maquina !== "Cpu";
  $("campoPlanoB").classList.toggle("desligada", !vale);
  $("planoB").disabled = !vale; $("planoBMin").disabled = !vale;
  $("campoPlanoB").setAttribute("aria-disabled", String(!vale));
}

// guarda o que foi enviado, para refazer em outro lugar se a fila travar (sobrevive a fechar o app)
function guardarEnvio(slug, versao, pedido) {
  const vale = pedido.provedor !== "colab" && pedido.maquina !== "Cpu" && $("planoB").checked;
  const envio = { slug, versao, pedido, modelo: modeloDoCodigo(pedido.codigo), quando: Date.now(), minutos: +$("planoBMin").value, ativo: vale };
  try { localStorage.setItem("envio:" + slug, JSON.stringify(envio)); } catch { /* sem espaço */ }
}
// qual modelo pesado o código usa (pelo modelo do Wan2GP que ele pede), mesmo que o texto tenha sido editado
function modeloDoCodigo(codigo) {
  if (/"model_type":\s*"ltxv_/.test(codigo)) return "modelos/video_ltx.py";
  if (/"model_type":\s*"t2v_/.test(codigo)) return "modelos/video_wan.py";
  return "";
}
function lerEnvio(slug) {
  try { return JSON.parse(localStorage.getItem("envio:" + slug) || "null"); } catch { return null; }
}

// chamado a cada consulta da situação; devolve true se o plano B assumiu
async function talvezPlanoB(slug, status) {
  if (status !== "QUEUED") return false;
  const e = lerEnvio(slug);
  if (!e || !e.ativo || e.feito) return false;
  const espera = Date.now() - e.quando;
  if (espera < e.minutos * 60000) {
    const falta = Math.max(1, Math.ceil((e.minutos * 60000 - espera) / 60000));
    $("vmNota").textContent = `Na fila do Kaggle. Se a máquina não sair, o plano B assume em ${falta} min.`;
    return false;
  }
  e.feito = true; localStorage.setItem("envio:" + slug, JSON.stringify(e));
  return acionarPlanoB(slug, e);
}

// "PROMPTS = [ ... ]" de um modelo, até o "]" sozinho no começo de uma linha
function blocoPrompts(codigo) {
  const ini = codigo.search(/^PROMPTS\s*=\s*\[/m);
  if (ini < 0) return "";
  const fim = codigo.slice(ini).search(/^\]/m);
  return fim < 0 ? "" : codigo.slice(ini, ini + fim + 1);
}

async function acionarPlanoB(slug, e) {
  const min = e.minutos >= 60 ? `${e.minutos / 60} h` : `${e.minutos} min`;
  if (!estado.colab) await carregarColab();
  const colab = !!(estado.colab && estado.colab.logado);
  const menor = (MODELOS.find((m) => m.arquivo === e.modelo) || {}).menor || "";
  // sem Colab, só dá para fugir da fila na CPU, e a CPU só dá conta do modelo menor
  if (!colab && !menor) {
    termLinha("planob", `a fila passou de ${min}. Sem login no Colab, não há para onde levar este código: ele continua esperando no Kaggle.`);
    toast("A fila do Kaggle está demorada. Entre no Colab para o plano B poder assumir.", true);
    return false;
  }
  let codigo = e.pedido.codigo;
  if (menor) {
    try {
      const r = await fetch(menor); if (!r.ok) throw new Error();
      codigo = await r.text();
      const prompts = blocoPrompts(e.pedido.codigo);
      if (prompts && blocoPrompts(codigo)) codigo = codigo.replace(blocoPrompts(codigo), prompts);
    } catch { termLinha("erro", "plano B: não consegui carregar o modelo menor"); return false; }
  }
  const destino = colab
    ? { provedor: "colab", maquina: e.pedido.maquina }
    : { provedor: "kaggle", maquina: "Cpu" };
  const ondeTxt = colab ? `no Colab (${maqInfo(destino.maquina, "colab").nome})` : "na CPU do Kaggle (sem fila)";
  termLinha("planob", `a fila passou de ${min}: levando o trabalho ${ondeTxt}${menor ? " com o modelo menor (AnimateDiff) e os mesmos prompts" : ""}`);

  // tira da fila do Kaggle só o notebook criado agora (versão 1); um notebook com histórico não é apagado
  try {
    const s = await api("situacao", { slug });
    if (s.status !== "QUEUED") { termLinha("planob", "o Kaggle liberou a máquina agora mesmo: o plano B foi cancelado"); return false; }
    if (e.versao === 1) { await api("apagar", { slug }); termLinha("planob", `“${slug}” saiu da fila do Kaggle`); }
    else termLinha("planob", `“${slug}” tem versões anteriores e não foi apagado: a execução continua na fila do Kaggle`);
  } catch (err) { termLinha("erro", "plano B: " + err.message); }

  const titulo = (e.pedido.titulo + " plano b").slice(0, 50);
  try {
    const r = await api("rodar", { pedido: { ...e.pedido, slug: "", titulo, codigo, anexos: destino.provedor === "colab" ? [] : e.pedido.anexos, ...destino } });
    clearTimeout(estado.timer); pararRelogio(); desligarVivo(); estado.acompanhando = "";
    localStorage.removeItem("inicio:" + slug); localStorage.removeItem("maq:" + slug);
    // o editor passa a mostrar o trabalho que está rodando de verdade
    estado.slug = r.slug;
    escolherProvedor(destino.provedor, false);
    $("nome").value = titulo; ta.value = codigo; escolherMaquina(destino.maquina);
    numerar(); infoSlug(); guardarRascunho();
    estado.enviadoEm = Date.now(); estado.inicio = estado.enviadoEm;
    localStorage.setItem("inicio:" + r.slug, String(estado.enviadoEm));
    localStorage.setItem("maq:" + r.slug, destino.maquina);
    guardarEnvio(r.slug, r.versao, { ...e.pedido, titulo, codigo, ...destino });
    mostrarExecucao(r.slug, titulo, r.endereco, destino.maquina);
    termLinha("planob", `plano B enviado como “${titulo}”`);
    toast(`Plano B: a fila do Kaggle passou de ${min}, o trabalho foi ${colab ? "para o Colab" : "para a CPU"}.`);
    try { if (document.hidden && Notification.permission === "granted") new Notification("Kaggolab · plano B", { body: `Fila longa: o trabalho foi ${ondeTxt}.` }); } catch { /* ignora */ }
    acompanhar(r.slug, true);
    carregarLista();
    return true;
  } catch (err) {
    termLinha("erro", "plano B não enviou: " + err.message);
    toast("O plano B falhou: " + err.message, true);
    return false;
  }
}

["planoB", "planoBMin"].forEach((id) => $(id).addEventListener("change", () => guardarRascunho()));
atualizarPlanoB();

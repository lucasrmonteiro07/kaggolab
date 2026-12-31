"use strict";
// Trabalhos enviados: o app acompanha todos, mesmo os que não estão na tela, avisa quando terminam e aplica o
// plano B. Plano B: se a GPU/TPU do Kaggle ficar na fila além do tempo escolhido, o trabalho é levado para o
// Colab (que entrega a máquina na hora) ou, sem login no Colab, para a CPU do Kaggle. O trabalho só sai da fila
// do Kaggle quando a outra máquina já está rodando: se ela falhar, nada se perde. Modelos de vídeo pesados
// trocam pelo modelo menor (AnimateDiff), levando os mesmos prompts.
// Usa o estado e as funções de app.js (scripts clássicos dividem o mesmo escopo global).

const PB = { PASSO: 5000, VIGIA: 30000, NOVA_TENTATIVA: 10 * 60000, TENTATIVAS: 3, SUMICOS: 12, VALIDADE: 7 * 86400000 };

function atualizarPlanoB() {
  const vale = estado.provedor === "kaggle" && estado.maquina !== "Cpu";
  $("campoPlanoB").classList.toggle("desligada", !vale);
  $("planoB").disabled = !vale; $("planoBMin").disabled = !vale;
  $("campoPlanoB").setAttribute("aria-disabled", String(!vale));
}

// ---------- o que foi enviado (fica no navegador até terminar, e sobrevive a fechar o app) ----------
function guardarEnvio(slug, versao, pedido, ativo = $("planoB").checked, minutos = +$("planoBMin").value) {
  gravarEnvio({ v: 2, slug, versao, pedido, modelo: modeloDoCodigo(pedido.codigo), quando: Date.now(), minutos, ativo: ativo && podePlanoB(pedido), estado: "", tentativas: 0 });
}
function podePlanoB(pedido) { return pedido.provedor !== "colab" && pedido.maquina !== "Cpu"; }
function gravarEnvio(e) { try { localStorage.setItem("envio:" + e.slug, JSON.stringify(e)); } catch { /* sem espaço */ } }
// qual modelo pesado o código usa (pelo modelo do Wan2GP que ele pede), mesmo que o texto tenha sido editado
function modeloDoCodigo(codigo) {
  if (/"model_type":\s*"ltxv_/.test(codigo)) return "modelos/video_ltx.py";
  if (/"model_type":\s*"t2v_/.test(codigo)) return "modelos/video_wan.py";
  return "";
}
function lerEnvio(slug) {
  try { return JSON.parse(localStorage.getItem("envio:" + slug) || "null"); } catch { return null; }
}
// muda só alguns campos, e só se o envio ainda for o mesmo (a pessoa pode ter apagado ou enviado de novo)
function mudarEnvio(e, campos) {
  const atual = lerEnvio(e.slug);
  if (!atual || atual.quando !== e.quando) return null;
  const novo = { ...atual, ...campos }; gravarEnvio(novo); return novo;
}
function marcarVisto(slug) { const e = lerEnvio(slug); if (e && (!e.visto || e.sumiu)) mudarEnvio(e, { visto: true, sumiu: 0 }); }
function encerrarEnvio(slug) { localStorage.removeItem("envio:" + slug); }
function enviosAbertos() {
  const l = [];
  for (let i = 0; i < localStorage.length; i++) {
    const k = localStorage.key(i);
    if (k.startsWith("envio:")) l.push(k.slice(6));
  }
  return l;
}
// versões antigas nunca apagavam os envios: fica só o que ainda pode estar em andamento
function limparEnvios() {
  for (const slug of enviosAbertos()) {
    const e = lerEnvio(slug), idade = e ? Date.now() - e.quando : Infinity;
    if (!e || !(idade < PB.VALIDADE) || (e.v !== 2 && (e.feito || idade > 86400000))) encerrarEnvio(slug);
    else if (e.v !== 2) gravarEnvio({ ...e, v: 2, estado: "", tentativas: 0 });
  }
}

// ---------- acompanhar os que não estão na tela ----------
async function vigiar() {
  for (const slug of enviosAbertos()) {
    if (estado.acompanhando === slug) continue; // a tela já cuida deste
    const e = lerEnvio(slug); if (!e) continue;
    let s;
    try { s = await api("situacao", { slug }); } catch (err) {
      // apagado no site ou no histórico; sem internet não conta
      if (/permiss|não encontrado/i.test(err.message)) { if ((e.sumiu || 0) >= 2) encerrarEnvio(slug); else mudarEnvio(e, { sumiu: (e.sumiu || 0) + 1 }); }
      continue;
    }
    const atual = lerEnvio(slug);
    if (estado.acompanhando === slug || !atual || atual.quando !== e.quando) continue;
    if (s.status === "QUEUED" || s.status === "RUNNING") marcarVisto(slug);
    // logo depois de enviar, o Kaggle ainda pode responder com o resultado da versão anterior
    else if (FINAIS.has(s.status) && !atual.visto && Date.now() - e.quando < 60000) continue;
    talvezPlanoB(slug, s.status);
    if (FINAIS.has(s.status)) {
      encerrarEnvio(slug);
      avisarFim(s, e.pedido.titulo);
      carregarLista(); carregarConta();
      if (localStorage.getItem("guardar:" + slug)) { try { guardarModelos(slug, await api("saida", { slug })); } catch { /* fica para quando abrir o trabalho */ } }
    }
  }
}
async function rodaVigia() {
  try { await vigiar(); } catch { /* tenta na próxima volta */ }
  setTimeout(rodaVigia, PB.VIGIA);
}

// ---------- plano B ----------
const levando = new Set(); // slugs com um plano B em andamento agora
function noConsole(slug, fonte, texto) { if (estado.execSlug === slug) termLinha(fonte, texto); }
function minutosTxt(min) { return min >= 60 ? `${min / 60} h` : `${min} min`; }

// chamado a cada consulta da situação, pela tela ou pelo vigia. Não espera: o trabalho continua sendo
// acompanhado no Kaggle enquanto a outra máquina não estiver rodando.
function talvezPlanoB(slug, status) {
  if (levando.has(slug)) return;
  const e = lerEnvio(slug);
  // o app fechou no meio: resolve o destino pendente, mesmo que o plano B tenha sido desligado ou a fila tenha andado
  if (e && e.estado === "tentando") { levar(slug, e, () => esperarDestino(slug, e)); return; }
  if (status !== "QUEUED" || !e || !e.ativo || e.estado === "assumido") return;
  const espera = Date.now() - e.quando;
  if (espera < e.minutos * 60000) {
    const falta = Math.max(1, Math.ceil((e.minutos * 60000 - espera) / 60000));
    if (estado.execSlug === slug) $("vmNota").textContent = `Na fila do Kaggle. Se a máquina não sair, o plano B assume em ${falta} min.`;
    return;
  }
  if ((e.tentativas || 0) >= PB.TENTATIVAS || Date.now() - (e.ultima || 0) < PB.NOVA_TENTATIVA) return;
  levar(slug, e, () => acionarPlanoB(slug, e));
}
async function levar(slug, e, fazer) {
  levando.add(slug);
  try { await fazer(); }
  catch (err) { falhouPlanoB(slug, e, err.message); }
  finally { levando.delete(slug); }
}
function falhouPlanoB(slug, e, motivo) {
  const atual = lerEnvio(slug);
  if (!atual || atual.quando !== e.quando) return;
  if (/app está fechando/.test(motivo)) return void mudarEnvio(e, { estado: "", destino: "", ultima: Date.now() }); // não gasta tentativa
  const n = (atual.tentativas || 0) + 1;
  mudarEnvio(e, { estado: "falhou", tentativas: n, ultima: Date.now(), destino: "" });
  noConsole(slug, "erro", `plano B: ${motivo}. O trabalho continua na fila do Kaggle${n < PB.TENTATIVAS ? "; tento de novo em 10 min" : ""}.`);
  toast(`O plano B não conseguiu assumir “${e.pedido.titulo}”, que continua na fila do Kaggle.`, true);
}
// não dá para levar agora: avisa uma vez e deixa na fila. Se a condição mudar (login no Colab), ele assume.
function naoDaParaLevar(slug, e, chave, motivo) {
  const atual = lerEnvio(slug);
  if (!atual || atual.quando !== e.quando || atual.avisou === chave) return;
  mudarEnvio(e, { avisou: chave });
  noConsole(slug, "planob", `a fila passou de ${minutosTxt(e.minutos)}. ${motivo}`);
  toast(`“${e.pedido.titulo}”: ${motivo}`, true);
}

// a lista "PROMPTS = [ ... ]" de um código, contando os colchetes fora de textos e comentários
function blocoPrompts(codigo) {
  const m = /^PROMPTS\s*=\s*\[/m.exec(codigo);
  if (!m) return "";
  let nivel = 0;
  for (let i = m.index + m[0].length - 1; i < codigo.length; i++) {
    const c = codigo[i];
    if (c === "#") { const f = codigo.indexOf("\n", i); if (f < 0) return ""; i = f; }
    else if (c === '"' || c === "'") {
      const aspas = codigo.startsWith(c.repeat(3), i) ? c.repeat(3) : c;
      let j = i + aspas.length;
      while (j < codigo.length && !codigo.startsWith(aspas, j)) { if (aspas.length === 1 && codigo[j] === "\n") return ""; j += codigo[j] === "\\" ? 2 : 1; }
      if (j >= codigo.length) return "";
      i = j + aspas.length - 1;
    }
    else if (c === "[") nivel++;
    else if (c === "]" && --nivel === 0) return codigo.slice(m.index, i + 1);
  }
  return "";
}
// o código do modelo menor com os prompts do original; "" se não der para levar os prompts
async function codigoMenor(arquivo, original) {
  const r = await fetch(arquivo); if (!r.ok) throw new Error("não consegui carregar o modelo menor");
  const novo = await r.text(), prompts = blocoPrompts(original), lugar = blocoPrompts(novo);
  return prompts && lugar ? novo.replace(lugar, () => prompts) : "";
}

// o nome do trabalho no destino. Nunca pode cair no notebook do original: um apagaria o outro
function tituloPlanoB(titulo, slug) {
  // no Kaggle, um nome que começa com "colab" ainda ganha "Kaggle " na frente, e tudo tem que caber em 50 letras
  const base = titulo.replace(/( plano b( \d+)?)+$/i, "").slice(0, ehColab(slugDe(titulo)) ? 33 : 40).trim();
  let t = base + " plano b";
  for (let i = 2; slugKaggle(t) === slug; i++) t = `${base} plano b ${i}`;
  return t;
}

async function acionarPlanoB(slug, e) {
  if (!estado.colab || (!estado.colab.logado && estado.colab.erro)) await carregarColab();
  const conta = estado.colab || {}, colab = !!conta.logado;
  // o Colab não respondeu: não é o mesmo que estar sem login. Tenta depois, sem gastar uma tentativa
  if (!colab && conta.erro && conta.instalado !== false) {
    mudarEnvio(e, { ultima: Date.now() });
    noConsole(slug, "planob", "não consegui falar com o Colab agora: o trabalho continua na fila do Kaggle e tento de novo em 10 min");
    return;
  }
  const menor = (MODELOS.find((m) => m.arquivo === e.modelo) || {}).menor || "";
  const anexos = e.pedido.anexos || [];
  let codigo = menor ? await codigoMenor(menor, e.pedido.codigo) : "";
  const trocou = !!codigo;
  if (!trocou) {
    // sem Colab, só dá para fugir da fila na CPU, e a CPU só dá conta do modelo menor
    if (!colab) {
      return naoDaParaLevar(slug, e, "sem-colab", menor
        ? "Não achei a lista PROMPTS para levar ao modelo menor, e sem login no Colab não há outra máquina: ele continua na fila do Kaggle."
        : "Sem login no Colab, não há para onde levar este código: ele continua na fila do Kaggle. Entre no Colab para o plano B assumir.");
    }
    if (anexos.length) return naoDaParaLevar(slug, e, "anexos", "O trabalho usa dados do Kaggle, que não existem no Colab: ele continua na fila do Kaggle.");
    codigo = e.pedido.codigo;
  }
  const destino = colab ? { provedor: "colab", maquina: e.pedido.maquina, anexos: [] } : { provedor: "kaggle", maquina: "Cpu", anexos };
  const pedido = { ...e.pedido, slug: "", titulo: tituloPlanoB(e.pedido.titulo, slug), codigo, ...destino };
  const ondeTxt = colab ? `no Colab (${maqInfo(destino.maquina, "colab").nome})` : "na CPU do Kaggle (sem fila)";
  noConsole(slug, "planob", `a fila passou de ${minutosTxt(e.minutos)}: tentando rodar ${ondeTxt}${trocou ? " com o modelo menor (AnimateDiff) e os mesmos prompts" : ""}`);

  const s = await api("situacao", { slug });
  const ainda = mudarEnvio(e, {});
  if (s.status !== "QUEUED" || !ainda || !ainda.ativo) return; // saiu da fila, foi apagado ou o plano B foi desligado agora mesmo
  const r = await api("rodar", { pedido });
  if (r.aviso) { noConsole(slug, "planob", r.aviso); toast(r.aviso, true); }
  try {
    localStorage.setItem("inicio:" + r.slug, String(Date.now()));
    localStorage.setItem("maq:" + r.slug, destino.maquina);
    if (!colab && pedido.guardar) localStorage.setItem("guardar:" + r.slug, "1"); else localStorage.removeItem("guardar:" + r.slug);
  } catch { /* sem espaço: o trabalho já foi enviado e segue */ }
  if (r.slug === slug) { // não deveria acontecer: o envio caiu no próprio original, então não há o que apagar
    guardarEnvio(slug, r.versao, pedido, false);
    noConsole(slug, "planob", "a nova versão ficou no mesmo notebook e roda na CPU do Kaggle");
    return;
  }
  const novo = { estado: "tentando", destino: r.slug, destVersao: r.versao, destEndereco: r.endereco || "", destPedido: pedido, destQuando: Date.now() };
  const atual = mudarEnvio(e, novo);
  if (!atual) { await desistirDoDestino(slug, { ...e, ...novo }); return; }
  carregarLista();
  return esperarDestino(slug, atual);
}

// cancela o que foi enviado à outra máquina. No Kaggle, apagar leva o notebook inteiro: só o que foi criado agora
// (versão 1) sai; um que já tinha resultados fica, e o vigia avisa quando ele terminar
async function desistirDoDestino(slug, e) {
  const colab = ehColab(e.destino);
  if (colab || (e.destVersao === 1 && e.destino !== slug)) {
    try { await api("apagar", { slug: e.destino }); return; } catch { if (colab) return; /* já terminou */ }
  }
  guardarEnvio(e.destino, e.destVersao, e.destPedido, false);
  noConsole(slug, "planob", `a cópia “${e.destino}” não foi apagada e segue na CPU do Kaggle, sem gastar cota`);
}

// o notebook foi apagado pelo site: para de acompanhar, e quem estava esperando a outra máquina cancela a cópia
function originalSumiu(slug, e) {
  if (!mudarEnvio(e, {})) return; // já é outro envio
  encerrarEnvio(slug);
  if (estado.acompanhando === slug) { clearTimeout(estado.timer); pararRelogio(); desligarVivo(); estado.acompanhando = ""; estadoVM("desligada"); }
  const aviso = `“${e.pedido.titulo}” não existe mais no Kaggle: o plano B foi cancelado.`;
  noConsole(slug, "planob", aviso); toast(aviso, true);
  carregarLista();
}

const APP_FECHADO = "o app foi fechado durante a execução"; // a falha que o Go grava ao fechar com o Colab rodando
const pausa = (ms) => new Promise((ok) => setTimeout(ok, ms));
// espera a outra máquina: a do Colab começar de verdade, ou a CPU do Kaggle aceitar o trabalho. Enquanto isso ele
// segue na fila do Kaggle: quem começar primeiro fica, e o outro é cancelado.
async function esperarDestino(slug, e) {
  const colab = ehColab(e.destino), onde = colab ? "do Colab" : "da CPU do Kaggle";
  const situacao = async (x, sumiu) => { try { return await api("situacao", { slug: x }); } catch (err) { return { status: sumiu.test(err.message) ? "SUMIU" : "?" }; } };
  let sumicos = 0;
  for (;;) {
    const c = await situacao(e.destino, colab ? /não encontrado/i : /permiss|não encontrado/i);
    // logo depois de enviar, o Kaggle ainda pode responder com o resultado da versão anterior
    if (!colab && ["ERROR", "SUMIU", "CANCEL_ACKNOWLEDGED", "NEW_SCRIPT"].includes(c.status) && Date.now() - e.destQuando < 60000) c.status = "?";
    const k = await situacao(slug, /permiss|não encontrado/i); // por último: é o que decide se dá para tirar da fila
    // o Kaggle responde "sem permissão" para o que foi apagado, mas também em falhas passageiras: só vale se insistir
    sumicos = k.status === "SUMIU" ? sumicos + 1 : 0;
    if (sumicos >= PB.SUMICOS) originalSumiu(slug, e); else if (sumicos) k.status = "?";
    const atual = lerEnvio(slug), desistir = async () => { if (!FINAIS.has(c.status)) await desistirDoDestino(slug, e); };
    if (!atual || atual.quando !== e.quando) { await desistir(); return; } // apagado ou enviado de novo
    if (!atual.ativo) { // a pessoa desligou o plano B enquanto a máquina era pedida
      mudarEnvio(e, { estado: "", destino: "" });
      noConsole(slug, "planob", "plano B desligado: o trabalho continua na fila do Kaggle");
      await desistir();
      return;
    }
    if (c.status === "CANCEL_REQUESTED") { await pausa(PB.PASSO); continue; } // ainda não dá para saber quem cancelou
    if (c.status === "CANCEL_ACKNOWLEDGED") {
      if (c.falha === APP_FECHADO) { // não foi escolha da pessoa: tenta de novo mais tarde, sem gastar uma tentativa
        mudarEnvio(e, { estado: "", destino: "", ultima: Date.now() });
        noConsole(slug, "planob", "o app foi fechado antes de o Colab assumir: tento de novo em 10 min");
        return;
      }
      mudarEnvio(e, { estado: "falhou", tentativas: PB.TENTATIVAS, destino: "" }); // a pessoa mandou parar: não insiste
      noConsole(slug, "planob", `o trabalho ${onde} foi cancelado: este continua na fila do Kaggle`);
      return;
    }
    if (["ERROR", "SUMIU"].includes(c.status)) throw new Error(c.falha || `a máquina ${onde} não rodou o trabalho`);
    if (k.status !== "QUEUED" && k.status !== "?") {
      mudarEnvio(e, { estado: "falhou", tentativas: PB.TENTATIVAS, destino: "" });
      noConsole(slug, "planob", `o Kaggle liberou a máquina: o trabalho fica nele${colab ? " e o do Colab foi cancelado" : ""}`);
      await desistir();
      return;
    }
    const pegou = c.status === "RUNNING" || c.status === "COMPLETE" || (!colab && c.status === "QUEUED"); // a CPU não tem fila
    if (pegou && k.status === "QUEUED") return assumir(slug, e);
    await pausa(PB.PASSO);
  }
}

// a outra máquina já está com o trabalho: tira da fila do Kaggle e passa a acompanhar o novo
async function assumir(slug, e) {
  const p = e.destPedido, novo = e.destino, naTela = estado.execSlug === slug;
  guardarEnvio(novo, e.destVersao, p, false);
  mudarEnvio(e, { estado: "assumido", ativo: false });
  let saiu = false;
  // só o notebook criado agora (versão 1) é apagado; um com histórico continua na fila
  if (e.versao === 1) {
    try { await api("apagar", { slug }); saiu = true; encerrarEnvio(slug); noConsole(slug, "planob", `“${slug}” saiu da fila do Kaggle`); }
    catch (err) { noConsole(slug, "erro", `não consegui tirar “${slug}” da fila do Kaggle: ${err.message}`); }
  } else noConsole(slug, "planob", `“${slug}” tem versões anteriores e não foi apagado: a execução continua na fila do Kaggle`);

  const onde = p.provedor === "colab" ? "no Colab" : "na CPU do Kaggle";
  let acao = null;
  if (estado.slug === slug) {
    if (ta.value === e.pedido.codigo && $("nome").value.trim() === e.pedido.titulo) {
      const original = rascunhoAtual();
      if (saiu) original.slug = "";
      // o editor passa a mostrar o trabalho que está rodando de verdade
      estado.vezEditor++;
      estado.slug = novo; escolherProvedor(p.provedor, false);
      $("nome").value = p.titulo; ta.value = p.codigo; escolherMaquina(p.maquina);
      if (p.codigo !== e.pedido.codigo) {
        try { localStorage.setItem("rascunhoAnterior", JSON.stringify(original)); } catch { /* sem espaço: resta o botão do aviso */ }
        acao = { rotulo: "Voltar ao código original", fazer: () => trocarConteudo(() => aplicarRascunho(original), "", false) };
      }
      estado.base = ta.value;
    } else if (saiu) estado.slug = ""; // a pessoa está editando: o texto dela não muda
    numerar(); infoSlug(); marcarLista(); guardarRascunho();
  }
  if (naTela && estado.execSlug === slug) {
    clearTimeout(estado.timer); pararRelogio(); desligarVivo(); estado.acompanhando = "";
    mostrarExecucao(novo, p.titulo, e.destEndereco, p.maquina);
    termLinha("planob", `o trabalho agora roda ${onde}, como “${p.titulo}”`);
    // no Colab a máquina já está rodando. A CPU do Kaggle ainda pode responder com o fim da versão anterior
    estado.enviadoEm = e.destQuando;
    acompanhar(novo, true, p.provedor === "colab");
  }
  localStorage.removeItem("inicio:" + slug);
  if (saiu) { localStorage.removeItem("maq:" + slug); localStorage.removeItem("guardar:" + slug); }
  const aviso = `Plano B: a fila do Kaggle passou de ${minutosTxt(e.minutos)} e “${e.pedido.titulo}” agora roda ${onde}.`;
  toast(aviso, false, acao);
  notificar("Kaggolab · plano B", aviso);
  carregarLista();
}

// mudar o plano B com o trabalho já na fila vale para ele também
for (const id of ["planoB", "planoBMin"]) $(id).addEventListener("change", () => {
  guardarRascunho();
  const e = estado.slug && lerEnvio(estado.slug);
  if (!e || !podePlanoB(e.pedido) || e.estado === "assumido") return;
  mudarEnvio(e, { ativo: $("planoB").checked, minutos: +$("planoBMin").value });
  if (!$("planoB").checked && estado.execSlug === e.slug && estado.ultimo === "QUEUED") $("vmNota").textContent = "Na fila do Kaggle. O plano B está desligado para este trabalho.";
});
atualizarPlanoB();
limparEnvios();
setTimeout(rodaVigia, 8000);

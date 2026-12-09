"use strict";
// Kaggolab: comportamentos de interface que valem para a tela toda (teclado nos seletores, console,
// conexão com assistentes MCP). Carregado depois do app.js e usa as funções dele.

// ---------- seletores segmentados: um único ponto de Tab, setas trocam a opção ----------
function prepararSegmentado(grupo, escolher) {
  const marcar = () => {
    const bs = [...grupo.querySelectorAll("button[role=radio]")];
    const atual = bs.find((b) => b.getAttribute("aria-checked") === "true") || bs[0];
    bs.forEach((b) => b.tabIndex = b === atual ? 0 : -1);
  };
  new MutationObserver(marcar).observe(grupo, { subtree: true, attributes: true, attributeFilter: ["aria-checked", "disabled"] });
  marcar();
  grupo.addEventListener("keydown", (e) => {
    const passo = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (!passo) return;
    e.preventDefault();
    const bs = [...grupo.querySelectorAll("button[role=radio]:not(:disabled)")];
    const i = bs.indexOf(document.activeElement);
    const prox = bs[(i + passo + bs.length) % bs.length];
    escolher(prox.dataset.v); prox.focus();
  });
}
prepararSegmentado($("provedor"), (v) => escolherProvedor(v));
prepararSegmentado($("maquina"), (v) => escolherMaquina(v));

// ---------- console ----------
$("term").addEventListener("scroll", () => { if (noFimTerm()) $("btNovas").hidden = true; }, { passive: true });
$("btNovas").addEventListener("click", () => { const t = $("term"); t.scrollTo({ top: t.scrollHeight, behavior: MOVIMENTO_REDUZIDO.matches ? "auto" : "smooth" }); $("btNovas").hidden = true; });
$("btLimparLog").addEventListener("click", () => { termLimpar(); termLinha("kaggolab", "tela limpa · a saída completa continua no trabalho (abra-o de novo na lista para ver)"); });

// ---------- assistentes (MCP) ----------
const ESTADO_MCP = {
  conectado: ["Conectado", "ok"],
  outro: ["Aponta para outro Kaggolab", "aviso"],
  desconectado: ["Não conectado", ""],
  ausente: ["Não instalado", "mudo"],
};
let infoMcp = null;
function pintarMcp(info) {
  infoMcp = info;
  $("mcpComando").textContent = info.comando;
  $("mcpJson").textContent = info.json;
  $("mcpAlvos").innerHTML = info.alvos.map((a) => {
    const [txt, cls] = ESTADO_MCP[a.estado] || [a.estado, ""];
    const acao = a.estado === "ausente" ? "" : a.estado === "conectado"
      ? `<button type="button" class="pequeno" data-alvo="${a.id}" title="Gravar de novo">Refazer</button>`
      : `<button type="button" class="pequeno primario" data-alvo="${a.id}">${a.estado === "outro" ? "Atualizar" : "Conectar"}</button>`;
    const detalhe = a.estado === "ausente" ? "" : a.estado === "outro" ? `registrado: ${esc(a.caminho)}` : a.arquivo ? esc(a.arquivo) : a.id === "code" ? "escopo do usuário (todas as pastas)" : "";
    return `<li><span class="alvo-st ${cls}" aria-hidden="true"></span><div class="alvo-txt"><b>${esc(a.nome)}</b><small title="${detalhe}">${txt}${detalhe ? " · " + detalhe : ""}</small></div>${acao}</li>`;
  }).join("");
  const algum = info.alvos.some((a) => a.estado === "conectado");
  $("btMcp").classList.toggle("ligado", algum);
  $("btMcp").title = algum ? "Assistentes conectados ao Kaggolab (MCP)" : "Usar o Kaggolab pelo Claude, Cursor e outros assistentes";
}
async function carregarMcp() {
  try { pintarMcp(await api("mcp")); } catch (e) { $("mcpAlvos").innerHTML = `<li class="carregando">${esc(e.message)}</li>`; }
}
$("btMcp").addEventListener("click", () => { $("dlgMcp").showModal(); carregarMcp(); });
$("mcpAlvos").addEventListener("click", async (e) => {
  const b = e.target.closest("button[data-alvo]"); if (!b) return;
  const alvo = infoMcp?.alvos.find((a) => a.id === b.dataset.alvo);
  b.disabled = true; b.classList.add("ocupado"); b.innerHTML = `<span class="giro" aria-hidden="true"></span> Conectando`;
  try {
    pintarMcp(await api("mcpConectar", { alvo: b.dataset.alvo }));
    toast(alvo?.reiniciar ? `Kaggolab conectado ao ${alvo.nome}. Feche e abra o ${alvo.nome} para ele carregar.` : `Kaggolab conectado ao ${alvo?.nome || "assistente"}.`);
  } catch (err) {
    toast(err.message, true); carregarMcp();
  }
});
$("dlgMcp").addEventListener("click", async (e) => {
  const b = e.target.closest("[data-copiar]"); if (!b) return;
  try { await navigator.clipboard.writeText($(b.dataset.copiar).textContent); b.textContent = "copiado"; setTimeout(() => (b.textContent = "copiar"), 1500); }
  catch { toast("Não consegui copiar.", true); }
});
// mostra no topo, já ao abrir, se algum assistente está conectado
api("mcp").then(pintarMcp).catch(() => { /* ignora */ });

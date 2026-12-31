// Testes da interface sem navegador: roda o planob.js de verdade com a API, a tela e o relógio simulados.
// Rodar: node --test testes/   (o "go test" também chama)
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import vm from "node:vm";

const web = new URL("../web/", import.meta.url);
const ler = (n) => fs.readFileSync(new URL(n, web), "utf8");
const doApp = (de, ate) => { const a = ler("app.js"), i = a.indexOf(de); return a.slice(i, a.indexOf(ate, i)); };

function montar({ kaggle, colab, logado = true, naTela = true, menor = "" }) {
  const loja = new Map(), chamadas = [], toasts = [], linhas = [], acompanhados = [];
  const el = () => ({ checked: true, value: "15", textContent: "", disabled: false, classList: { toggle() {}, add() {}, remove() {} }, setAttribute() {}, addEventListener(t, f) { this["on" + t] = f; } });
  const els = {}; const $ = (id) => (els[id] ??= el());
  $("nome").value = "meu treino";
  const seq = (l) => { let i = 0; return () => l[Math.min(i++, l.length - 1)]; };
  const k = seq(kaggle), c = seq(colab || [{ status: "RUNNING" }]);
  const g = {
    console, Date, Math, JSON, Set, Map, Promise, Infinity, URL, encodeURIComponent, $,
    // o relógio anda sozinho: as pausas do código passam na hora
    setTimeout: (f, ms) => (ms === 8000 || ms === 30000 ? 0 : setImmediate(f)), clearTimeout() {},
    localStorage: { getItem: (x) => loja.get(x) ?? null, setItem: (x, v) => loja.set(x, String(v)), removeItem: (x) => loja.delete(x), key: (i) => [...loja.keys()][i], get length() { return loja.size; } },
    estado: { slug: "meu-treino", execSlug: naTela ? "meu-treino" : "outro", acompanhando: naTela ? "meu-treino" : "", provedor: "kaggle", maquina: "NvidiaTeslaT4", colab: { logado }, base: "" },
    ta: { value: "print(1)" },
    MODELOS: [{ arquivo: "modelos/video_ltx.py", menor: "modelos/video_cpu.py" }],
    FINAIS: new Set(["COMPLETE", "ERROR", "CANCEL_ACKNOWLEDGED", "NEW_SCRIPT"]),
    fetch: async (a) => ({ ok: true, text: async () => menor || ler(a) }),
    api: async (acao, d = {}) => {
      chamadas.push(acao + ":" + (d.slug || d.pedido?.provedor || ""));
      if (acao === "situacao") { const s = d.slug.startsWith("colab-") ? c() : k(); if (s instanceof Error) throw s; return s; }
      if (acao === "rodar") { g.pedido = d.pedido; if (g.rodou) return g.rodou; return { slug: d.pedido.provedor === "colab" ? "colab-x" : "cpu-x", versao: 1, endereco: "e" }; }
      return {};
    },
    termLinha: (f, t) => linhas.push(t), toast: (t, r, a) => toasts.push({ t, a }), notificar() {},
    avisarFim: (s, n) => toasts.push({ t: `fim ${s.status} ${n}` }),
    maqInfo: () => ({ nome: "GPU" }), acompanhar: (s) => { acompanhados.push(s); g.estado.acompanhando = s; }, mostrarExecucao: (s) => { g.estado.execSlug = s; },
    rascunhoAtual: () => ({ codigo: g.ta.value }), trocarConteudo: (f) => f(), aplicarRascunho: (r) => { g.ta.value = r.codigo; },
    escolherProvedor: (p) => { g.estado.provedor = p; }, escolherMaquina() {}, guardarModelos() {},
  };
  for (const n of ["guardarRascunho", "carregarLista", "carregarConta", "carregarColab", "pararRelogio", "desligarVivo", "estadoVM", "numerar", "infoSlug", "marcarLista"]) g[n] = () => {};
  vm.createContext(g);
  vm.runInContext(doApp("const ehColab", "const provDe") + doApp("function slugDe", "function infoSlug"), g);
  vm.runInContext(ler("planob.js"), g);
  const enviar = (pedido = {}, extra = {}) => {
    g.guardarEnvio("meu-treino", 1, { titulo: "meu treino", codigo: "print(1)", maquina: "NvidiaTeslaT4", provedor: "kaggle", anexos: [], ...pedido });
    const e = g.lerEnvio("meu-treino");
    loja.set("envio:meu-treino", JSON.stringify({ ...e, quando: Date.now() - 20 * 60000, visto: true, ...extra }));
  };
  const parar = async () => { for (let i = 0; i < 300; i++) await new Promise(setImmediate); };
  return { g, els, loja, chamadas, toasts, linhas, acompanhados, enviar, parar, envio: () => g.lerEnvio("meu-treino") };
}
const FILA = { status: "QUEUED" }, RODA = { status: "RUNNING" };

test("só apaga do Kaggle depois que o Colab está rodando", async () => {
  const t = montar({ kaggle: [FILA], colab: [FILA, FILA, RODA] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  const ap = t.chamadas.indexOf("apagar:meu-treino");
  assert.ok(ap > t.chamadas.lastIndexOf("situacao:colab-x"));
  assert.equal(t.chamadas.filter((c) => c === "situacao:colab-x").length, 3);
  assert.deepEqual(t.acompanhados, ["colab-x"]);
  assert.equal(t.envio(), null);
  assert.ok(t.g.lerEnvio("colab-x"));
  assert.equal(t.g.estado.slug, "colab-x");
});
test("Colab falhou: o trabalho fica na fila do Kaggle e tenta de novo depois, até 3 vezes", async () => {
  const t = montar({ kaggle: [FILA], colab: [FILA, { status: "ERROR", falha: "sem máquina" }] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(!t.chamadas.includes("apagar:meu-treino"));
  assert.equal(t.envio().estado, "falhou");
  const n = t.chamadas.length;
  t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.equal(t.chamadas.length, n, "tentou de novo sem esperar");
  for (let i = 0; i < 5; i++) { t.loja.set("envio:meu-treino", JSON.stringify({ ...t.envio(), ultima: 0 })); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar(); }
  assert.equal(t.chamadas.filter((c) => c === "rodar:colab").length, 3);
});
test("o envio ao Colab dá erro: nada é apagado", async () => {
  const t = montar({ kaggle: [FILA] }); const api = t.g.api;
  t.g.api = async (a, d) => { if (a === "rodar") throw new Error("sem internet"); return api(a, d); };
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(!t.chamadas.some((c) => c.startsWith("apagar")));
  assert.equal(t.envio().estado, "falhou");
});
test("Kaggle liberou antes: o do Colab é cancelado", async () => {
  const t = montar({ kaggle: [FILA, FILA, RODA], colab: [FILA] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(t.chamadas.includes("apagar:colab-x") && !t.chamadas.includes("apagar:meu-treino"));
});
test("sem resposta do Kaggle, não apaga até confirmar que ainda está na fila", async () => {
  const t = montar({ kaggle: [FILA, new Error("rede"), new Error("rede"), RODA], colab: [RODA] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(!t.chamadas.includes("apagar:meu-treino") && t.chamadas.includes("apagar:colab-x"));
});
test("a pessoa apagou o trabalho enquanto o Colab era pedido", async () => {
  const t = montar({ kaggle: [FILA], colab: [FILA] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED");
  for (let i = 0; i < 20; i++) await new Promise(setImmediate);
  t.g.encerrarEnvio("meu-treino"); await t.parar();
  assert.ok(t.chamadas.includes("apagar:colab-x") && !t.chamadas.includes("apagar:meu-treino"));
});
test("com dados do Kaggle anexados não vai para o Colab, e avisa uma vez", async () => {
  const t = montar({ kaggle: [FILA] });
  t.enviar({ anexos: ["fulano/dados"] });
  for (let i = 0; i < 3; i++) { t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar(); }
  assert.ok(!t.chamadas.some((c) => c.startsWith("rodar") || c.startsWith("apagar")));
  assert.equal(t.toasts.length, 1);
});
test("sem login no Colab fica na fila; depois do login, assume", async () => {
  const t = montar({ kaggle: [FILA], logado: false });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.equal(t.toasts.length, 1); assert.ok(!t.chamadas.some((c) => c.startsWith("rodar")));
  t.g.estado.colab.logado = true; t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(t.chamadas.includes("apagar:meu-treino"));
});
test("não mexe no texto que a pessoa está editando", async () => {
  const t = montar({ kaggle: [FILA] });
  t.enviar(); t.g.ta.value = "print(2)  # editando"; t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.equal(t.g.ta.value, "print(2)  # editando"); assert.equal(t.g.estado.slug, "");
});
test("fora da tela: o vigia aplica o plano B e não troca a tela", async () => {
  const t = montar({ kaggle: [FILA], naTela: false });
  t.enviar(); t.g.estado.slug = "outro"; await t.g.vigiar(); await t.parar();
  assert.ok(t.chamadas.includes("apagar:meu-treino"));
  assert.equal(t.g.estado.execSlug, "outro"); assert.deepEqual(t.acompanhados, []); assert.equal(t.linhas.length, 0);
});
test("fora da tela: avisa quando termina, uma vez", async () => {
  const t = montar({ kaggle: [{ status: "COMPLETE" }], naTela: false });
  t.enviar(); await t.g.vigiar(); await t.g.vigiar();
  assert.deepEqual(t.toasts.map((x) => x.t), ["fim COMPLETE meu treino"]); assert.equal(t.envio(), null);
});
test("o vigia não repete o que a tela já acompanha, nem dispara dois planos B", async () => {
  const t = montar({ kaggle: [FILA], colab: [FILA, FILA, FILA, RODA] });
  t.enviar(); await t.g.vigiar(); assert.equal(t.chamadas.length, 0);
  t.g.talvezPlanoB("meu-treino", "QUEUED"); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.equal(t.chamadas.filter((c) => c === "rodar:colab").length, 1);
});
test("mudar o plano B com o trabalho na fila vale para ele", () => {
  const t = montar({ kaggle: [FILA] }); t.enviar();
  t.els.planoB.checked = false; t.els.planoBMin.value = "60"; t.els.planoB.onchange();
  assert.equal(t.envio().ativo, false); assert.equal(t.envio().minutos, 60);
});
test("notebook com versões anteriores nunca é apagado", async () => {
  const t = montar({ kaggle: [FILA] }); t.enviar({}, { versao: 4 });
  t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(!t.chamadas.includes("apagar:meu-treino")); assert.equal(t.envio().estado, "assumido");
});
test("CPU do Kaggle: envia primeiro, apaga depois, e guarda os modelos", async () => {
  const t = montar({ kaggle: [FILA], logado: false });
  t.enviar({ codigo: ler("modelos/video_ltx.py"), guardar: true }); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.ok(t.chamadas.indexOf("rodar:kaggle") >= 0 && t.chamadas.indexOf("rodar:kaggle") < t.chamadas.indexOf("apagar:meu-treino"));
  assert.equal(t.loja.get("guardar:cpu-x"), "1");
  assert.equal(t.g.blocoPrompts(t.g.pedido.codigo), t.g.blocoPrompts(ler("modelos/video_ltx.py")));
});
test("prompts: colchetes, comentários e textos não confundem", () => {
  const { g } = montar({ kaggle: [FILA] });
  for (const p of ['PROMPTS = ["a ] b", \'c\']', 'PROMPTS = [\n  "x",  # ] aqui\n  """dois\n ]\n""",\n]', "PROMPTS=[['a'], ['b\\'] ']]"]) assert.equal(g.blocoPrompts("x = 1\n" + p + "\nfim = [1]\n"), p);
  assert.equal(g.blocoPrompts("PROMPTS = carregar()"), ""); assert.equal(g.blocoPrompts('PROMPTS = ["a'), "");
});
test("sem a lista PROMPTS, leva o código original ao Colab em vez de trocar calado", async () => {
  const t = montar({ kaggle: [FILA] }); const cod = 'x = {"model_type": "ltxv_distilled"}';
  t.enviar({ codigo: cod }); t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar();
  assert.equal(t.g.pedido.codigo, cod); assert.ok(!t.linhas.join().includes("mesmos prompts"));
});
test("envios de versões antigas não viram avisos atrasados", () => {
  const t = montar({ kaggle: [FILA] });
  t.loja.set("envio:velho", JSON.stringify({ slug: "velho", quando: Date.now() - 9e8, pedido: {} }));
  t.loja.set("envio:feito", JSON.stringify({ slug: "feito", quando: Date.now(), feito: true, pedido: {} }));
  t.g.limparEnvios(); assert.deepEqual([...t.g.enviosAbertos()], []);
});

// ---------- plano B: o destino ----------
const VIDEO = 'x = {"model_type": "ltxv_distilled"}\nPROMPTS = ["a"]\n';
const ligar = async (t) => { t.g.talvezPlanoB("meu-treino", "QUEUED"); await t.parar(); };
// a cópia na CPU tem respostas próprias (as do montar() são do original e do Colab)
const comCPU = (t, cpu) => { const api = t.g.api; let i = 0; t.g.api = async (a, d) => { if (a !== "situacao" || d.slug !== "cpu-x") return api(a, d); t.chamadas.push("situacao:cpu-x"); const s = cpu[Math.min(i++, cpu.length - 1)]; if (s instanceof Error) throw s; return s; }; };

test("19: desistir da CPU não apaga um “plano b” que já tinha versões, e avisa quando ele termina", async () => {
  const t = montar({ kaggle: [FILA, RODA], logado: false });
  t.g.rodou = { slug: "cpu-x", versao: 4, endereco: "e" }; comCPU(t, [RODA]);
  t.enviar({ codigo: VIDEO }); await ligar(t);
  assert.ok(!t.chamadas.some((c) => c.startsWith("apagar")), t.chamadas.join());
  assert.ok(t.g.lerEnvio("cpu-x"), "a cópia ficou sem ninguém acompanhando");
});
test("19: a cópia criada agora (versão 1) é apagada quando o Kaggle libera antes", async () => {
  const t = montar({ kaggle: [FILA, RODA], logado: false }); comCPU(t, [RODA]);
  t.enviar({ codigo: VIDEO }); await ligar(t);
  assert.ok(t.chamadas.includes("apagar:cpu-x") && !t.chamadas.includes("apagar:meu-treino"));
});
test("20: o título do plano B nunca cai no notebook do original", async () => {
  const { g } = montar({ kaggle: [FILA] });
  for (const n of ["meu treino", "a".repeat(41) + "b plano b", "a".repeat(40) + " plano b", "x plano b", "x plano b 2", "colab " + "z".repeat(44), "Colab " + "y".repeat(27) + " plano b"]) {
    const s = g.slugKaggle(n), novo = g.tituloPlanoB(n, s);
    assert.ok(novo.length <= 50 && g.slugKaggle(novo) !== s, `${n} -> ${novo}`);
  }
  assert.equal(g.tituloPlanoB("meu treino", "meu-treino"), "meu treino plano b");
});
test("20: se o envio cair no próprio original, nada é apagado", async () => {
  for (const depois of [RODA, FILA]) {
    const t = montar({ kaggle: [FILA, depois], logado: false });
    t.g.rodou = { slug: "meu-treino", versao: 2, endereco: "e" };
    t.enviar({ codigo: VIDEO }); await ligar(t);
    assert.ok(!t.chamadas.some((c) => c.startsWith("apagar")), t.chamadas.join()); assert.ok(t.envio());
  }
});
test("21: a rede pisca depois de enviar à CPU: não perde a cópia nem conta como falha", async () => {
  const t = montar({ kaggle: [FILA, new Error("rede"), FILA], logado: false }); comCPU(t, [new Error("rede"), RODA]);
  t.enviar({ codigo: VIDEO }); await ligar(t);
  assert.equal(t.chamadas.filter((c) => c.startsWith("rodar")).length, 1);
  assert.ok(t.chamadas.includes("apagar:meu-treino")); assert.ok(t.g.lerEnvio("cpu-x"));
});
test("21: o app fecha depois de enviar à CPU: ao reabrir retoma, sem enviar de novo", async () => {
  for (const [status, apagado] of [["QUEUED", "meu-treino"], ["RUNNING", "cpu-x"]]) {
    const t = montar({ kaggle: [{ status }], logado: false, naTela: false }); comCPU(t, [RODA]);
    t.enviar({ codigo: VIDEO }, { estado: "tentando", destino: "cpu-x", destVersao: 1, destQuando: Date.now() - 9e5, destPedido: { titulo: "meu treino plano b", codigo: "x", maquina: "Cpu", provedor: "kaggle" } });
    await t.g.vigiar(); await t.parar();
    assert.deepEqual(t.chamadas.filter((c) => /^(rodar|apagar)/.test(c)), ["apagar:" + apagado]);
  }
});
test("21: o erro da versão anterior da cópia, logo depois do envio, não conta", async () => {
  const t = montar({ kaggle: [FILA], logado: false }); comCPU(t, [{ status: "ERROR" }, { status: "ERROR" }, FILA]);
  t.enviar({ codigo: VIDEO }); await ligar(t);
  assert.ok(t.chamadas.includes("apagar:meu-treino"));
});
test("22: desligar o plano B enquanto o Colab é pedido vale", async () => {
  const t = montar({ kaggle: [FILA], colab: [FILA] });
  t.enviar(); t.g.talvezPlanoB("meu-treino", "QUEUED");
  for (let i = 0; i < 20; i++) await new Promise(setImmediate);
  t.els.planoB.checked = false; t.els.planoB.onchange(); await t.parar();
  assert.ok(t.chamadas.includes("apagar:colab-x") && !t.chamadas.includes("apagar:meu-treino"));
  assert.equal(t.envio().estado, ""); assert.equal(t.envio().ativo, false);
});
test("22: desligado antes do envio, nem pede a máquina; pendente e desligado, resolve ao reabrir", async () => {
  const t = montar({ kaggle: [FILA], colab: [RODA] }); const api = t.g.api;
  t.g.api = async (a, d) => { if (a === "situacao") t.loja.set("envio:meu-treino", JSON.stringify({ ...t.envio(), ativo: false })); return api(a, d); };
  t.enviar(); await ligar(t);
  assert.ok(!t.chamadas.some((c) => c.startsWith("rodar")));
  t.enviar({}, { ativo: false, estado: "tentando", destino: "colab-x", destPedido: {} }); await ligar(t);
  assert.ok(t.chamadas.includes("apagar:colab-x") && !t.chamadas.includes("apagar:meu-treino")); assert.equal(t.envio().estado, "");
});
test("23: fechar o app não gasta tentativa nem desliga o plano B; cancelar pelo botão desliga", async () => {
  const fim = (falha) => [FILA, { status: "CANCEL_REQUESTED" }, { status: "CANCEL_REQUESTED" }, { status: "CANCEL_ACKNOWLEDGED", falha }];
  const t = montar({ kaggle: [FILA], colab: fim("o app foi fechado durante a execução") });
  t.enviar(); await ligar(t);
  assert.equal(t.envio().tentativas, 0); assert.equal(t.envio().estado, "");
  await ligar(t); assert.equal(t.chamadas.filter((c) => c === "rodar:colab").length, 1, "tentou de novo sem esperar");
  t.loja.set("envio:meu-treino", JSON.stringify({ ...t.envio(), ultima: 0 })); await ligar(t);
  assert.equal(t.chamadas.filter((c) => c === "rodar:colab").length, 2);
  const b = montar({ kaggle: [FILA], colab: fim("execução interrompida") });
  b.enviar(); await ligar(b); assert.equal(b.envio().tentativas, 3);
});
test("25: o Colab fora do ar não é “sem login”", async () => {
  const t = montar({ kaggle: [FILA], logado: false }); let consultas = 0, resposta = { instalado: true, logado: false, erro: "rede" };
  t.g.estado.colab = { erro: "rede" }; t.g.carregarColab = async () => { consultas++; t.g.estado.colab = resposta; };
  t.enviar({ codigo: VIDEO }); await ligar(t); await ligar(t);
  assert.equal(consultas, 1, "consulta a cada volta"); assert.ok(!t.chamadas.some((c) => /^(rodar|apagar)/.test(c))); assert.equal(t.envio().tentativas, 0);
  resposta = { instalado: true, logado: true };
  t.loja.set("envio:meu-treino", JSON.stringify({ ...t.envio(), ultima: 0 })); await ligar(t);
  assert.ok(t.chamadas.includes("rodar:colab"));
});
test("25: sem o Colab instalado, a CPU continua valendo", async () => {
  const t = montar({ kaggle: [FILA], logado: false }); t.g.estado.colab = { instalado: false, erro: "não está instalada" };
  t.enviar({ codigo: VIDEO }); await ligar(t); assert.ok(t.chamadas.includes("rodar:kaggle"));
});
test("26: sem espaço no navegador, o trabalho já enviado segue e o plano B assume", async () => {
  const t = montar({ kaggle: [FILA], colab: [RODA] }); t.enviar();
  const setItem = t.g.localStorage.setItem; t.g.localStorage.setItem = (k, v) => { if (/^(inicio|maq):/.test(k)) throw new Error("QuotaExceededError"); setItem(k, v); };
  await ligar(t); assert.ok(t.chamadas.includes("apagar:meu-treino"));
});

const SEM = () => new Error("Sem permissão no Kaggle");
test("o original foi apagado no site durante o plano B: cancela a cópia, avisa e para", async () => {
  const t = montar({ kaggle: [FILA, SEM()], colab: [RODA] }); t.enviar(); await ligar(t); await t.parar();
  assert.ok(t.chamadas.includes("apagar:colab-x") && !t.chamadas.includes("apagar:meu-treino"));
  assert.equal(t.envio(), null); assert.equal(t.g.estado.acompanhando, "");
  assert.equal(t.toasts.filter((x) => x.t.includes("não existe mais")).length, 1);
  const n = t.chamadas.length; await t.parar(); assert.equal(t.chamadas.length, n, "o laço continua");
});
test("“sem permissão” passageiro não cancela nada", async () => {
  const t = montar({ kaggle: [FILA, SEM(), SEM(), SEM(), SEM(), FILA], colab: [RODA] }); t.enviar(); await ligar(t);
  assert.ok(t.chamadas.includes("apagar:meu-treino") && !t.chamadas.includes("apagar:colab-x"));
});

// ---------- a página inteira: app.js e planob.js de verdade, com uma tela, um servidor e um relógio falsos ----------
class El {
  constructor(id = "") { Object.assign(this, { id, dataset: {}, value: "", textContent: "", hidden: false, disabled: false, checked: true, open: false, options: [], filhos: [], ouve: {}, sub: {}, classes: new Set(), esq: 100, scrollTop: 0, scrollHeight: 0, clientHeight: 0, style: { setProperty() {} } }); this.html = ""; }
  get innerHTML() { return this.html; } set innerHTML(v) { this.html = v; this.filhos = []; }
  get classList() { const c = this.classes; return { add: (x) => c.add(x), remove: (x) => c.delete(x), contains: (x) => c.has(x), toggle: (x, f = !c.has(x)) => (f ? c.add(x) : c.delete(x), f) }; }
  get childNodes() { return this.filhos; } get isConnected() { return true; }
  appendChild(e) { this.filhos.push(...(e.fragmento ? e.filhos : [e])); return e; }
  querySelector(s) { return s === ".vivo" || s === ".cursor" ? null : (this.sub[s] ??= new El()); } querySelectorAll() { return []; } closest(s) { return this.querySelector(s); }
  addEventListener(t, f) { (this.ouve[t] ??= []).push(f); }
  async disparar(t, e = {}) { for (const f of this.ouve[t] || []) await f({ preventDefault() {}, stopPropagation() {}, target: this, currentTarget: this, ...e }); }
  getBoundingClientRect() { return { left: this.esq, right: this.dir ?? this.esq, top: 0, bottom: this.base ?? 0 }; }
  get offsetWidth() { return this.largura ?? 0; }
  setAttribute() {} insertAdjacentHTML() {} remove() {} focus() {} setSelectionRange() {} before() {} showModal() { this.open = true; } close() { this.open = false; }
  get texto() { return this.html + this.filhos.map((f) => f.html + f.textContent + f.texto).join("\n"); }
}
async function pagina(respostas = {}, loja = new Map()) {
  const els = {}, chamadas = [], fontes = [], tempos = new Map(); let agora = 1.8e12, seq = 0;
  const $ = (id) => (els[id] ??= new El(id)); $("planoBMin").value = "15"; $("limite").value = "3";
  const relogio = (f, ms, rep) => { tempos.set(++seq, { f, em: agora + (ms || 0), rep }); return seq; };
  class D extends Date { constructor(...a) { super(...(a.length ? a : [agora])); } static now() { return agora; } }
  const armazem = (m) => ({ getItem: (k) => m.get(k) ?? null, setItem: (k, v) => m.set(k, String(v)), removeItem: (k) => m.delete(k), key: (i) => [...m.keys()][i], get length() { return m.size; } });
  const doc = new El(); Object.assign(doc, { getElementById: $, body: new El(), hidden: false, createElement: () => new El(), createDocumentFragment: () => Object.assign(new El(), { fragmento: true }), querySelector: (s) => (s === "dialog[open]" ? Object.values(els).find((e) => e.open) || null : doc.sub[s] ??= new El()) });
  const base = { conta: { usuario: "u", gpu: { usadoH: 0, reservadoH: 0, totalH: 30 }, tpu: { usadoH: 0, reservadoH: 0, totalH: 20 } }, listar: [], colab: { instalado: true, logado: true }, versao: {}, saida: { log: "", arquivos: [] }, apagar: {}, situacao: { status: "COMPLETE" } };
  const g = { console, JSON, Math, Set, Map, Promise, URL, URLSearchParams, encodeURIComponent, isFinite, Infinity, Date: D, document: doc, localStorage: armazem(loja), sessionStorage: armazem(new Map()),
    location: { hash: "#k=x" }, history: { replaceState() {} }, matchMedia: () => ({ matches: true }), getComputedStyle: () => ({ lineHeight: "19" }), Notification: { permission: "denied" }, performance: { now: () => agora },
    requestAnimationFrame: () => 0, setTimeout: (f, ms) => relogio(f, ms), setInterval: (f, ms) => relogio(f, ms, ms), clearTimeout: (n) => tempos.delete(n), clearInterval: (n) => tempos.delete(n),
    EventSource: class extends El { constructor(u) { super(); this.url = u; this.aberta = true; fontes.push(this); } close() { this.aberta = false; } },
    fetch: async (u, o) => {
      const acao = u.replace("/api/", ""), d = JSON.parse(o.body); chamadas.push({ acao, ...d });
      const r = respostas[acao] ?? base[acao]; const j = await (typeof r === "function" ? r(d) : r);
      return j instanceof Error ? { ok: false, status: 400, json: async () => ({ erro: j.message }) } : { ok: true, json: async () => structuredClone(j) };
    } };
  vm.createContext(g); for (const a of ["maquina.js", "app.js", "planob.js"]) vm.runInContext(ler(a), g);
  const rodar = (c) => vm.runInContext(c, g);
  const assentar = async () => { for (let i = 0; i < 40; i++) await new Promise(setImmediate); };
  const passar = async (ms) => { // anda o relógio, disparando o que vencer
    for (const fim = agora + ms; ;) {
      const p = [...tempos].filter(([, t]) => t.em <= fim).sort((a, b) => a[1].em - b[1].em)[0];
      if (!p) { agora = fim; break; }
      agora = Math.max(agora, p[1].em); if (p[1].rep) p[1].em += p[1].rep; else tempos.delete(p[0]);
      p[1].f(); await assentar();
    }
  };
  await assentar();
  return { $, els, doc, loja, chamadas, fontes, rodar, assentar, passar, estado: rodar("estado"), envios: () => chamadas.filter((c) => c.acao === "rodar").map((c) => c.pedido),
    aviso: () => [$("toast"), $("toastAcao")].filter((t) => t.classes.has("on")).map((t) => $(t.id + "Txt").textContent), abrir: async (s) => { rodar(`abrir(${JSON.stringify(s)})`); await assentar(); }, agora: () => agora };
}
const NB = (slug) => ({ slug, titulo: slug + " treino", codigo: `print("${slug}")`, maquina: "Cpu", internet: true, endereco: "e" });
const abrirNB = { abrir: (d) => NB(d.slug) };

test("3: a cópia usa o nome pronto do Go, e o cálculo antigo só sem ele", async () => {
  const longo = "Previsao de vendas por loja e categoria parte 1"; let n = { ...NB("p"), titulo: longo, copia: "é um notebook feito no site", nomeCopia: "Previsao de vendas por loja e cate a1b2c3 Kaggolab" };
  const t = await pagina({ abrir: () => n });
  await t.abrir("p"); assert.equal(t.$("nome").value, n.nomeCopia); assert.equal(t.estado.slug, "");
  n = { ...n, nomeCopia: "" }; await t.abrir("p"); assert.equal(t.$("nome").value, longo.slice(0, 41).trim() + " Kaggolab");
});
test("24: abrir logo depois de reenviar não toma o fim da versão anterior como o desta", async () => {
  let status = "COMPLETE"; const t = await pagina({ ...abrirNB, situacao: () => ({ status }) });
  t.rodar(`guardarEnvio("beta", 2, { titulo: "beta treino", codigo: "x", maquina: "NvidiaTeslaT4", provedor: "kaggle" })`);
  await t.passar(5000); await t.abrir("beta");
  assert.ok(t.loja.has("envio:beta")); assert.equal(t.estado.acompanhando, "beta");
  status = "QUEUED"; await t.passar(8000); assert.ok(JSON.parse(t.loja.get("envio:beta")).visto);
  status = "COMPLETE"; await t.passar(9000); assert.ok(!t.loja.has("envio:beta"));
});
test("24: reabrir o app logo depois de reenviar também espera", async () => {
  const loja = new Map([["rascunho", JSON.stringify({ slug: "beta", nome: "beta treino", codigo: "x", maquina: "NvidiaTeslaT4" })], ["envio:beta", JSON.stringify({ v: 2, slug: "beta", quando: 1.8e12 - 5000, ativo: true, minutos: 15, pedido: { titulo: "beta treino", codigo: "x" } })]]);
  const t = await pagina({}, loja); assert.equal(t.estado.acompanhando, "beta"); await t.passar(10000); assert.ok(loja.has("envio:beta"));
});
test("plano B na CPU: o fim da versão anterior da cópia não passa pelo da nova", async () => {
  let cpu = "COMPLETE"; const t = await pagina({ colab: { instalado: true, logado: false }, situacao: (d) => ({ status: d.slug === "cpu-x" ? cpu : "QUEUED" }) });
  t.rodar(`guardarEnvio("beta", 1, { titulo: "beta treino", codigo: "x", maquina: "NvidiaTeslaT4", provedor: "kaggle" });
    estado.slug = estado.execSlug = estado.acompanhando = "beta";
    levar("beta", lerEnvio("beta"), () => esperarDestino("beta", mudarEnvio(lerEnvio("beta"), { estado: "tentando", destino: "cpu-x", destVersao: 2, destQuando: Date.now(), destPedido: { titulo: "beta treino plano b", codigo: "y", maquina: "Cpu", provedor: "kaggle" } })))`);
  await t.assentar(); await t.passar(10000);
  assert.ok(t.loja.has("envio:cpu-x"), "deu a cópia por terminada"); assert.equal(t.estado.acompanhando, "cpu-x");
  cpu = "RUNNING"; await t.passar(10000); cpu = "COMPLETE"; await t.passar(10000); assert.ok(!t.loja.has("envio:cpu-x"));
});
test("27: depois de Desfazer, o código não salvo continua protegido", async () => {
  const t = await pagina(abrirNB); await t.abrir("beta");
  t.$("codigo").value = "CODIGO NAO SALVO"; await t.abrir("gama"); t.$("toastBt").onclick();
  assert.equal(t.$("codigo").value, "CODIGO NAO SALVO"); assert.equal(JSON.parse(t.loja.get("rascunho")).editado, true);
  await t.passar(13000); await t.abrir("beta");
  assert.ok(t.aviso().join().includes("foi guardado"), "trocou sem avisar"); assert.equal(JSON.parse(t.loja.get("rascunhoAnterior")).codigo, "CODIGO NAO SALVO");
});
test("27: Recuperar o código depois de apagar também volta protegido, e sem o slug apagado", async () => {
  const t = await pagina(abrirNB); await t.abrir("beta"); t.$("codigo").value = "editado";
  const p = t.$("btApagar").disparar("click"); await t.assentar(); t.$("dlgConfirma").returnValue = "sim"; t.$("dlgConfirma").close(); await t.$("dlgConfirma").disparar("close"); await p;
  assert.equal(JSON.parse(t.loja.get("rascunhoAnterior")).slug, "");
  t.$("toastBt").onclick(); assert.equal(t.$("codigo").value, "editado"); assert.equal(t.estado.base, null); assert.equal(t.estado.slug, "");
});
test("28: abrir outro trabalho durante o envio não liga o código dele ao que foi enviado", async () => {
  let solta; const t = await pagina({ ...abrirNB, rodar: (d) => new Promise((ok) => (solta = () => ok({ slug: d.pedido.slug, versao: 2, titulo: d.pedido.titulo }))) });
  await t.abrir("gama"); t.rodar(`escolherMaquina("NvidiaTeslaT4")`); t.rodar("rodarAgora()"); await t.assentar();
  await t.abrir("beta"); t.$("planoB").checked = false; solta(); await t.assentar();
  assert.equal(t.estado.slug, "beta"); assert.equal(t.$("codigo").value, 'print("beta")'); assert.equal(t.estado.execSlug, "gama");
  assert.equal(t.loja.get("maq:gama"), "NvidiaTeslaT4"); assert.equal(JSON.parse(t.loja.get("envio:gama")).ativo, true);
  t.rodar("rodarAgora()"); await t.assentar(); assert.equal(t.envios()[1].slug, "beta");
});
test("28: continuar digitando durante o envio não separa o texto do trabalho", async () => {
  let solta; const t = await pagina({ ...abrirNB, rodar: () => new Promise((ok) => (solta = () => ok({ slug: "treino-novo", versao: 1 }))) });
  t.$("nome").value = "treino novo"; t.$("codigo").value = "a"; t.rodar("rodarAgora()"); await t.assentar();
  t.$("codigo").value = "ab"; solta(); await t.assentar(); assert.equal(t.estado.slug, "treino-novo"); assert.equal(t.estado.base, "a");
});
test("28: abrir outro enquanto o login do Colab é conferido não mistura os dois", async () => {
  let solta, espera = false; const t = await pagina({ ...abrirNB, colab: () => (espera ? new Promise((ok) => (solta = () => ok({ instalado: true, logado: true }))) : { instalado: true, erro: "rede" }), rodar: { slug: "colab-gama-treino", versao: 1 } });
  await t.abrir("gama"); espera = true; t.estado.provedor = "colab"; t.estado.slug = ""; t.rodar("rodarAgora()"); await t.assentar();
  await t.abrir("beta"); solta(); await t.assentar();
  assert.equal(t.envios()[0].codigo, 'print("gama")'); assert.equal(t.envios()[0].slug, ""); assert.equal(t.estado.slug, "beta");
});
test("29: abrir um trabalho terminado para o ao vivo do anterior", async () => {
  let solta; const t = await pagina({ ...abrirNB, situacao: (d) => (d.slug === "alfa" ? { status: "RUNNING" } : new Promise((ok) => (solta = () => ok({ status: "COMPLETE" })))), saida: { log: "log de beta", arquivos: [] } });
  await t.abrir("alfa"); await t.passar(100); assert.equal(t.fontes.length, 1);
  await t.abrir("beta"); await t.passar(6000); // alfa não pode religar enquanto beta é consultado
  assert.deepEqual(t.fontes.map((f) => f.aberta), [false]);
  t.fontes[0].onmessage({ data: JSON.stringify({ i: 0, s: "stdout", d: "linha de A\n" }) });
  solta(); await t.assentar(); await t.passar(1000);
  assert.ok(t.$("term").texto.includes("log de beta") && !t.$("term").texto.includes("linha de A"));
});
test("29: limpar o console esquece a última medida", async () => {
  const t = await pagina(); t.rodar("vivo.medir = true; termLimpar()"); assert.equal(t.rodar("vivo.medir"), false);
});
test("30: em janela estreita o menu Modelos abre para a direita", async () => {
  const t = await pagina(), m = t.$("menuModelos"), bt = t.$("btModelos"), c = m.closest(".centro");
  c.esq = 180; c.base = 672; m.largura = 340; bt.base = 328;
  bt.dir = 302; t.rodar("abrirMenu()"); assert.ok(m.classes.has("a-direita"));
  assert.equal(m.style.maxHeight, "330px", "o menu passaria do fim da página");
  bt.dir = 740; t.rodar("fecharMenu(); abrirMenu()"); assert.ok(!m.classes.has("a-direita"));
});
test("31: outro aviso não leva embora o botão Desfazer", async () => {
  const t = await pagina(abrirNB); t.$("codigo").value = "meu código"; await t.abrir("alfa");
  t.rodar(`toast("Execução concluída.")`); assert.equal(t.aviso().length, 2);
  await t.passar(4000); assert.equal(t.aviso().length, 1); t.$("toastBt").onclick(); assert.equal(t.$("codigo").value, "meu código");
});
test("31: o código anterior fica acessível pelo menu, mesmo depois de reabrir o app", async () => {
  const a = await pagina(abrirNB); a.rodar("abrirMenu()"); assert.equal(a.$("btAnterior").hidden, true);
  a.$("nome").value = "minha ideia"; a.$("codigo").value = "meu código"; await a.abrir("alfa");
  const t = await pagina(abrirNB, a.loja); t.rodar("abrirMenu()");
  assert.equal(t.$("btAnterior").hidden, false); assert.ok(t.$("anteriorDesc").textContent.includes("minha ideia"));
  t.$("codigo").value = "outra edição"; t.$("btAnterior").closest = () => t.$("btAnterior");
  await t.$("menuModelos").disparar("click", { target: t.$("btAnterior") });
  assert.equal(t.$("codigo").value, "meu código"); assert.equal(t.estado.base, null);
  assert.equal(JSON.parse(t.loja.get("rascunhoAnterior")).codigo, "outra edição");
});
test("32: Ctrl+Enter repetido envia uma vez e o botão volta ao normal", async () => {
  let solta; const t = await pagina({ ...abrirNB, rodar: () => new Promise((ok) => (solta = () => ok({ slug: "beta", versao: 2 }))) });
  await t.abrir("beta"); t.$("btRodar").innerHTML = "Ligar e rodar"; const tecla = () => { t.doc.disparar("keydown", { key: "Enter", ctrlKey: true }); return t.assentar(); };
  await tecla(); await tecla(); solta(); await t.assentar();
  assert.equal(t.envios().length, 1); assert.equal(t.$("btRodar").innerHTML, "Ligar e rodar"); assert.equal(t.$("btRodar").disabled, false);
});
test("32: com uma pergunta aberta, Ctrl+Enter não faz nada", async () => {
  const t = await pagina(); t.$("dlgConfirma").open = true; t.doc.disparar("keydown", { key: "Enter", ctrlKey: true }); await t.assentar(); assert.equal(t.envios().length, 0);
});
test("33: reabrir o app sem editar não vira edição", async () => {
  const a = await pagina(abrirNB); await a.abrir("beta"); let t = a;
  for (let i = 0; i < 2; i++) { t = await pagina(abrirNB, a.loja); assert.equal(t.estado.base, 'print("beta")'); assert.equal(JSON.parse(a.loja.get("rascunho")).editado, false); }
  await t.abrir("gama"); assert.ok(!a.loja.has("rascunhoAnterior"));
});

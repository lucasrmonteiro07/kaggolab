"use strict";
// Kaggolab: o desenho da máquina virtual. As ventoinhas giram na velocidade do uso real (telemetria),
// aceleram e desaceleram com inércia, a faixa de LED muda com a temperatura e a placa-mãe mostra
// a carga de cada núcleo e quanto da RAM está ocupado. Carregado antes do app.js: só define funções.

const MOVIMENTO_REDUZIDO = matchMedia("(prefers-reduced-motion: reduce)");

// 7 pás curvas, como numa ventoinha axial de placa de vídeo
const PAS = Array.from({ length: 7 }, (_, k) =>
  `<path transform="rotate(${(k * 360 / 7).toFixed(1)})" d="M2 -11 C 14 -13 27 -22 31 -36 C 22 -42 9 -41 -1 -37 C 3 -29 4 -20 2 -11 Z"/>`).join("");

function ventoinhaHTML(grupo) {
  return `<div class="ventoinha" data-grupo="${grupo}"><div class="borrao" aria-hidden="true"></div>` +
    `<svg class="helice" viewBox="-50 -50 100 100" aria-hidden="true"><g class="pas">${PAS}</g><circle class="cubo" r="12"/><circle class="cubo-anel" r="7"/></svg></div>`;
}

// ---------- ventoinhas ----------
const VENT = { base: 0, alvo: {}, raf: 0, t: 0 };
const GIRO_MAX = 1080; // graus por segundo no uso máximo (3 voltas/s; acima disso o olho vê o efeito estroboscópico)

function ventoinhasPorEstado(e) {
  VENT.base = e === "fila" ? 0.05 : e === "ligada" ? 0.32 : 0;
  if (e !== "ligada") VENT.alvo = {};
  animarVentoinhas();
}
function girar(grupo, nivel) { VENT.alvo[grupo] = Math.max(0.12, Math.min(1, nivel)); animarVentoinhas(); }

function animarVentoinhas() {
  if (VENT.raf) return;
  VENT.t = performance.now();
  VENT.raf = requestAnimationFrame(passoVentoinhas);
}
function passoVentoinhas(agora) {
  const dt = Math.max(0, Math.min(0.1, (agora - VENT.t) / 1000)); VENT.t = agora;
  const parado = MOVIMENTO_REDUZIDO.matches;
  let seguir = false;
  for (const el of document.querySelectorAll("#slots .ventoinha")) {
    const alvo = VENT.alvo[el.dataset.grupo] ?? VENT.base;
    if (parado) { el._v = alvo; el.style.setProperty("--v", "0"); el.querySelector(".helice").style.transform = ""; continue; } // movimento reduzido: hélice parada e nítida
    let v = el._v || 0;
    // sobe rápido (motor) e desce devagar (a hélice gira solta até parar)
    v += (alvo - v) * Math.min(1, dt * (alvo > v ? 1.6 : 0.45));
    if (Math.abs(alvo - v) < 0.002) v = alvo;
    el._v = v;
    el.style.setProperty("--v", v.toFixed(3));
    el._a = ((el._a || 0) + v * GIRO_MAX * dt) % 360;
    el.querySelector(".helice").style.transform = `rotate(${el._a.toFixed(2)}deg)`;
    if (v > 0.001 || alvo > 0) seguir = true;
  }
  VENT.raf = seguir && !parado ? requestAnimationFrame(passoVentoinhas) : 0;
}
MOVIMENTO_REDUZIDO.addEventListener?.("change", animarVentoinhas);

// ---------- carga vinda da telemetria ----------
function calorDe(temp) { return !isFinite(temp) ? "" : temp >= 83 ? "quente" : temp >= 72 ? "morno" : "frio"; }

function cargaGPU(i, uso, temp, aoVivo) {
  const placa = document.querySelector(`#slots .placa[data-i="${i}"]`);
  if (!placa) return;
  const u = isFinite(uso) ? Math.max(0, Math.min(100, uso)) : 0;
  placa.style.setProperty("--carga", (u / 100).toFixed(3));
  placa.dataset.calor = calorDe(temp);
  if (aoVivo) { $("vm").classList.add("medindo"); girar("gpu" + i, 0.18 + 0.82 * u / 100); }
}

let pulsoCPU = 0;
function cargaCPU(cpu, ram, ramTotal, aoVivo) {
  const vm = $("vm");
  if (!vm.querySelector(".mobo")) return;
  const c = isFinite(cpu) ? Math.max(0, Math.min(100, cpu)) / 100 : 0;
  pulsoCPU++;
  // só há o uso total: distribui entre os núcleos com uma variação estável por amostra (a média continua a real)
  vm.querySelectorAll(".mobo .nucleo").forEach((n, k) => {
    const r = Math.abs(Math.sin((k + 1) * 12.9898 + pulsoCPU * 78.233) * 43758.5453) % 1;
    const nivel = Math.max(0.04, Math.min(1, c * (0.55 + 0.9 * r)));
    n.style.setProperty("--nivel", nivel.toFixed(3));
  });
  vm.querySelector(".ihs").style.setProperty("--calor", c.toFixed(3));
  if (isFinite(ram) && ramTotal) {
    const f = Math.max(0.02, Math.min(1, ram / ramTotal));
    vm.querySelectorAll(".dimms i").forEach((d) => d.style.setProperty("--ocupado", f.toFixed(3)));
    vm.querySelector(".dimms small").textContent = `${ram.toFixed(1)} GB`;
  }
  if (aoVivo) { vm.classList.add("medindo"); girar("cpu", 0.15 + 0.85 * c); }
}

// chips da TPU: carga (duty cycle, %) e HBM em uso (GB) de cada um
function cargaTPU(chips, hbmTot, aoVivo) {
  const vm = $("vm");
  chips.forEach(([uso, hbm], k) => {
    const el = vm.querySelector(`.tpu-chip[data-k="${k}"]`); if (!el) return;
    const u = isFinite(uso) && uso != null ? Math.max(0, Math.min(100, uso)) : 0;
    el.style.setProperty("--nivel", (u / 100).toFixed(3));
    el.style.setProperty("--hbm", isFinite(hbm) && hbm != null ? Math.min(1, hbm / hbmTot).toFixed(3) : "0");
    el.title = `chip ${k} · ${Math.round(u)}% de uso · ${isFinite(hbm) && hbm != null ? hbm.toFixed(1) : "–"} de ${hbmTot} GB de HBM`;
  });
  vm.classList.add("medindo");
}

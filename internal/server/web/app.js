// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0
import { $, el, go, dec, api, alertBox, btn, sure, speed, app } from "./lib.js";
import { chatState, chatWith } from "./chat.js";

let S, drawn = "", failed = "";
function memory(info, p) {
  if (p.mode === "impossible") return null;
  if (p.mode === "lent") return el("div", {}, el("div", { class: "mem", ariaHidden: "true" }), el("p", { class: "key" }, el("span", { class: "d" }, `Relu sur le disque à chaque mot ${go(info.fixed_bytes)}`)));
  const t = info.fixed_bytes + info.expert_bytes, a = info.fixed_bytes / t * 100, b = p.cache / t * 100;
  const disk = info.expert_bytes - p.cache + info.lazy_bytes;
  return el("div", {}, el("div", { class: "mem", ariaHidden: "true" }, el("i", { style: `width:${a}%` }), el("b", { style: `width:${b}%` })),
    el("p", { class: "key" }, el("span", { style: "--c:var(--coal)" }, `Toujours en mémoire ${go(info.fixed_bytes)}`), p.cache > 0 && el("span", { style: "--c:var(--orange)" }, `Gardé en mémoire ${go(p.cache)}`), disk > 1e8 && el("span", { class: "d" }, `Lu sur le disque ${go(disk)}`)));
}

function draw() {
  const m = S.machine;
  $("engine").textContent = S.say || (S.own ? "Moteur personnel" : S.engine ? `Moteur llama.cpp b${S.engine}` : "Moteur installé au premier chargement");
  const facts = [["Machine", `${m.chip || m.arch}, ${m.cpus} cœurs`], ["Mémoire", `${Math.round(m.ram / 2 ** 30)} Go, dont ${Math.round(S.budget / 2 ** 30)} pour un modèle`], ["Disque libre", go(m.disk_free)], ["Lecture du disque", m.disk_speed ? `${dec(m.disk_speed / 1e9)} Go par seconde` : "Mesure en cours"]];
  $("machine").replaceChildren(...facts.map(([k, v]) => el("div", {}, el("dt", {}, k), el("dd", {}, v))));
  if (S.fail && S.fail !== failed) { failed = S.fail; alertBox(S.fail); api("GET", "/api/log").then(l => { if (l.length) $("alert").append(el("details", {}, el("summary", {}, "Journal du moteur"), el("pre", { class: "log", tabIndex: 0 }, l.slice(-60).join("\n")))); }).catch(() => {}); }
  if (!S.fail && failed) { failed = ""; alertBox(""); }
  $("unload").hidden = !S.models.some(x => x.loaded);
  chatState();
  // Ne redessine que si quelque chose a changé, pour garder le focus du clavier.
  const sig = JSON.stringify(S.models);
  if (sig === drawn) return; drawn = sig;
  const focus = document.activeElement?.dataset?.k;
  $("mine").replaceChildren(S.models.length ? el("ul", { class: "list" }, S.models.map(row)) : el("p", { class: "empty" }, "Aucun modèle pour l'instant. « Trouver le meilleur pour moi » choisit selon votre mémoire, votre disque et sa vitesse."));
  if (focus) document.querySelector(`[data-k="${CSS.escape(focus)}"]`)?.focus();
}
const STATUS = { attente: "En attente du téléchargement précédent", telechargement: "Téléchargement", verification: "Vérification de l'empreinte", pause: "En pause", erreur: "Interrompu" };
function row(x) {
  const p = x.plan, act = (l, f, c) => { const b = btn(l, async () => { await f(); await tick(); }, c); b.dataset.k = x.id + l; return b; };
  const del = act("Supprimer", async () => { if (await sure(`Supprimer ${x.id} ?`, `Ses fichiers sont effacés du disque et ${go(x.done)} sont libérés. Il faudra le télécharger de nouveau pour s'en resservir.`, "Supprimer")) await api("DELETE", `/api/models/${x.id}`); }, "text");
  if (x.status !== "pret") {
    const left = x.rate > 1e5 ? (x.variant.size - x.done) / x.rate : 0;
    const eta = left > 5400 ? `, encore ${dec(left / 3600)} h` : left ? `, encore ${Math.ceil(left / 60)} min` : "";
    const busy = ["attente", "telechargement", "verification"].includes(x.status);
    return el("li", {}, el("div", { class: "item" }, el("div", {}, el("h3", {}, x.id), el("div", { class: "bar", role: "progressbar", ariaLabel: "Téléchargement", ariaValuenow: Math.floor(x.done / x.variant.size * 100) }, el("i", { style: `width:${x.done / x.variant.size * 100}%` })), el("p", { class: "soft" }, `${STATUS[x.status]} : ${go(x.done)} sur ${go(x.variant.size)}${x.status === "telechargement" && x.rate > 1e5 ? `, ${dec(x.rate / 1e6)} Mo par seconde${eta}` : ""}`), x.error && el("p", { class: "no" }, x.error)),
      el("div", { class: "acts" }, busy ? act("Mettre en pause", () => api("POST", `/api/models/${x.id}/pause`)) : act("Reprendre", () => api("POST", `/api/models/${x.id}/resume`), "main"), del)));
  }
  const ctx = el("select", { ariaLabel: `Contexte de ${x.id}`, onchange: async e => { try { await api("PUT", `/api/models/${x.id}`, { context: +e.target.value }); await tick(); } catch (er) { alertBox(er.message); } } }, [0, 4096, 8192, 16384, 32768, 65536, 131072].filter(n => !n || n <= (x.info.context || 8192)).map(n => el("option", { value: n, selected: n === x.context }, n ? `${n.toLocaleString("fr-FR")} jetons` : `Automatique (${p.context.toLocaleString("fr-FR")})`)));
  return el("li", {}, el("div", { class: "item" }, el("div", {}, el("h3", {}, x.id), el("p", {}, el("span", { class: p.mode === "impossible" ? "no" : x.loaded ? "ok" : "soft" }, x.busy ? "Répond" : x.loaded ? "Chargé" : p.mode === "impossible" ? (p.helper ? "Pas un modèle complet" : "Trop lourd pour cette machine") : "Prêt"), p.helper ? "" : ` · ${speed(p, x.speed)}`), memory(x.info, p), p.mode !== "memoire" && el("p", { class: "soft" }, p.text)),
    el("div", { class: "acts" }, !p.helper && ctx, p.mode !== "impossible" && act("Discuter", async () => chatWith(x.id), "main"), !x.loaded && p.mode !== "impossible" && act("Charger", () => api("POST", `/api/models/${x.id}/load`)), del)));
}
async function tick() { S = app.S = await api("GET", "/api/state"); draw(); }
app.tick = tick;
async function loop() { try { await tick(); } catch (e) { alertBox(e.message); } setTimeout(loop, document.hidden ? 5000 : 1200); }

// ---- Ajouter ----
const quality = q => /^(UD-)?(TQ1|I?Q1)/.test(q) ? "Réponses très dégradées" : /^(UD-)?I?Q2/.test(q) ? "Réponses dégradées" : /^(UD-)?I?Q3/.test(q) ? "Un peu moins précis" : /Q4|MXFP4/.test(q) ? "Bon équilibre" : "Très proche de l'original";
const verdict = o => { const p = o.plan, bad = p.mode === "impossible" || !p.disk_ok; return el("div", { style: "flex:1 1 260px;min-width:0" }, el("p", { class: bad ? "no" : p.mode === "lent" ? "" : "ok" }, bad ? (p.mode === "impossible" ? (p.helper ? "Pas un modèle complet" : "Trop lourd pour cette machine") : "Disque trop plein") : p.mode === "lent" ? "Très lent ici" : speed(p)), el("p", { class: "soft" }, p.text), memory(o.info, p)); };
const pull = o => async () => { await api("POST", "/api/models", { repo: o.repo, quant: o.quant }); await tick(); $("t-mine").scrollIntoView({ behavior: "smooth", block: "center" }); };
async function versions(repo, box) {
  box.replaceChildren(el("p", { class: "soft" }, "Lecture des versions…"));
  try {
    const l = await api("GET", "/api/repo?name=" + encodeURIComponent(repo));
    box.replaceChildren(el("ul", { class: "vers" }, l.map(o => { const li = el("li"); const check = btn("Vérifier", async () => { const v = await api("GET", `/api/plan?name=${encodeURIComponent(o.repo)}&quant=${encodeURIComponent(o.quant)}`); li.replaceChildren(el("strong", {}, o.quant), verdict(v), v.plan.disk_ok && v.plan.mode !== "impossible" && !v.here ? btn("Télécharger", pull(v), "main") : v.here ? el("span", { class: "soft" }, "Déjà ajouté") : ""); }, "", { ariaLabel: `Vérifier ${o.quant}` }); li.append(el("strong", {}, o.quant), el("p", { class: "soft" }, `${go(o.size)}. ${quality(o.quant)}`), check); return li; })));
  } catch (e) { box.replaceChildren(el("p", { class: "no" }, e.message)); }
}
$("advise").replaceWith(btn("Trouver le meilleur pour moi", async () => {
  $("advice").replaceChildren(el("p", { class: "soft" }, "Comparaison des modèles avec votre machine, une minute au plus…"));
  try { const o = await api("POST", "/api/recommend"); $("advice").replaceChildren(el("div", { class: "card item" }, el("div", {}, el("h3", {}, `${o.repo.split("/")[1]}, version ${o.quant}`), el("p", { class: "soft" }, `${go(o.size)} à télécharger. ${quality(o.quant)}.`), verdict(o)), o.here ? el("span", { class: "soft" }, "Déjà ajouté") : btn("Télécharger", pull(o), "main"))); }
  catch (e) { $("advice").replaceChildren(); throw e; }
}, "main", { id: "advise" }));
$("other").onsubmit = e => { e.preventDefault(); const r = $("repo").value.trim(); if (r) versions(r, $("found")); };
async function catalogue() {
  const l = await api("GET", "/api/catalogue");
  $("cat").replaceChildren(...l.map(c => { const box = el("div"); const b = el("button", { class: "btn", type: "button", ariaExpanded: "false", ariaLabel: `Versions de ${c.name}`, onclick: () => { const open = b.getAttribute("aria-expanded") === "true"; b.setAttribute("aria-expanded", String(!open)); b.textContent = open ? "Voir les versions" : "Replier"; if (open) box.replaceChildren(); else versions(c.repo, box); } }, "Voir les versions"); return el("li", {}, el("div", { class: "item" }, el("div", {}, el("h3", {}, c.name), el("p", { class: "soft" }, `${c.params} milliards de paramètres, dont ${c.active} calculés par mot. ${c.what}`)), b), box); }));
}

$("unload").replaceWith(btn("Libérer la mémoire", async () => { await api("POST", "/api/unload"); await tick(); }, "", { id: "unload", hidden: true }));
$("url").textContent = location.origin + "/v1";
$("copy").replaceWith(btn("Copier", async () => { await navigator.clipboard.writeText(location.origin + "/v1"); $("copy").textContent = "Copiée"; setTimeout(() => ($("copy").textContent = "Copier"), 1500); }, "", { id: "copy" }));
loop(); catalogue().catch(e => alertBox(e.message));

// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0
import { $, el, go as gb, dec, api, key, alertBox, btn, sure, speed, app } from "./lib.js";
import { md, plain } from "./md.js";

const blank = () => ({ id: "", title: "", model: "", system: "", think: "", temp: "", max: "", from: 0, messages: [] });
const runs = new Map(); // identifiant de discussion -> réponse en cours
let C = blank(), heads = [], files = [], editing = -1, listed = "", chosen = "", stick = true;
const store = (k, v) => { try { if (v === undefined) return localStorage.getItem(k) || ""; localStorage.setItem(k, v); } catch { /* stockage refusé */ } return ""; };
const newID = () => Array.from(crypto.getRandomValues(new Uint8Array(10)), b => b.toString(36).padStart(2, "0")).join("");
const ready = () => (app.S?.models || []).filter(x => x.status === "pret" && x.plan.mode !== "impossible");
const save = async c => { try { await api("PUT", "/api/chats/" + c.id, c); const h = heads.find(x => x.id === c.id); if (h) heads.splice(heads.indexOf(h), 1); heads.unshift({ id: c.id, title: c.title, model: c.model }); drawList(); } catch (e) { alertBox("Discussion non enregistrée : " + e.message); } };

// ---- Pages ----
function route() {
  const pages = { "#discuter": "p-chat", "#creer": "p-create", "#modeles": "p-models" }, h = pages[location.hash] ? location.hash : ready().length > 0 ? "#discuter" : "#modeles";
  for (const [k, id] of Object.entries(pages)) $(id).hidden = k !== h;
  document.body.classList.toggle("fixed", h === "#discuter");
  for (const a of document.querySelectorAll("nav a")) { if (a.hash === h) a.setAttribute("aria-current", "page"); else a.removeAttribute("aria-current"); }
}
addEventListener("hashchange", route);
export function chatWith(id) { C = { ...blank(), model: id }; store("modele", id); reset(); location.hash = "discuter"; route(); $("q").focus(); }

// ---- Liste ----
function drawList() {
  const focus = document.activeElement?.dataset?.c;
  $("chats").replaceChildren(...heads.map(h => el("li", {},
    (() => { const b = el("button", { type: "button", class: "chat", onclick: () => open(h.id) }, h.title || "Sans titre", runs.has(h.id) && el("small", {}, "Répond…")); b.dataset.c = h.id; if (h.id === C.id) b.setAttribute("aria-current", "true"); return b; })(),
    el("button", { type: "button", class: "x", ariaLabel: `Supprimer ${h.title}`, title: "Supprimer", onclick: async () => {
      if (!await sure("Supprimer cette discussion ?", `« ${h.title} » est effacée de cette machine. Elle ne pourra pas être retrouvée.`, "Supprimer")) return;
      const r = runs.get(h.id); if (r) { r.gone = true; r.ctl.abort(); }
      try { await api("DELETE", "/api/chats/" + h.id); } catch (e) { alertBox(e.message); return; }
      heads = heads.filter(x => x.id !== h.id); if (C.id === h.id) { C = { ...blank(), model: C.model }; reset(); } else drawList();
    } }, "×"))));
  if (!heads.length) $("chats").append(el("li", { class: "soft none" }, "Vos discussions seront gardées ici, sur cette machine."));
  if (focus) document.querySelector(`[data-c="${CSS.escape(focus)}"]`)?.focus();
}
async function open(id) {
  alertBox(""); side(false);
  try { C = runs.get(id)?.c || { ...blank(), ...await api("GET", "/api/chats/" + id) }; } catch (e) { alertBox(e.message); return; }
  reset(); $("q").focus();
}
const side = v => { $("side").classList.toggle("on", v); $("open-side").setAttribute("aria-expanded", String(v)); };
$("open-side").onclick = () => side(!$("side").classList.contains("on"));
$("new").onclick = () => { side(false); C = { ...blank(), model: C.model }; reset(); $("q").focus(); };
function reset() { files = []; editing = -1; $("q").value = ""; stick = true; drawFiles(); drawList(); drawTalk(); chatState(); }

// ---- Modèle ----
export function chatState() {
  const l = ready();
  if (!l.some(x => x.id === C.model)) C.model = (l.find(x => x.id === store("modele")) || l.find(x => x.loaded) || l[0])?.id || "";
  const sig = JSON.stringify([l.map(x => [x.id, x.loaded]), C.model]);
  if (sig !== listed) { listed = sig; $("model").replaceChildren(...l.map(x => el("option", { value: x.id, selected: x.id === C.model }, x.id + (x.loaded ? " (chargé)" : "")))); if (chosen !== C.model + l.length) { chosen = C.model + l.length; if (!C.messages.length) drawTalk(); } }
  const x = l.find(x => x.id === C.model);
  $("model").hidden = !x; $("pace").textContent = x ? speed(x.plan, x.speed) : "";
  $("q").disabled = $("attach").disabled = $("attach-img").disabled = !x; $("send").disabled = !x || !runs.has(C.id) && files.some(f => f.image) && x.images.status !== "pret";
  drawEyes(x);
  $("send").textContent = runs.has(C.id) ? "Arrêter" : "Envoyer";
  route();
}
/** Ce qui manque au modèle pour lire l'image jointe : dit avant l'envoi, avec sa taille. */
let eyes = "", lost = false;
function drawEyes(x) {
  const i = x?.images, show = !!x && files.some(f => f.image) && i.status !== "pret", sig = show ? JSON.stringify([x.id, i, lost]) : "";
  if (sig === eyes) return; eyes = sig; $("eyes").hidden = !show; if (!show) return;
  const pull = l => btn(l, async () => { await api("POST", `/api/models/${x.id}/images`); await app.tick(); }, "main"), size = i.size ? ` (${gb(i.size)})` : "";
  $("eyes").replaceChildren(...{
    "": () => lost ? [el("p", {}, "Impossible de savoir si ce modèle lit les images : Hugging Face ne répond pas."), btn("Réessayer", look, "main")] : [el("p", {}, "COLOSSE regarde si ce modèle sait lire les images…")],
    absent: () => [el("p", {}, "Ce modèle ne lit pas les images. Retirez l'image, ou choisissez un autre modèle.")],
    pause: () => [el("p", {}, i.done ? "Le complément qui lit les images n'est pas téléchargé en entier." : `Pour lire les images, ce modèle a besoin d'un complément à télécharger une seule fois${size}.`), pull(i.done ? "Reprendre" : "Télécharger")],
    erreur: () => [el("p", { class: "no" }, i.error), pull("Réessayer")],
  }[i.status]?.() || [el("p", {}, `${i.status === "verification" ? "Vérification" : "Téléchargement"} du complément pour les images : ${Math.floor(i.done / i.size * 100)} %. Vous pourrez envoyer ensuite.`)]);
}
/** Cherche une fois si le modèle lit les images. */
const asked = new Set();
async function look() {
  const x = ready().find(x => x.id === C.model); if (!x || x.images.status || asked.has(x.id)) return;
  asked.add(x.id); try { await api("POST", `/api/models/${x.id}/images/find`); lost = false; } catch (e) { lost = true; alertBox(e.message); } finally { asked.delete(x.id); await app.tick().catch(() => {}); }
}
$("model").onchange = e => { C.model = e.target.value; C.from = 0; store("modele", C.model); if (C.id && !runs.has(C.id)) save(C); chatState(); if (files.some(f => f.image)) look(); };

// ---- Messages ----
const flip = new WeakSet(); // messages montrés à l'inverse du réglage général
const asCode = m => (store("formules") === "tex") !== flip.has(m);
$("math").value = store("formules");
$("math").onchange = e => { store("formules", e.target.value); const t = $("talk"), y = t.scrollTop / t.scrollHeight; for (const m of C.messages) flip.delete(m); drawTalk(); if (!stick) t.scrollTop = y * t.scrollHeight; };
const swap = (m, i) => btn(asCode(m) ? "Voir les formules" : "Voir le LaTeX", async () => { if (!flip.delete(m)) flip.add(m); const old = $("talk").querySelectorAll(".turn")[i], b = bubble(m, i); old.replaceWith(b); b.querySelector(".under .swap")?.focus(); }, "text swap");
const note = m => [m.model, m.n && `${m.n} jetons`, m.speed && `${dec(m.speed)} par seconde`, m.stopped && "arrêtée"].filter(Boolean).join(" · ");
const copy = t => { const b = btn("Copier", async () => { await navigator.clipboard.writeText(t); b.textContent = "Copié"; setTimeout(() => (b.textContent = "Copier"), 1500); }, "text"); return b; };
function bubble(m, i) {
  const said = m.role === "user" ? plain(m.content, asCode(m)) : md(m.content, asCode(m));
  if (m.role === "user") return el("div", { class: "turn me" }, (m.files || []).map(f => f.image ? el("img", { class: "pic", src: f.image, alt: f.name }) : el("details", {}, el("summary", {}, f.name), el("pre", { class: "log", tabIndex: 0 }, f.text))), m.content && el("p", {}, said.nodes),
    !runs.has(C.id) && el("div", { class: "under" }, copy(m.content), said.math && swap(m, i), btn("Modifier", async () => { editing = i; files = [...(m.files || [])]; $("q").value = m.content; drawFiles(); chatState(); $("q").focus(); }, "text")));
  const run = runs.get(C.id), live = run?.m === m, last = i === C.messages.length - 1;
  return el("div", { class: "turn" }, m.think && el("details", { class: "think", open: live && !m.content }, el("summary", {}, live && !m.content ? "Réfléchit…" : "Réflexion"), el("div", {}, plain(m.think, asCode(m)).nodes)),
    el("div", { class: "md" }, said.nodes), m.error && el("p", { class: "no" }, m.error),
    live ? el("p", { class: "soft wait" }, run.say) : el("div", { class: "under" }, m.cut && last && btn("Continuer la réponse", async () => { post("Continue exactement là où tu t'es arrêté."); }), m.content && copy(m.content), said.math && swap(m, i), last && !run && btn(m.error ? "Réessayer" : "Refaire", async () => { C.messages.splice(i); go(C); }, "text"), el("small", {}, note(m), m.cut && (m.n ? " · " : "") + "coupée par la limite de longueur")));
}
function drawTalk() {
  $("c-title").textContent = C.title || "Nouvelle discussion";
  $("setup").disabled = runs.has(C.id);
  if (!C.messages.length) {
    const none = !ready().length;
    $("talk").replaceChildren(el("div", { class: "start" }, el("h2", {}, none ? "Aucun modèle prêt" : `Discutez avec ${C.model}`), el("p", { class: "soft" }, none ? "Téléchargez un modèle pour commencer. COLOSSE peut choisir celui qui convient à cette machine." : "Le calcul se fait sur cette machine : vos messages n'en sortent pas. Le premier message charge le modèle, ce qui peut prendre une minute."), none && el("a", { class: "btn main", href: "#modeles" }, "Choisir un modèle")));
    return;
  }
  $("talk").replaceChildren(...C.messages.flatMap((m, i) => [i > 0 && i === C.from && el("p", { class: "cutline" }, "Trop long pour la mémoire du modèle : il ne relit plus ce qui précède."), bubble(m, i)].filter(Boolean)));
  if (stick) $("talk").scrollTop = $("talk").scrollHeight;
}
$("talk").onscroll = () => { const t = $("talk"); stick = t.scrollHeight - t.scrollTop - t.clientHeight < 60; };
/** Redessine la réponse en cours, au plus dix fois par seconde. */
function live(run) {
  if (run.timer) return;
  run.timer = setTimeout(() => { run.timer = 0; if (C !== run.c || runs.get(C.id) !== run) return; const l = $("talk").lastElementChild, open = l?.querySelector(".think")?.open, i = C.messages.length - 1, b = bubble(run.m, i), d = b.querySelector(".think"); if (d && open !== undefined) d.open = open && !(run.m.content && !run.folded); if (run.m.content) run.folded = true; l?.replaceWith(b); if (stick) $("talk").scrollTop = $("talk").scrollHeight; }, 100);
}

// ---- Fichiers joints ----
const MAX = 1 << 20, SIDE = 1600;
const isImage = f => /^image\//.test(f.type) || /\.(heic|heif|avif|webp|png|jpe?g|gif|bmp)$/i.test(f.name);
/** Une image est réduite et réécrite : plus rapide à lire, et sans le lieu ni la date de la photo. */
async function picture(f) {
  const b = await createImageBitmap(f), k = Math.min(1, SIDE / Math.max(b.width, b.height)), c = el("canvas", { width: Math.max(1, Math.round(b.width * k)), height: Math.max(1, Math.round(b.height * k)) }), g = c.getContext("2d");
  g.fillStyle = "#fff"; g.fillRect(0, 0, c.width, c.height); g.imageSmoothingQuality = "high"; g.drawImage(b, 0, 0, c.width, c.height); b.close();
  return c.toDataURL("image/jpeg", .9);
}
async function add(list) {
  alertBox(""); const bad = [];
  for (const f of list) {
    if (isImage(f)) { try { files.push({ name: f.name || "image", image: await picture(f) }); } catch { bad.push(`${f.name} est une image que ce navigateur ne sait pas ouvrir : enregistrez-la en JPEG ou en PNG`); } continue; }
    if (f.size > MAX) { bad.push(`${f.name} dépasse 1 Mo`); continue; }
    let t; try { t = new TextDecoder("utf-8", { fatal: true }).decode(await f.arrayBuffer()); } catch { t = "\0"; }
    if (t.includes("\0")) bad.push(`${f.name} n'est pas un fichier texte`); else files.push({ name: f.name, text: t });
  }
  if (bad.length) alertBox(bad.join(". ") + ". COLOSSE lit le texte, le code, les tableaux CSV et les images, pas encore les PDF.");
  drawFiles(); chatState(); if (files.some(f => f.image)) look();
}
function drawFiles() { $("editing").hidden = editing < 0; $("files").replaceChildren(...files.map((f, i) => el("li", {}, f.image && el("img", { src: f.image, alt: "" }), f.name, el("button", { type: "button", class: "x", ariaLabel: `Retirer ${f.name}`, onclick: () => { files.splice(i, 1); drawFiles(); chatState(); } }, "×")))); }
$("attach").onclick = () => $("pick").click();
$("attach-img").onclick = () => $("pick-img").click();
$("pick").onchange = $("pick-img").onchange = async e => { await add([...e.target.files]); e.target.value = ""; };
$("room").ondragover = e => e.preventDefault();
$("room").ondrop = e => { e.preventDefault(); if (e.dataTransfer.files.length && !$("q").disabled) add([...e.dataTransfer.files]); };
$("q").onpaste = e => { if (e.clipboardData.files.length) { e.preventDefault(); add([...e.clipboardData.files]); } };
$("unedit").onclick = () => { editing = -1; files = []; $("q").value = ""; drawFiles(); chatState(); };

// ---- Envoi ----
const full = m => { const fence = t => { let f = "```"; while (t.includes(f)) f += "`"; return f; }; return [...(m.files || []).map(f => f.image ? `[Image : ${f.name}]` : `Fichier « ${f.name} » :\n${fence(f.text)}\n${f.text}\n${fence(f.text)}`), m.content].filter(Boolean).join("\n\n"); };
// Une image compte pour environ deux mille jetons.
const weight = m => full(m).length + 6000 * (m.files || []).filter(f => f.image).length;
/** Le message tel que le modèle le reçoit : images à part, si le modèle sait les lire. */
function sent(m, sees) {
  const pics = (m.files || []).filter(f => f.image); if (!pics.length || !sees) return full(m);
  const text = full({ ...m, files: m.files.filter(f => !f.image) });
  return [...pics.map(f => ({ type: "image_url", image_url: { url: f.image } })), ...(text ? [{ type: "text", text }] : [])];
}
$("q").onkeydown = e => { if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); if (!runs.has(C.id)) $("ask").requestSubmit(); } };
$("ask").onsubmit = e => {
  e.preventDefault();
  const run = runs.get(C.id); if (run) { run.ctl.abort(); return; }
  const text = $("q").value.trim(); if (!text && !files.length || !C.model || $("send").disabled) return;
  if (editing >= 0) { C.messages.splice(editing); C.from = Math.min(C.from, Math.max(0, editing - 1)); }
  const f = files; $("q").value = ""; files = []; editing = -1; drawFiles(); post(text, f);
};
function post(text, f = []) {
  C.id ||= newID(); C.title ||= (text || f[0].name).replace(/\s+/g, " ").slice(0, 60);
  C.messages.push({ role: "user", content: text, ...(f.length ? { files: f } : {}) }); go(C);
}
async function go(c) {
  const m = { role: "assistant", content: "", think: "", model: c.model }, run = { c, m, ctl: new AbortController(), say: "Le modèle se prépare…" };
  c.messages.push(m); runs.set(c.id, run); stick = true; alertBox(""); if (c.from >= c.messages.length - 1) c.from = 0;
  drawTalk(); chatState(); $("said").textContent = "";
  const keep = () => save({ ...c, messages: c.messages.filter(x => x !== m || m.content || m.think || m.error) });
  keep(); const t0 = Date.now(); let ticks = 0;
  const timer = setInterval(() => {
    if (!run.began) { const x = app.S?.models.find(x => x.id === m.model); run.say = `${app.S?.say || (x?.loaded ? "Le modèle lit la discussion" + (run.read || "") : "Le modèle se prépare")}… ${Math.round((Date.now() - t0) / 1000)} s`; live(run); }
    if (++ticks % 15 === 0 && m.content && !run.gone) keep();
  }, 1000);
  try {
    for (let tries = 0; ; tries++) {
      try { await answer(run); break; } catch (x) {
        if (!x.over || tries > 5) throw x;
        // Discussion trop longue : oublier les plus anciens messages, d'un coup assez pour quelques échanges.
        const past = c.messages.slice(c.from, -1), size = past.reduce((n, y) => n + weight(y), 0); let drop = size * (1 - x.over[1] * .6 / x.over[0]), i = c.from;
        while (drop > 0 && i < c.messages.length - 2) drop -= weight(c.messages[i++]);
        while (i < c.messages.length - 2 && c.messages[i].role !== "user") i++;
        if (i === c.from || c.messages[i].role !== "user") throw new Error(`Message trop long : ${x.over[0].toLocaleString("fr-FR")} jetons, et ce modèle en lit ${x.over[1].toLocaleString("fr-FR")} au plus. Raccourcissez-le, ou augmentez le contexte dans Modèles.`);
        c.from = i;
      }
    }
    if (!m.content && !m.cut) m.error = "Le modèle n'a rien répondu.";
  } catch (x) { if (run.ctl.signal.aborted) m.stopped = true; else m.error = x.message; }
  clearInterval(timer); clearTimeout(run.timer); runs.delete(c.id);
  if (!run.gone) await keep(); // supprimée entre-temps : ne pas la recréer
  if (C === c) { drawTalk(); $("said").textContent = m.error || "Réponse terminée."; }
  chatState(); drawList();
}
const clash = e => { const x = new Error(e.message); if (e.type === "exceed_context_size_error" && e.n_ctx) x.over = [e.n_prompt_tokens, e.n_ctx]; return x; };
async function answer(run) {
  const { c, m } = run;
  const sees = app.S?.models.find(x => x.id === c.model)?.images.status === "pret";
  const past = c.messages.slice(c.from, -1).filter(x => x.role === "user" || x.content).map(x => ({ role: x.role, content: sent(x, sees) }));
  const body = { model: c.model, stream: true, return_progress: true, messages: [...(c.system ? [{ role: "system", content: c.system }] : []), ...past], ...(c.temp ? { temperature: +c.temp } : {}), ...(c.max ? { max_tokens: +c.max } : {}), ...(c.think ? { reasoning_effort: c.think } : {}) };
  const r = await fetch("/v1/chat/completions", { method: "POST", signal: run.ctl.signal, headers: { "Content-Type": "application/json", ...(key ? { Authorization: "Bearer " + key } : {}) }, body: JSON.stringify(body) }).catch(x => { throw run.ctl.signal.aborted ? x : new Error("COLOSSE ne répond plus. Relancez-le."); });
  if (!r.ok) { const e = (await r.json().catch(() => ({}))).error; throw e ? clash(e) : new Error(`Erreur ${r.status}`); }
  const rd = r.body.pipeThrough(new TextDecoderStream()).getReader(); let buf = "", n = 0, end = false;
  for (;;) {
    const { done, value } = await rd.read(); if (done) break;
    buf += value; const parts = buf.split("\n\n"); buf = parts.pop();
    for (const p of parts) {
      if (!p.startsWith("data:")) continue;
      const d = p.slice(5).trim(); if (d === "[DONE]") { end = true; continue; }
      const v = JSON.parse(d); if (v.error) throw clash(v.error);
      const g = v.prompt_progress, x = v.choices?.[0], y = x?.delta || {};
      if (g && !n) run.read = ` : ${Math.round((g.processed - g.cache) / Math.max(1, g.total - g.cache) * 100)} %`;
      if (y.reasoning_content) { m.think += y.reasoning_content; n++; }
      if (y.content) { m.content += y.content; n++; }
      if (n) { run.began = true; run.say = `${n} jetons`; }
      if (x?.finish_reason) { end = true; if (x.finish_reason === "length") m.cut = true; }
      if (v.timings?.predicted_n) { m.n = v.timings.predicted_n; m.speed = v.timings.predicted_per_second; }
      live(run);
    }
  }
  if (!end) throw new Error("La réponse s'est interrompue.");
}

// ---- Réglages ----
$("setup").onclick = () => {
  for (const k of ["title", "system", "think", "temp", "max"]) $("o-" + k).value = C[k];
  $("export").hidden = !C.messages.length;
  const d = $("opts"); d.returnValue = ""; d.onclose = () => { if (d.returnValue !== "ok") return; for (const k of ["title", "system", "think", "temp", "max"]) C[k] = $("o-" + k).value.trim(); drawTalk(); if (C.id) save(C); }; d.showModal();
};
$("export").onclick = () => {
  const t = `# ${C.title}\n\n` + C.messages.map(m => `## ${m.role === "user" ? "Vous" : m.model}\n\n${full(m)}`).join("\n\n") + "\n";
  const u = URL.createObjectURL(new Blob([t], { type: "text/markdown" })); el("a", { href: u, download: (C.title.replace(/[^\p{L}\p{N} _-]/gu, "").trim() || "discussion") + ".md" }).click(); setTimeout(() => URL.revokeObjectURL(u), 1000);
};
addEventListener("beforeunload", e => { if (runs.size) e.preventDefault(); });

drawList(); drawTalk();
api("GET", "/api/chats").then(l => { heads = l; drawList(); }).catch(e => alertBox(e.message));

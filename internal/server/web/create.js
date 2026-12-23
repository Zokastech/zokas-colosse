// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0
import { $, el, go, dec, api, key, alertBox, btn, sure, app, makeRoom } from "./lib.js";

let V, from = "", drawnM = "", drawnI = "", drawnF = "", said = "";
const urls = new Map(); // création -> promesse d'une adresse locale
const remember = (k, v) => { try { if (v === undefined) return localStorage.getItem(k) || ""; localStorage.setItem(k, v); } catch { /* stockage refusé */ } return ""; };
const maker = id => V.makers.find(m => m.id === id);
const ready = () => V.makers.filter(m => m.status === "pret");
const time = s => s < 50 ? `${Math.max(5, Math.round(s / 5) * 5)} secondes` : s < 5400 ? `${Math.max(1, Math.round(s / 60))} min` : `${dec(s / 3600)} h`;

/** Le fichier passe par fetch : une image ne sait pas présenter la clé d'accès. */
async function blob(id, q = "") {
  const r = await fetch(`/api/create/items/${id}/file${q}`, { headers: key ? { Authorization: "Bearer " + key } : {} });
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error?.message || `Erreur ${r.status}`);
  return r.blob();
}
const url = id => { if (!urls.has(id)) { const p = blob(id).then(b => URL.createObjectURL(b)); p.catch(() => urls.delete(id)); urls.set(id, p); } return urls.get(id); };
const media = (c, big) => {
  const e = c.kind === "video" ? el("video", { muted: true, loop: true, playsInline: true, controls: !!big, autoplay: !!big, preload: "metadata" }) : el("img", { alt: big ? c.prompt : "", loading: "lazy" });
  e.width = c.w; e.height = c.h; e.style.aspectRatio = `${c.w}/${c.h}`;
  url(c.id).then(u => { e.src = u; }).catch(() => {});
  return e;
};

// ---- Demander ----
const picked = () => maker($("g-model").value);
const shape = () => { const m = picked(), l = m ? V.shapes[m.kind] : []; return l.find(s => s.label === $("g-shape").value && s.draft === ($("g-size").value === "1")) || l[0]; };
function form() {
  const l = ready();
  const usable = l.filter(m => !m.only).length || from;
  $("make").hidden = !usable; $("g-none").hidden = !!usable;
  if (!usable) return;
  const src = from && V.items.find(c => c.id === from), ok = l.filter(m => src ? m.from : !m.only);
  if (from && !src) from = "";
  const sig = JSON.stringify([ok.map(m => [m.id, m.rate]), from]);
  if (sig !== drawnF) {
    drawnF = sig;
    const old = $("g-model").value || remember("createur");
    $("g-model").replaceChildren(...[["image", "Images"], ["video", "Vidéos"]].map(([k, t]) => { const o = ok.filter(m => m.kind === k); return o.length ? el("optgroup", { label: t }, o.map(m => el("option", { value: m.id }, m.name))) : ""; }).filter(Boolean));
    if (ok.some(m => m.id === old)) $("g-model").value = old;
    $("origin").hidden = !src;
    if (src) $("origin").replaceChildren(media(src), el("p", {}, "Point de départ. Décrivez ce qui change, ou ce qui bouge."), btn("Retirer", async () => { from = ""; form(); }, "text"));
    shapes();
  }
}
function shapes() {
  const m = picked(); if (!m) return;
  const old = $("g-shape").value, names = [...new Set(V.shapes[m.kind].map(s => s.label))];
  $("g-shape").replaceChildren(...names.map(n => el("option", {}, n)));
  if (names.includes(old)) $("g-shape").value = old;
  $("g-sec-l").hidden = m.kind !== "video";
  $("g-go").textContent = m.kind === "video" ? "Créer la vidéo" : "Créer l'image";
  info();
}
function info() {
  const m = picked(), s = shape(); if (!m || !s) return;
  const n = +$("g-n").value, sec = +$("g-sec").value;
  const frames = m.kind === "video" ? Math.ceil(sec * m.fps / m.every) * m.every + 1 : 1;
  const est = m.rate * s.w * s.h * frames / 1e6 * n;
  $("g-info").textContent = `${s.w} × ${s.h} points. ${est ? `Environ ${time(est)} sur cette machine.` : "La durée sera connue après un premier essai."}`;
}
for (const id of ["g-shape", "g-size", "g-sec", "g-n"]) $(id).onchange = info;
$("g-model").onchange = () => { remember("createur", $("g-model").value); shapes(); };
$("g-prompt").onkeydown = e => { if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) { e.preventDefault(); $("make").requestSubmit(); } };
$("make").onsubmit = async e => {
  e.preventDefault(); alertBox("");
  const m = picked(), s = shape(); if (!m) return;
  if (!$("g-prompt").value.trim()) { $("g-prompt").focus(); return; }
  $("g-go").disabled = true;
  try { await api("POST", "/api/create", { model: m.id, prompt: $("g-prompt").value, from, w: s.w, h: s.h, seconds: +$("g-sec").value, count: +$("g-n").value }); await tick(); $("t-made").scrollIntoView({ behavior: "smooth", block: "start" }); }
  catch (x) { alertBox(x.message); scrollTo(0, 0); } finally { $("g-go").disabled = false; }
};
function start(c, kind) {
  const l = ready().filter(m => m.from && m.kind === kind);
  from = c.id; drawnF = ""; form(); $("g-model").value = l[0].id; shapes();
  const fit = V.shapes[kind].filter(s => !s.draft).sort((a, b) => Math.abs(a.w / a.h - c.w / c.h) - Math.abs(b.w / b.h - c.w / c.h))[0];
  $("g-shape").value = fit.label; $("g-prompt").value = ""; $("g-n").value = "1"; info(); $("view").close(); $("g-prompt").focus();
}

// ---- Créations ----
const STAGE = { chargement: "Chargement du modèle", reprise: "Seconde tentative, plus sûre", preparing: "Préparation", loading: "Lecture du modèle sur le disque", tiling: "Mise en couleurs", conditioning: "Lecture de la description", sampling: "Dessin", vae_encode: "Lecture de l'image de départ", vae_decode: "Mise en couleurs", audio_decode: "Son", encoding: "Enregistrement", waiting: "Préparation", queued: "Préparation" };
function card(c) {
  const act = (l, f, cls = "text") => { const b = btn(l, async () => { await f(); await tick(); }, cls); b.dataset.k = c.id + l; return b; };
  if (c.status === "pret") { const b = el("button", { class: "made", type: "button", ariaLabel: `Ouvrir : ${c.prompt.slice(0, 120)}`, onclick: () => show(c) }, media(c)); b.dataset.k = c.id; const v = b.querySelector("video"); if (v) { b.onpointerenter = b.onfocus = () => v.play().catch(() => {}); b.onpointerleave = b.onblur = () => v.pause(); } return el("li", {}, b, el("p", { class: "cut" }, c.prompt)); }
  const busy = c.status === "en_cours", kids = [el("p", { class: "cut" }, c.prompt)];
  if (busy) {
    const wait = V.say && !c.started ? V.say : STAGE[c.stage] || "Préparation";
    const p = ["sampling", "loading"].includes(c.stage) && c.steps ? c.step / c.steps * 90 : ["vae_decode", "tiling", "audio_decode", "encoding"].includes(c.stage) ? 93 : 2;
    const left = c.guess && c.started ? c.guess - (Date.now() - c.started) / 1000 : 0;
    kids.unshift(el("p", {}, el("strong", {}, wait), c.stage === "sampling" && ` ${c.step} sur ${c.steps}`), el("div", { class: "bar", role: "progressbar", ariaLabel: "Avancement", ariaValuenow: Math.round(p) }, el("i", { style: `width:${p}%` })), left > 3 && el("p", { class: "soft" }, `Encore ${time(left)} environ`));
  } else kids.unshift(el("p", { class: c.status === "erreur" ? "no" : "soft" }, c.status === "attente" ? "En attente" : c.error || "Arrêtée"));
  kids.push(el("div", {}, busy || c.status === "attente" ? act("Arrêter", () => api("POST", `/api/create/items/${c.id}/cancel`), "") : act("Retirer", () => api("DELETE", `/api/create/items/${c.id}`), "")));
  return el("li", { class: "doing", style: `min-height:${Math.min(300, Math.round(210 * c.h / c.w))}px` }, kids);
}
function save(b, name) { const a = el("a", { href: URL.createObjectURL(b), download: name }); a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 60000); }
function show(c) {
  const m = maker(c.model), can = k => ready().some(x => x.from && x.kind === k), name = "colosse-" + c.id.slice(-8);
  $("v-media").replaceChildren(media(c, true)); $("v-prompt").textContent = c.prompt;
  $("v-facts").textContent = `${m?.name || c.model}, ${c.w} × ${c.h}${c.seconds ? `, ${c.seconds} s` : ""}, créée en ${time(c.took)}, tirage ${c.seed}`;
  const again = async () => { $("g-prompt").value = c.prompt; from = ""; drawnF = ""; form(); if (ready().some(x => x.id === c.model)) $("g-model").value = c.model; shapes(); const s = V.shapes[c.kind].find(s => s.w === c.w && s.h === c.h); if (s) { $("g-shape").value = s.label; $("g-size").value = s.draft ? "1" : "0"; } info(); $("view").close(); $("g-prompt").focus(); };
  $("v-acts").replaceChildren(...[
    c.kind === "image" ? btn("Télécharger", async () => save(await blob(c.id), name + ".png"), "main") : V.mp4 ? btn("Télécharger en MP4", async () => { try { save(await blob(c.id, "?format=mp4"), name + ".mp4"); } catch (e) { $("view").close(); throw e; } }, "main") : btn("Télécharger", async () => save(await blob(c.id), name + ".webm"), "main"),
    c.kind === "image" && can("video") && btn("Animer", async () => start(c, "video")),
    c.kind === "image" && can("image") && btn("Modifier", async () => start(c, "image")),
    btn("Reprendre la description", again),
    btn("Supprimer", async () => { $("view").close(); if (await sure("Supprimer cette création ?", "Elle est effacée de cette machine et ne pourra pas être retrouvée.", "Supprimer")) { await api("DELETE", `/api/create/items/${c.id}`); urls.get(c.id)?.then(URL.revokeObjectURL); urls.delete(c.id); await tick(); } }, "text"),
    el("button", { class: "btn", value: "ok" }, "Fermer")].filter(Boolean));
  if (c.kind === "video" && !V.mp4) $("v-facts").textContent += ". Au format WebM, lu par les navigateurs. Installez ffmpeg pour obtenir un MP4.";
  $("view").onclose = () => $("v-media").replaceChildren(); // la vidéo s'arrête
  $("view").showModal();
}

// ---- Modèles ----
const STATUS = { attente: "En attente du téléchargement précédent", telechargement: "Téléchargement", verification: "Vérification de l'empreinte", pause: "En pause", erreur: "Interrompu" };
function model(m) {
  const act = (l, f, c) => { const b = btn(l, async () => { await f(); await tick(); }, c, { ariaLabel: `${l} ${m.name}` }); b.dataset.k = m.id + l; return b; };
  const p = "/api/create/models/" + m.id, busy = ["attente", "telechargement", "verification"].includes(m.status), acts = [];
  const add = async () => { if (!m.limits || await sure(`Télécharger ${m.name} ?`, `Licence ${m.license}. ${m.limits}`, "Télécharger", "main")) await api("POST", p); };
  if (m.status === "absent") { if (m.fits) acts.push(m.missing ? makeRoom() : act("Télécharger", add, m.best ? "main" : "")); }
  else {
    if (busy) acts.push(act("Mettre en pause", () => api("POST", p + "/pause")));
    else if (m.status !== "pret") acts.push(act("Reprendre", () => api("POST", p), "main"));
    acts.push(act("Supprimer", async () => { if (await sure(`Supprimer ${m.name} ?`, `Jusqu'à ${go(m.done)} sont libérés. Ses fichiers sont effacés du disque, sauf ceux dont un autre modèle se sert. Vos créations sont gardées.`, "Supprimer")) await api("DELETE", p); }, "text"));
  }
  const left = m.bytes > 1e5 ? (m.size - m.done) / m.bytes : 0;
  const lic = el("a", { href: m.license_url, target: "_blank", rel: "noreferrer" }, m.license);
  return el("li", {}, el("div", { class: "item" }, el("div", {}, el("h3", {}, m.name),
    el("p", { class: "soft" }, m.what),
    m.status === "absent" ? el("p", {}, m.fits ? el("span", { class: m.best ? "ok" : "" }, m.best ? "Conseillé pour cette machine. " : "") : el("span", { class: "no" }, "Trop lourd pour cette machine. "), `${go(m.size)} à télécharger${m.fits && !m.disk ? `, ${go(m.need)} de mémoire pendant le calcul` : ""}.`)
      : m.status === "pret" ? el("p", {}, el("span", { class: m.loaded ? "ok" : "soft" }, m.loaded ? "Chargé" : "Prêt"), ` · ${go(m.size)} sur le disque`)
        : el("div", {}, el("div", { class: "bar", role: "progressbar", ariaLabel: "Téléchargement", ariaValuenow: Math.floor(m.done / m.size * 100) }, el("i", { style: `width:${Math.min(100, m.done / m.size * 100)}%` })), el("p", { class: "soft" }, `${STATUS[m.status]} : ${go(m.done)} sur ${go(m.size)}${left && m.status === "telechargement" ? `, encore ${time(left)}` : ""}`), m.error && el("p", { class: "no" }, m.error)),
    m.disk && m.fits && el("p", { class: "soft" }, `Plus gros que la mémoire : le disque en prend la suite. Le modèle est lu par tranches à chaque étape${m.reading ? `, soit environ ${time(m.reading)} de lecture en tout. Le calcul s'y ajoute, et dure bien plus longtemps` : ""}.`),
    m.missing > 0 && m.fits && ["absent", "pause", "erreur"].includes(m.status) && el("p", { class: "no" }, `Il faut ${go(m.missing + V.free)} libres pour l'installer. Il reste ${go(V.free)} : il manque ${go(m.missing)}.`),
    el("p", { class: "soft" }, "Licence ", lic, m.limits && `. ${m.limits}`)),
    el("div", { class: "acts" }, acts)));
}

function draw() {
  const now = V.items.find(c => c.status === "en_cours"); app.busy = !!now;
  form();
  const focus = document.activeElement?.dataset?.k;
  const sm = JSON.stringify([V.makers, V.makers.some(m => m.missing) && Math.round(V.free / 1e8)]);
  if (sm !== drawnM) { drawnM = sm; for (const k of ["image", "video"]) $("g-" + k).replaceChildren(...V.makers.filter(m => m.kind === k).map(model)); }
  const si = JSON.stringify([V.items, V.say, now?.guess && Math.floor(Date.now() / 5000)]);
  if (si !== drawnI) {
    drawnI = si; $("g-made").hidden = !V.items.length;
    // Une carte terminée ne bouge plus : la garder évite de recharger son image.
    const have = new Map([...$("g-items").children].map(e => [e.dataset.id, e]));
    $("g-items").replaceChildren(...V.items.map(c => { const o = have.get(c.id); if (o && o.dataset.s === "pret") return o; const e = card(c); e.dataset.id = c.id; e.dataset.s = c.status; return e; }));
  }
  if (focus && document.activeElement === document.body) document.querySelector(`[data-k="${CSS.escape(focus)}"]`)?.focus();
  const done = V.items.filter(c => c.status === "pret").length + "";
  if (said && said !== done && +done > +said) $("g-said").textContent = "Création terminée."; said = done;
  if (!$("g-engine").firstChild || $("g-engine").dataset.v !== V.engine + V.say) {
    $("g-engine").dataset.v = V.engine + V.say;
    $("g-engine").replaceChildren(V.own ? "Moteur personnel." : V.engine ? `Moteur stable-diffusion.cpp, version ${V.engine}. ` : "Le moteur stable-diffusion.cpp est installé à la première création.", ...(V.engine ? [btn("Mettre à jour", async () => { await api("POST", "/api/create/engine"); await tick(); }, "text")] : []));
  }
}
async function tick() { V = await api("GET", "/api/create"); draw(); }
async function loop() { const here = !$("p-create").hidden; if (here || !V || app.busy) try { await tick(); } catch (e) { if (here) alertBox(e.message); } setTimeout(loop, document.hidden ? 5000 : 1000); }
addEventListener("hashchange", () => { if (location.hash === "#creer") tick().catch(e => alertBox(e.message)); });
loop();

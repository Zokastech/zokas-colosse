// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0
export const $ = id => document.getElementById(id);
/** Crée un élément ; le texte n'est jamais interprété comme du HTML. */
export const el = (tag, props = {}, ...kids) => { const e = document.createElement(tag); for (const [k, v] of Object.entries(props)) { if (k === "class") e.className = v; else if (k === "style") e.style.cssText = v; else if (k.startsWith("aria")) e.setAttribute(k.replace(/[A-Z]/, c => "-" + c.toLowerCase()), v); else e[k] = v; } e.append(...kids.flat(2).filter(k => k != null && k !== false)); return e; };
export const go = n => (n >= 1e10 ? Math.round(n / 1e9) : (n / 1e9).toLocaleString("fr-FR", { maximumFractionDigits: 1 })) + " Go";
export const dec = n => n.toLocaleString("fr-FR", { maximumFractionDigits: n < 10 ? 1 : 0 });

export let key = ""; try { key = sessionStorage.getItem("cle") || ""; } catch { /* stockage refusé */ }
export async function api(method, path, body) {
  const r = await fetch(path, { method, headers: { "X-Colosse": "1", ...(body ? { "Content-Type": "application/json" } : {}), ...(key ? { Authorization: "Bearer " + key } : {}) }, body: body && JSON.stringify(body) }).catch(() => { throw new Error("COLOSSE ne répond plus. Relancez-le."); });
  if (r.status === 401) { await askKey(); return api(method, path, body); }
  const v = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(v.error?.message || `Erreur ${r.status}`);
  return v;
}
let asking;
export const askKey = () => asking ??= new Promise(ok => { const d = $("ask-key"); d.onclose = () => { key = $("key").value.trim(); try { sessionStorage.setItem("cle", key); } catch { /* idem */ } asking = undefined; ok(); }; d.showModal(); });
export const alertBox = m => { $("alert").textContent = m || ""; $("alert").hidden = !m; };
/** Bouton qui montre qu'il travaille, et affiche l'erreur s'il échoue. */
export const btn = (label, run, cls = "", more = {}) => el("button", { class: "btn " + cls, type: "button", ...more, onclick: async e => { const b = e.currentTarget; b.disabled = true; alertBox(""); try { await run(); } catch (x) { alertBox(x.message); } finally { b.disabled = false; } } }, label);
export const sure = (title, text, yes, cls = "bad") => new Promise(ok => { $("sure-y").className = "btn " + cls; $("sure-t").textContent = title; $("sure-p").textContent = text; $("sure-y").textContent = yes; const d = $("sure"); d.returnValue = ""; d.onclose = () => ok(d.returnValue === "yes"); d.showModal(); });

/** Mène à la liste de ce qui occupe le disque. */
export const makeRoom = () => btn("Libérer de l'espace", async () => { location.hash = "modeles"; await app.space(); $("t-space").scrollIntoView({ behavior: "smooth", block: "start" }); $("t-space").focus({ preventScroll: true }); });

/** L'état commun, rafraîchi en continu par app.js. */
export const app = { S: null, tick: async () => {}, say: "", busy: false, space: async () => {} };
export const speed = (p, v) => v ? `${dec(v)} jeton${v >= 2 ? "s" : ""} par seconde mesuré${v >= 2 ? "s" : ""}` : p.mode === "memoire" ? "Pleine vitesse" : p.min_speed ? `Au moins ${dec(p.min_speed)} jeton${p.min_speed >= 2 ? "s" : ""} par seconde estimé${p.min_speed >= 2 ? "s" : ""}` : "Vitesse inconnue";

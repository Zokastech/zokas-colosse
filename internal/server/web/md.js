// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0
import { el } from "./lib.js";

// Mise en forme du texte d'un modèle. Tout passe par des nœuds de texte : rien
// n'est jamais interprété comme du HTML, et seuls les liens web sont cliquables.
//
// Les formules passent par KaTeX. raw à vrai montre leur code LaTeX à la place.
let raw = false, seen = 0;
// $…$ suit la règle de Pandoc : pas d'espace à l'intérieur des dollars, pas de
// chiffre après. « 5 $ et 10 $ » reste donc un prix.
const TEX = String.raw`\$\$((?:\\[\s\S]|[^$\\])+?)\$\$|\\\[([\s\S]+?)\\\]|\\\(([\s\S]+?)\\\)|(?<![\\$\w])\$(?![\s$])((?:\\[^\n]|[^$\\\n]|\n(?!\n))*?(?<!\s))\$(?![\d$])`;
const cache = new Map();
/** Rend une formule, ou son code si elle est illisible ou si la personne préfère. */
function math(src, tex, display) {
  seen++;
  const code = why => el(display ? "pre" : "code", { class: "tex" + (display ? " wide" : ""), ...(display ? { tabIndex: 0 } : {}), ...(why ? { title: "Formule illisible : " + why } : {}) }, src);
  if (raw || !window.katex) return code();
  const k = +display + tex;
  if (!cache.has(k)) {
    if (cache.size > 2000) cache.clear();
    const box = el("span", { class: display ? "eq" : "", ...(display ? { tabIndex: 0 } : {}) });
    try { window.katex.render(tex, box, { displayMode: display, trust: false, strict: "ignore", maxExpand: 500, maxSize: 30 }); cache.set(k, box); } catch (e) { cache.set(k, String(e.message).replace(/^KaTeX parse error: /, "")); }
  }
  const v = cache.get(k);
  return typeof v === "string" ? code(v) : v.cloneNode(true);
}
const INLINE = new RegExp(TEX + "|" + /(`+)([\s\S]*?[^`])\5(?!`)|\*\*(?=\S)([\s\S]*?\S)\*\*|__(?=\S)([\s\S]*?\S)__(?!\w)|(?<![\w*])\*(?=[^\s*])([^*\n]*[^\s*])\*(?![\w*])|(?<!\w)_(?=[^\s_])([^_\n]*[^\s_])_(?!\w)|~~(?=\S)([\s\S]*?\S)~~|!?\[([^\]\n]+)\]\((https?:\/\/[^\s)]+)\)|(https?:\/\/[^\s<>()[\]"'`]+[^\s<>()[\]"'`.,;:!?»])|\\([\\`*_{}[\]#+.!|$~>-])/.source), ONLY = new RegExp(TEX);
const link = (t, u) => el("a", { href: u, target: "_blank", rel: "noopener noreferrer" }, t);
function inline(s) {
  const out = [];
  for (let m; (m = INLINE.exec(s));) {
    if (m.index) out.push(s.slice(0, m.index));
    const f = m[1] ?? m[2] ?? m[3] ?? m[4];
    out.push(f != null ? math(m[0], f, m[1] != null || m[2] != null) : m[6] != null ? el("code", {}, m[6].trim()) : m[7] ?? m[8] ? el("strong", {}, inline(m[7] ?? m[8])) : m[9] ?? m[10] ? el("em", {}, inline(m[9] ?? m[10])) : m[11] ? el("s", {}, inline(m[11])) : m[12] ? link(m[12], m[13]) : m[14] ? link(m[14], m[14]) : m[15]);
    s = s.slice(m.index + m[0].length);
  }
  if (s) out.push(s);
  return out;
}
function code(lang, text) {
  const b = el("button", { class: "btn text", type: "button", onclick: async () => { try { await navigator.clipboard.writeText(text); b.textContent = "Copié"; } catch { b.textContent = "Copie refusée"; } setTimeout(() => (b.textContent = "Copier"), 1500); } }, "Copier");
  return el("div", { class: "code" }, el("div", {}, el("span", {}, lang || "Texte"), b), el("pre", { tabIndex: 0 }, el("code", {}, text)));
}
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])\s+(.*)$/, FENCE = /^\s*(`{3,}|~{3,})\s*([^\s`]*)[^`]*$/;
/** Découpe une ligne de tableau ; une barre dans une formule ou du code n'en est pas une. */
const cells = l => { const out = [""]; let t = l.trim().replace(/^\|/, "").replace(/(?<!\\)\|$/, ""); const skip = new RegExp("^(?:" + TEX.replace("(?<![\\\\$\\w])", "") + "|`[^`]*`)"); while (t) { const m = /[$\\`]/.test(t[0]) && skip.exec(t), n = m ? m[0] : t.startsWith("\\|") ? "\\|" : t[0]; if (n === "|") out.push(""); else out[out.length - 1] += m ? n : n === "\\|" ? "|" : n; t = t.slice(n.length); } return out.map(c => c.trim()); };
const SEP = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
/** Met en forme un texte. Rend les nœuds, et dit si une formule s'y trouve. */
export function md(src, asCode) { raw = asCode; seen = 0; const nodes = body(src); return { nodes, math: seen > 0 }; }
/** Un message de la personne : son texte tel quel, seules les formules changent. */
export function plain(src, asCode) {
  raw = asCode; seen = 0; const out = [];
  for (let m; (m = ONLY.exec(src));) { if (m.index) out.push(src.slice(0, m.index)); out.push(math(m[0], m[1] ?? m[2] ?? m[3] ?? m[4], m[1] != null || m[2] != null)); src = src.slice(m.index + m[0].length); }
  if (src) out.push(src);
  return { nodes: out, math: seen > 0 };
}
const OPEN = /^\s*(\$\$|\\\[|\\begin\{((?:equation|align|gather|alignat|multline|eqnarray|cases|[pbvBV]?matrix)\*?)\})/;
/** Une formule sur plusieurs lignes : rend [nœud, ligne suivante], ou rien si elle n'est pas finie. */
function tall(L, i) {
  const m = OPEN.exec(L[i]); if (!m) return;
  const end = m[1] === "$$" ? "$$" : m[1] === "\\[" ? "\\]" : `\\end{${m[2]}}`, env = !!m[2], from = env ? 0 : m[0].length;
  for (let j = i, t = ""; j < L.length && j < i + 200; j++) {
    const l = j === i ? L[j].slice(from) : L[j], k = l.indexOf(end);
    if (k < 0) { t += l + "\n"; continue; }
    if (l.slice(k + end.length).trim()) return; // du texte suit : c'est un paragraphe
    const tex = (t + l.slice(0, k + (env ? end.length : 0))).replace(/\n\s*\n/g, "\n").trim();
    return tex && [math(L.slice(i, j + 1).join("\n").trim(), tex, true), j + 1];
  }
}
function body(src) { return blocks(src.replace(/\r\n?/g, "\n").replace(/\t/g, "    ").split("\n"), 0); }
function blocks(L, depth) {
  const out = []; let i = 0;
  while (i < L.length) {
    const l = L[i]; let m;
    if (!l.trim()) { i++; continue; }
    if ((m = FENCE.exec(l))) {
      const body = [], ind = l.search(/\S/); i++;
      while (i < L.length && !(L[i].trim().startsWith(m[1]) && !L[i].trim().replaceAll(m[1][0], ""))) body.push(L[i++].replace(new RegExp(`^ {0,${ind}}`), ""));
      i++; out.push(/^(math|latex|tex|katex)$/i.test(m[2]) && !/\\(documentclass|usepackage|begin\{document)/.test(body.join("\n")) ? math(body.join("\n"), body.join("\n").trim().replace(/^(\$\$|\\\[)([\s\S]*?)(\$\$|\\\])$/, "$2"), true) : code(m[2], body.join("\n"))); continue;
    }
    if ((m = tall(L, i))) { out.push(m[0]); i = m[1]; continue; }
    if ((m = /^\s{0,3}(#{1,6})\s+(.*?)\s*#*$/.exec(l))) { out.push(el("h" + Math.min(m[1].length + 1, 4), {}, inline(m[2]))); i++; continue; }
    if (/^\s{0,3}([-*_])(\s*\1){2,}\s*$/.test(l)) { out.push(el("hr")); i++; continue; }
    if (/^\s*>/.test(l) && depth < 8) { const q = []; while (i < L.length && /^\s*>/.test(L[i])) q.push(L[i++].replace(/^\s*> ?/, "")); out.push(el("blockquote", {}, blocks(q, depth + 1))); continue; }
    if (l.includes("|") && SEP.test(L[i + 1] || "") && L[i + 1].includes("-") && cells(l).length === cells(L[i + 1]).length) {
      const head = cells(l), rows = []; i += 2;
      while (i < L.length && L[i].includes("|") && L[i].trim()) rows.push(cells(L[i++]));
      out.push(el("div", { class: "table", tabIndex: 0 }, el("table", {}, el("thead", {}, el("tr", {}, head.map(c => el("th", { scope: "col" }, inline(c))))), el("tbody", {}, rows.map(r => el("tr", {}, head.map((_, k) => el("td", {}, inline(r[k] || "")))))))));
      continue;
    }
    if ((m = ITEM.exec(l)) && depth < 8) {
      const ind = m[1].length, num = /\d/.test(m[2]), items = [], start = parseInt(m[2]) || 1;
      while (i < L.length && (m = ITEM.exec(L[i])) && m[1].length >= ind && m[1].length < ind + 2 && /\d/.test(m[2]) === num) {
        const pad = m[1].length + m[2].length + 1, body = [m[3]]; i++;
        while (i < L.length && (L[i].trim() ? L[i].search(/\S/) >= Math.min(pad, ind + 2) || !ITEM.test(L[i]) && L[i - 1].trim() && !FENCE.test(L[i]) && !/^#/.test(L[i]) : (L[i + 1] || "").search(/\S/) >= Math.min(pad, ind + 2))) body.push(L[i++].replace(new RegExp(`^ {0,${pad}}`), ""));
        while (i < L.length && !L[i].trim() && ITEM.test(L[i + 1] || "")) i++;
        const b = blocks(body, depth + 1); items.push(el("li", {}, b[0]?.tagName === "P" ? [...b[0].childNodes, ...b.slice(1)] : b));
      }
      out.push(num ? el("ol", { start }, items) : el("ul", {}, items)); continue;
    }
    const p = [l.trim()]; i++;
    while (i < L.length && L[i].trim() && !FENCE.test(L[i]) && !/^\s*(>|#{1,6}\s)/.test(L[i]) && !ITEM.test(L[i]) && !tall(L, i) && !(L[i].includes("|") && SEP.test(L[i + 1] || ""))) p.push(L[i++].trim());
    out.push(el("p", {}, inline(p.join("\n"))));
  }
  return out;
}

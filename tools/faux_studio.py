#!/usr/bin/env python3
# Copyright 2026 ZokasTech
# SPDX-License-Identifier: Apache-2.0
"""Faux moteur d'images et de vidéos, pour essayer COLOSSE sans vrai modèle.
  COLOSSE_STUDIO=$PWD/tools/faux_studio.py colosse
Réglages : FAUX_PAS (secondes par étape), FAUX_BLANC=1 (image blanche tant que le
décodage n'est pas sur le processeur), FAUX_VIDEO (fichier WebM rendu), FAUX_JOURNAL
(les demandes reçues y sont écrites).
"""
import sys, os, json, base64, struct, zlib, threading, time, http.server
A = sys.argv[1:]
arg = lambda n: A[A.index(n) + 1] if n in A else ""
KEY, PORT = open(arg("--api-key-file")).read(), int(arg("--listen-port"))
E = os.environ.get; STEP = float(E("FAUX_PAS", "0.02")); J = {}
def png(w, h, blank, seed):
    rows = b"".join(b"\0" + (b"\xff" * w * 3 if blank else b"".join(bytes(((x * 255 // w + seed * 37) % 256, y * 200 // h, (seed * 90 + 60) % 256)) for x in range(w))) for y in range(h))
    c = lambda t, d: struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d))
    return b"\x89PNG\r\n\x1a\n" + c(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)) + c(b"IDAT", zlib.compress(rows, 1)) + c(b"IEND", b"")
def log(v):
    if E("FAUX_JOURNAL"): open(E("FAUX_JOURNAL"), "a").write(json.dumps(v) + "\n")
def work(j, r):
    n = r["sample_params"]["sample_steps"]; j["status"] = "generating"
    for i in range(n + 1):
        j["progress"] = {"stage": "sampling", "completed": i, "total": n}
        time.sleep(STEP)
        if j.get("stop"): j["status"] = "cancelled"; j["error"] = {"code": "cancelled", "message": "job cancelled by client"}; return
    if j["kind"] == "vid_gen":
        f = E("FAUX_VIDEO"); d = open(f, "rb").read() if f else b"\x1aE\xdf\xa3" + bytes(100)
        j["result"] = {"b64_json": base64.b64encode(d).decode(), "frame_count": r["video_frames"], "output_format": "webm"}
    else:
        d = png(r["width"], r["height"], E("FAUX_BLANC") == "1" and "vae=cpu" not in A, r["seed"])
        j["result"] = {"images": [{"index": 0, "b64_json": base64.b64encode(d).decode()}]}
    j["status"] = "completed"
class S(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def js(self, v, c=200):
        b = json.dumps(v).encode(); self.send_response(c); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def ok(self):
        if self.headers.get("Authorization") == "Bearer " + KEY: return True
        self.js({"error": "Unauthorized"}, 401)
    def do_GET(self):
        if self.ok(): self.js(J.get(self.path.rsplit("/", 1)[-1], {"status": "configured"}))
    def do_POST(self):
        r = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        if not self.ok(): return
        p = self.path.split("/")
        if p[-1] == "cancel": J[p[-2]]["stop"] = True; return self.js({})
        log({"args": A, "kind": p[-1], "req": {k: (len(v) if k == "init_image" else [len(x) for x in v] if k == "ref_images" else v) for k, v in r.items()}})
        i = f"job_{len(J)}"; J[i] = {"id": i, "kind": p[-1], "status": "queued", "progress": {"stage": "queued", "completed": None, "total": None}, "result": None, "error": None}
        threading.Thread(target=work, args=(J[i], r), daemon=True).start(); self.js(J[i], 202)
http.server.ThreadingHTTPServer(("127.0.0.1", PORT), S).serve_forever()

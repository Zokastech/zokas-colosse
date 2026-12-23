# Copyright 2026 ZokasTech
# SPDX-License-Identifier: Apache-2.0
"""Faux Hugging Face local, pour essayer COLOSSE sans réseau.
  python3 faux_hub.py dossier 18999   puis   HF_ENDPOINT=http://127.0.0.1:18999 colosse
Chaque fichier dossier/NOM.gguf est proposé, version Q4_K_M, dans tous les dépôts.
"""
import sys, os, json, hashlib, re, http.server
D, P = sys.argv[1], int(sys.argv[2]); C = "0" * 40; H = {}
def sha(p):
    if p not in H:
        h = hashlib.sha256()
        with open(p, "rb") as f:
            while b := f.read(1 << 22): h.update(b)
        H[p] = h.hexdigest()
    return H[p]
class S(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    def log_message(self, *a): pass
    def js(self, v, c=200):
        b = json.dumps(v).encode(); self.send_response(c); self.send_header("Content-Length", str(len(b))); self.end_headers(); self.wfile.write(b)
    def do_GET(self):
        u = self.path.split("?")[0]
        if m := re.match(r"/api/models/[^/]+/([^/]+)(/tree/.*)?$", u):
            if not m[2]: return self.js({"sha": C})
            fs = [f for f in sorted(os.listdir(D)) if f.endswith(".gguf") and (m[1] in ("tous", f[:-5]) or len(m[1]) > 12)]
            return self.js([{"path": f"{f[:-5]}-Q4_K_M.gguf", "size": os.path.getsize(f"{D}/{f}"), "lfs": {"oid": sha(f"{D}/{f}")}} for f in fs])
        f = f"{D}/{os.path.basename(u).replace('-Q4_K_M', '')}"
        if not os.path.exists(f): return self.js({}, 404)
        n = os.path.getsize(f); a, b = 0, n - 1; r = re.match(r"bytes=(\d+)-(\d+)", self.headers.get("Range", ""))
        if r: a, b = int(r[1]), int(r[2])
        self.send_response(206 if r else 200); self.send_header("Content-Length", str(b - a + 1)); self.end_headers()
        with open(f, "rb") as x:
            x.seek(a); left = b - a + 1
            while left > 0 and (d := x.read(min(left, 1 << 20))): self.wfile.write(d); left -= len(d)
http.server.ThreadingHTTPServer.daemon_threads = True
http.server.ThreadingHTTPServer(("127.0.0.1", P), S).serve_forever()

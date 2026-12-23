# Copyright 2026 ZokasTech
# SPDX-License-Identifier: Apache-2.0
"""Fabrique un modèle à experts aux poids aléatoires, au vrai format GGUF.
Il répond n'importe quoi, mais le vrai moteur le charge et le calcule.
  PYTHONPATH=llama.cpp/gguf-py python3 faux_modele.py vocab.gguf sortie.gguf [couches] [experts] [largeur] [dense]
"""
import sys, numpy as np, gguf
src, dst = sys.argv[1:3]
L, E, D = (int(x) for x in (sys.argv[3:6] + ["2", "8", "64"][len(sys.argv[3:6]):]))
dense = len(sys.argv) > 6
r = gguf.GGUFReader(src)
arch = "qwen3" if dense else "qwen3moe"
w = gguf.GGUFWriter(dst, arch, use_temp_file=True)
rng = np.random.default_rng(1)
w.add_name("Colosse de test"); w.add_block_count(L); w.add_context_length(32768); w.add_embedding_length(D)
w.add_feed_forward_length(D * 4); w.add_head_count(4); w.add_head_count_kv(2); w.add_key_length(D // 4); w.add_value_length(D // 4)
w.add_layer_norm_rms_eps(1e-6); w.add_rope_freq_base(1e6)
if not dense:
    w.add_expert_count(E); w.add_expert_used_count(2); w.add_expert_feed_forward_length(D * 2)
V = 0
for k, f in r.fields.items():
    if not k.startswith("tokenizer.") or k == "tokenizer.chat_template": continue
    t = f.types[0]; v = f.contents()
    if k.endswith("ggml.tokens"): V = len(v)
    if t == gguf.GGUFValueType.ARRAY: w.add_array(k, v)
    else: w.add_key_value(k, v, t)
w.add_chat_template("{% if tools %}{% endif %}{% for m in messages %}<|im_start|>{{ m.role }}\n{{ m.content }}<|im_end|>\n{% endfor %}<|im_start|>assistant\n")
pool = (rng.random(1 << 22, dtype=np.float32) - .5) * .1
def t(name, *shape):
    # Un tirage unique, décalé à chaque tenseur : rapide, même pour dix gigaoctets.
    a = np.resize(np.roll(pool, int(rng.integers(1 << 22))), shape)
    w.add_tensor(name, a.astype(np.float16) if len(shape) > 1 else a + 1)
t("token_embd.weight", V, D); t("output_norm.weight", D)
for i in range(L):
    b = f"blk.{i}."
    t(b + "attn_norm.weight", D); t(b + "ffn_norm.weight", D); t(b + "attn_q_norm.weight", D // 4); t(b + "attn_k_norm.weight", D // 4)
    t(b + "attn_q.weight", D, D); t(b + "attn_k.weight", D // 2, D); t(b + "attn_v.weight", D // 2, D); t(b + "attn_output.weight", D, D)
    if dense:
        t(b + "ffn_gate.weight", D * 4, D); t(b + "ffn_up.weight", D * 4, D); t(b + "ffn_down.weight", D, D * 4)
    else:
        t(b + "ffn_gate_inp.weight", E, D); t(b + "ffn_gate_exps.weight", E, D * 2, D); t(b + "ffn_up_exps.weight", E, D * 2, D); t(b + "ffn_down_exps.weight", E, D, D * 2)
w.write_header_to_file(); w.write_kv_data_to_file(); w.write_tensors_to_file(); w.close()

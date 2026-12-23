# Copyright 2026 ZokasTech
# SPDX-License-Identifier: Apache-2.0
"""Fabrique un complément d'images (« mmproj ») aux poids aléatoires, au vrai format.
Le vrai moteur le charge et y passe une image ; ce qu'il en « voit » n'a pas de sens.
  PYTHONPATH=llama.cpp/gguf-py python3 faux_images.py sortie.gguf [largeur du modèle]
"""
import sys, numpy as np, gguf
T = int(sys.argv[2]) if len(sys.argv) > 2 else 64
E, F, L, P, S = 32, 64, 2, 14, 112
w = gguf.GGUFWriter(sys.argv[1], "clip"); rng = np.random.default_rng(1)
w.add_bool("clip.has_vision_encoder", True); w.add_string("clip.projector_type", "gemma3"); w.add_bool("clip.use_gelu", True)
for k, v in {"image_size": S, "patch_size": P, "embedding_length": E, "feed_forward_length": F, "block_count": L, "projection_dim": T, "attention.head_count": 4}.items(): w.add_uint32("clip.vision." + k, v)
w.add_float32("clip.vision.attention.layer_norm_epsilon", 1e-6)
for k in ("image_mean", "image_std"): w.add_array("clip.vision." + k, [.5, .5, .5])
def t(name, *shape): w.add_tensor(name, (rng.random(shape, dtype=np.float32) - .5) * .1 + (1 if "norm" in name or ".ln" in name else 0))
t("v.patch_embd.weight", E, 3, P, P); t("v.patch_embd.bias", E); t("v.position_embd.weight", (S // P) ** 2, E)
t("v.post_ln.weight", E); t("v.post_ln.bias", E)
for i in range(L):
    b = f"v.blk.{i}."
    for n in ("attn_q", "attn_k", "attn_v", "attn_out"): t(b + n + ".weight", E, E); t(b + n + ".bias", E)
    for n in ("ln1", "ln2"): t(b + n + ".weight", E); t(b + n + ".bias", E)
    t(b + "ffn_down.weight", F, E); t(b + "ffn_down.bias", F); t(b + "ffn_up.weight", E, F); t(b + "ffn_up.bias", E)
t("mm.input_projection.weight", E, T); t("mm.soft_emb_norm.weight", E)
w.write_header_to_file(); w.write_kv_data_to_file(); w.write_tensors_to_file(); w.close()

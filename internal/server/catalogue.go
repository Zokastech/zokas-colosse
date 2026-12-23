// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

// Entry est un modèle proposé. Tailles et versions sont lues sur Hugging Face au
// moment voulu ; seul ce choix est écrit ici.
type Entry struct {
	Repo   string `json:"repo"`
	Name   string `json:"name"`
	Params string `json:"params"` // milliards de paramètres au total
	Active string `json:"active"` // calculés pour un mot
	What   string `json:"what"`
}

// Catalogue, du plus capable au plus léger. Les grands sont des modèles à experts :
// les seuls qui restent utilisables quand ils dépassent la mémoire. Les petits, denses,
// sont pour les machines qui ont moins de 8 Go.
var Catalogue = []Entry{
	{"ggml-org/Qwen3.8-Flash-Next-GGUF", "Qwen3.8 Flash Next", "125", "6", "Le plus grand du catalogue. Demande un disque très libre."},
	{"ggml-org/Qwen4-35B-A3B-GGUF", "Qwen4 35B", "35", "3", "Le plus récent. Outils et très longs textes."},
	{"ggml-org/gpt-oss-120b-GGUF", "gpt-oss 120B", "117", "5", "Raisonnement et outils, par OpenAI."},
	{"unsloth/Qwen3-Next-80B-A3B-Instruct-GGUF", "Qwen3 Next 80B", "80", "3", "Très grand, mais peu calculé par mot : adapté à la lecture sur disque."},
	{"ggml-org/Qwen3.6-35B-A3B-GGUF", "Qwen3.6 35B", "35", "3", "Bon équilibre entre qualité et vitesse."},
	{"ggml-org/gemma-4-26B-A4B-it-GGUF", "Gemma 4 26B", "26", "4", "Par Google."},
	{"ggml-org/gpt-oss-20b-GGUF", "gpt-oss 20B", "21", "4", "Pour une machine de 16 Go."},
	{"unsloth/Qwen3.5-4B-GGUF", "Qwen3.5 4B", "4", "4", "Petit modèle : pour une machine de 8 Go."},
	{"unsloth/Qwen3.5-2B-GGUF", "Qwen3.5 2B", "2", "2", "Très petit : pour une machine de 6 Go, demandes simples."},
	{"unsloth/Qwen3.5-0.8B-GGUF", "Qwen3.5 0.8B", "0,8", "0,8", "Minuscule : pour un vieux PC de 3 ou 4 Go. Réponses courtes, à vérifier."},
}

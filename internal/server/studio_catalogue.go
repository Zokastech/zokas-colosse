// Copyright 2026 ZokasTech
// SPDX-License-Identifier: Apache-2.0

package server

// File est une partie d'un modèle de création. Size sert à prévoir avant de
// télécharger ; la taille et l'empreinte exactes sont lues sur Hugging Face.
type File struct {
	Flag string // option du moteur qui reçoit ce fichier, ou l'un des rôles ci-dessous
	Repo string
	Path string
	Size int64
}

// Accélérateurs : de petits fichiers ajoutés au modèle, qui divisent le nombre d'étapes.
const (
	boost     = "accelerateur"
	boostHigh = "accelerateur-debut" // pour la partie qui commence la vidéo
)

// core dit si ce fichier est le modèle lui-même : le seul que le moteur sait lire
// par tranches sur le disque.
func (f File) core() bool {
	return f.Flag == "--diffusion-model" || f.Flag == "--high-noise-diffusion-model"
}

// Maker est un modèle qui crée des images ou des vidéos.
type Maker struct {
	ID, Kind, Name, What string // Kind : image ou video
	License, LicenseURL  string
	Limits               string // conditions à connaître avant un usage professionnel
	From                 bool   // peut partir d'une image déjà créée
	Only                 bool   // part toujours d'une image
	Sound                bool
	// Files réunit les jeux de fichiers, du plus fin au plus léger.
	Files  [][]File
	Steps  int
	High   int // étapes faites par la partie qui commence, en plus de Steps
	CFG    float64
	Method string
	Sigmas []float64
	Flow   float64
	FPS    int
	Every  int   // nombre d'images d'une vidéo : multiple de Every, plus un
	Work   int64 // mémoire de calcul, en plus du plus gros fichier
}

var (
	qwen3  = File{"--llm", "unsloth/Qwen3-4B-GGUF", "Qwen3-4B-Q4_K_M.gguf", 2497281312}
	qwen3v = File{"--llm", "Qwen/Qwen3-VL-4B-Instruct-GGUF", "Qwen3VL-4B-Instruct-Q4_K_M.gguf", 2497281664}
	umt5   = File{"--t5xxl", "city96/umt5-xxl-encoder-gguf", "umt5-xxl-encoder-Q4_K_M.gguf", 3655145312}
	umt5x  = File{"--t5xxl", "city96/umt5-xxl-encoder-gguf", "umt5-xxl-encoder-Q8_0.gguf", 6043068256}
	vae1   = File{"--vae", "Comfy-Org/z_image_turbo", "split_files/vae/ae.safetensors", 335304388}
	vae2   = File{"--vae", "Comfy-Org/flux2-klein-4B", "split_files/vae/flux2-vae.safetensors", 336211292}
	vaeWan = File{"--vae", "QuantStack/Wan2.2-TI2V-5B-GGUF", "VAE/Wan2.2_VAE.safetensors", 1409400960}
	// Sur une puce Apple, le moteur met plusieurs minutes par seconde de vidéo à
	// décoder avec le fichier normal. Celui-ci est environ cinquante fois plus rapide,
	// pour un peu de finesse en moins.
	tinyWan = File{"--tae", "lightx2v/Autoencoders", "taew2_2.safetensors", 22848048}
	vae21   = File{"--vae", "Comfy-Org/Wan_2.1_ComfyUI_repackaged", "split_files/vae/wan_2.1_vae.safetensors", 253815318}
	tiny21  = File{"--tae", "lightx2v/Autoencoders", "taew2_1.safetensors", 22642902}
	vaeLTX  = File{"--vae", "unsloth/LTX-2.3-GGUF", "vae/ltx-2.3-22b-distilled_video_vae.safetensors", 1452256522}
	tinyLTX = File{"--tae", "Kijai/LTX2.3_comfy", "vae/taeltx2_3.safetensors", 23531296}
)

// Decoders réunit les décodeurs vidéo adaptés à la machine.
type Decoders struct{ Wan22, Wan21, LTX File }

var (
	full = Decoders{vaeWan, vae21, vaeLTX}
	tiny = Decoders{tinyWan, tiny21, tinyLTX}
)

// wan14 : deux modèles de 14 milliards de paramètres, l'un commence la vidéo,
// l'autre la finit, chacun avec son accélérateur.
func wan14(kind, q string, size int64, text, dec File, fast string) []File {
	repo := "QuantStack/Wan2.2-" + kind + "-A14B-GGUF"
	name := "Noise/Wan2.2-" + kind + "-A14B-"
	const r = "lightx2v/Wan2.2-Lightning"
	return []File{
		{"--diffusion-model", repo, "Low" + name + "LowNoise-" + q + ".gguf", size},
		{"--high-noise-diffusion-model", repo, "High" + name + "HighNoise-" + q + ".gguf", size},
		text, dec,
		{boost, r, fast + "/low_noise_model.safetensors", 1226977424},
		{boostHigh, r, fast + "/high_noise_model.safetensors", 1226977424},
	}
}

const gib = 1 << 30

func ltx(q string, size int64, llm string, lsize int64, dec File) []File {
	const r = "unsloth/LTX-2.3-GGUF"
	return []File{
		{"--diffusion-model", r, "distilled-1.1/ltx-2.3-22b-distilled-1.1-" + q + ".gguf", size},
		{"--llm", "unsloth/gemma-3-12b-it-qat-GGUF", llm, lsize},
		{"--embeddings-connectors", r, "text_encoders/ltx-2.3-22b-distilled_embeddings_connectors.safetensors", 2312144712},
		dec,
		{"--audio-vae", r, "vae/ltx-2.3-22b-distilled_audio_vae.safetensors", 364853140},
	}
}

// Makers, dans l'ordre conseillé pour chaque sorte.
func Makers(dec Decoders) []Maker {
	const apache = "https://www.apache.org/licenses/LICENSE-2.0"
	return []Maker{
		{ID: "z-image-turbo", Kind: "image", Name: "Z-Image Turbo", What: "Photos et illustrations réalistes, texte lisible dans l'image. Le meilleur choix pour commencer.",
			License: "Apache 2.0", LicenseURL: apache, Steps: 8, CFG: 1, Method: "euler", Work: 2 * gib,
			Files: [][]File{
				{{"--diffusion-model", "leejet/Z-Image-Turbo-GGUF", "z_image_turbo-Q8_0.gguf", 6577440704}, qwen3, vae1},
				{{"--diffusion-model", "leejet/Z-Image-Turbo-GGUF", "z_image_turbo-Q4_K.gguf", 3864250304}, qwen3, vae1}}},
		{ID: "flux2-klein-4b", Kind: "image", Name: "FLUX.2 klein 4B", What: "Le plus rapide, quatre étapes. Sait aussi modifier une image que vous avez créée ici.",
			License: "Apache 2.0", LicenseURL: apache, From: true, Steps: 4, CFG: 1, Method: "euler", Work: 2 * gib,
			Files: [][]File{
				{{"--diffusion-model", "leejet/FLUX.2-klein-4B-GGUF", "flux-2-klein-4b-Q8_0.gguf", 4300629440}, qwen3, vae2},
				{{"--diffusion-model", "leejet/FLUX.2-klein-4B-GGUF", "flux-2-klein-4b-Q4_0.gguf", 2460378560}, qwen3, vae2}}},
		{ID: "flux3-klein", Kind: "image", Name: "FLUX.3 Image klein", What: "La plus belle qualité des trois, plus lent. Modifie aussi une image créée ici.",
			License: "FLUX Kommunity", LicenseURL: "https://huggingface.co/black-forest-labs/flux-3-image-klein",
			Limits: "Usage professionnel des images permis aux entreprises de moins de 5 millions de dollars de revenus par an.",
			From:   true, Steps: 16, CFG: 1, Method: "euler", Work: 2 * gib,
			Files: [][]File{
				{{"--diffusion-model", "leejet/flux-3-image-klein-GGUF", "flux3-image-klein-Q8_0.gguf", 6151716032}, qwen3v, vae2},
				{{"--diffusion-model", "leejet/flux-3-image-klein-GGUF", "flux3-image-klein-Q4_K.gguf", 3514023104}, qwen3v, vae2}}},
		{ID: "fastwan-5b", Kind: "video", Name: "FastWan 2.2 5B", What: "Vidéos courtes sans son, à partir d'un texte ou d'une image créée ici. Trois étapes au lieu de vingt.",
			License: "Apache 2.0", LicenseURL: apache, From: true, Steps: 3, CFG: 1, Method: "lcm", Sigmas: []float64{1, 0.757, 0.522, 0}, FPS: 16, Every: 4, Work: 3 * gib,
			Files: [][]File{
				{{"--diffusion-model", "Green-Sky/FastWan2.2-TI2V-5B-FullAttn-GGUF", "FastWan2.2-TI2V-5B-q8_0.gguf", 5412844128}, umt5x, dec.Wan22},
				{{"--diffusion-model", "Green-Sky/FastWan2.2-TI2V-5B-FullAttn-GGUF", "FastWan2.2-TI2V-5B-q6_k.gguf", 4210247200}, umt5, dec.Wan22}}},
		{ID: "wan22-5b", Kind: "video", Name: "Wan 2.2 5B", What: "La version complète : mouvements plus fidèles au texte, mais environ dix fois plus lente.",
			License: "Apache 2.0", LicenseURL: apache, From: true, Steps: 20, CFG: 5, Method: "euler", Flow: 5, FPS: 16, Every: 4, Work: 3 * gib,
			Files: [][]File{
				{{"--diffusion-model", "QuantStack/Wan2.2-TI2V-5B-GGUF", "Wan2.2-TI2V-5B-Q8_0.gguf", 5400179040}, umt5x, dec.Wan22},
				{{"--diffusion-model", "QuantStack/Wan2.2-TI2V-5B-GGUF", "Wan2.2-TI2V-5B-Q6_K.gguf", 4211683680}, umt5, dec.Wan22}}},
		{ID: "wan22-14b", Kind: "video", Name: "Wan 2.2 14B", What: "Un grand modèle de production : mouvements, matières et lumière nettement au-dessus du 5B. À partir d'un texte, sans son.",
			License: "Apache 2.0", LicenseURL: apache, Steps: 2, High: 2, CFG: 1, Method: "euler", Flow: 5, FPS: 16, Every: 4, Work: 3 * gib,
			Files: [][]File{
				wan14("T2V", "Q8_0", 15404970496, umt5x, dec.Wan21, "Wan2.2-T2V-A14B-4steps-lora-rank64-Seko-V2.0"),
				wan14("T2V", "Q4_K_M", 9650090496, umt5, dec.Wan21, "Wan2.2-T2V-A14B-4steps-lora-rank64-Seko-V2.0")}},
		{ID: "wan22-14b-image", Kind: "video", Name: "Wan 2.2 14B, depuis une image", What: "Le même grand modèle, pour animer une image créée ici. Créez l'image, puis choisissez « Animer ».",
			License: "Apache 2.0", LicenseURL: apache, From: true, Only: true, Steps: 2, High: 2, CFG: 1, Method: "euler", Flow: 5, FPS: 16, Every: 4, Work: 3 * gib,
			Files: [][]File{
				wan14("I2V", "Q8_0", 15406608896, umt5x, dec.Wan21, "Wan2.2-I2V-A14B-4steps-lora-rank64-Seko-V1"),
				wan14("I2V", "Q4_K_M", 9651728896, umt5, dec.Wan21, "Wan2.2-I2V-A14B-4steps-lora-rank64-Seko-V1")}},
		{ID: "ltx-2.3", Kind: "video", Name: "LTX-2.3 22B", What: "Le plus grand : 22 milliards de paramètres. Vidéos avec le son, à 24 images par seconde.",
			License: "LTX-2 Community", LicenseURL: "https://huggingface.co/Lightricks/LTX-2.3",
			Limits: "Licence propre à l'éditeur : lisez ses conditions avant un usage professionnel.",
			From:   true, Sound: true, Steps: 8, CFG: 1, Method: "euler", FPS: 24, Every: 8, Work: 3 * gib,
			Files: [][]File{
				ltx("Q8_0", 22755540000, "gemma-3-12b-it-qat-Q8_0.gguf", 12510213056, dec.LTX),
				ltx("Q4_K_M", 14194441248, "gemma-3-12b-it-qat-Q4_K_M.gguf", 7300778368, dec.LTX)}},
	}
}

// Shape est un format proposé.
type Shape struct {
	Label string `json:"label"`
	W     int    `json:"w"`
	H     int    `json:"h"`
	Draft bool   `json:"draft"`
}

// Shapes : tous les côtés sont des multiples de 32, exigés par les modèles.
var Shapes = map[string][]Shape{
	"image": {
		{"Carré", 1024, 1024, false}, {"Portrait", 832, 1216, false}, {"Paysage", 1216, 832, false}, {"Écran 16:9", 1344, 768, false}, {"Vertical 9:16", 768, 1344, false},
		{"Carré", 512, 512, true}, {"Portrait", 416, 608, true}, {"Paysage", 608, 416, true}, {"Écran 16:9", 672, 384, true}, {"Vertical 9:16", 384, 672, true}},
	"video": {
		{"Écran 16:9", 832, 480, false}, {"Vertical 9:16", 480, 832, false}, {"Carré", 640, 640, false},
		{"Écran 16:9", 448, 256, true}, {"Vertical 9:16", 256, 448, true}, {"Carré", 320, 320, true}},
}

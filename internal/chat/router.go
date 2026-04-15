package chat

import (
	"regexp"
	"strings"

	"github.com/squadlogic/squadlogic/internal/config"
)

// PromptIntent categorises the user's request type.
type PromptIntent string

const (
	IntentText  PromptIntent = "text"
	IntentImage PromptIntent = "image"
	IntentVideo PromptIntent = "video"
	IntentAudio PromptIntent = "audio" // generate audio / TTS
	IntentDocx  PromptIntent = "docx"  // generate Word document
	IntentPptx  PromptIntent = "pptx"  // generate PowerPoint presentation
)

// ModelCapability describes what a model can do.
type ModelCapability string

const (
	CapText  ModelCapability = "text"
	CapImage ModelCapability = "image"
	CapSTT   ModelCapability = "stt"
	CapTTS   ModelCapability = "tts"
	CapAudio ModelCapability = "audio"
	CapVideo ModelCapability = "video"
)

// ModelInfo describes a model available for a specific intent.
type ModelInfo struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Provider     string            `json:"provider"`
	Capabilities []ModelCapability `json:"capabilities"`
}

// RouteResult is the output of prompt intent detection.
type RouteResult struct {
	Intent     PromptIntent `json:"intent"`
	Confidence float64      `json:"confidence"` // 0.0–1.0
	Models     []ModelInfo  `json:"models"`     // available models for this intent
	Available  bool         `json:"available"`  // true if at least one model supports this intent
	// Suggested defaults for media generation
	Defaults map[string]string `json:"defaults,omitempty"`
}

// ---- Pattern-based Intent Router ----

// intentPattern pairs a regex with the intent it signals.
type intentPattern struct {
	re     *regexp.Regexp
	intent PromptIntent
	conf   float64
}

// Pre-compiled intent patterns — sorted from most to least specific.
var intentPatterns = []intentPattern{
	// Image: explicit generation verbs + visual nouns
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|draw|paint|design|sketch|render|produce)\b.{0,30}\b(image|picture|photo|illustration|artwork|portrait|logo|icon|diagram|infographic|meme|poster|banner|wallpaper|thumbnail|avatar|screenshot)\b`), intent: IntentImage, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(image|picture|photo|illustration|artwork)\b.{0,20}\b(of|for|showing|depicting|with)\b`), intent: IntentImage, conf: 0.90},
	{re: regexp.MustCompile(`(?i)^(image|picture|photo)\s*:`), intent: IntentImage, conf: 0.92},
	{re: regexp.MustCompile(`(?i)\b(dall-?e|gpt-?image|stable.?diffusion|midjourney)\b`), intent: IntentImage, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(visuali[sz]e|depict)\b.{0,30}(as an? image|visually)`), intent: IntentImage, conf: 0.85},

	// Video: explicit generation verbs + video nouns
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|produce|render)\b.{0,30}\b(video|clip|animation|movie|short film|timelapse|motion)\b`), intent: IntentVideo, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(video|clip|animation)\b.{0,20}\b(of|for|showing|depicting)\b`), intent: IntentVideo, conf: 0.90},
	{re: regexp.MustCompile(`(?i)^video\s*:`), intent: IntentVideo, conf: 0.92},
	{re: regexp.MustCompile(`(?i)\bsora\b`), intent: IntentVideo, conf: 0.92},
	{re: regexp.MustCompile(`(?i)\b(animate|animat(e|ion))\b.{0,20}\b(this|scene|image)\b`), intent: IntentVideo, conf: 0.85},

	// Document (Word / DOCX): generation verbs + document nouns
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|write|draft|produce|build)\b.{0,30}\b(word document|docx|word file|word report|word doc)\b`), intent: IntentDocx, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|write|draft|produce|build)\b.{0,30}\b(document|report|proposal|whitepaper|white paper|spec|specification|brief|memo|manual)\b.{0,20}\b(docx|word|doc|\.docx)\b`), intent: IntentDocx, conf: 0.92},
	{re: regexp.MustCompile(`(?i)\b(export|save|download).{0,15}(as|to|in)\s+(word|docx|doc)`), intent: IntentDocx, conf: 0.90},
	{re: regexp.MustCompile(`(?i)^(docx|word doc(ument)?)\s*:`), intent: IntentDocx, conf: 0.92},

	// Presentation (PowerPoint / PPTX): generation verbs + presentation nouns
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|write|draft|produce|build)\b.{0,30}\b(presentation|powerpoint|pptx|ppt|slide deck|slides|pitch deck|keynote)\b`), intent: IntentPptx, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(export|save|download).{0,15}(as|to|in)\s+(powerpoint|pptx|ppt|slides)`), intent: IntentPptx, conf: 0.90},
	{re: regexp.MustCompile(`(?i)^(pptx|powerpoint|presentation|slides?)\s*:`), intent: IntentPptx, conf: 0.92},

	// Audio: explicit generation verbs + audio nouns (not STT/TTS — those are I/O tools)
	{re: regexp.MustCompile(`(?i)\b(generate|create|make|produce)\b.{0,30}\b(audio|sound|speech|voiceover|narration|podcast|music|song)\b`), intent: IntentAudio, conf: 0.95},
	{re: regexp.MustCompile(`(?i)\b(speak|read aloud|narrate|voice)\b.{0,20}\b(this|text|following|paragraph)\b`), intent: IntentAudio, conf: 0.90},
	{re: regexp.MustCompile(`(?i)\b(text.?to.?speech|tts)\b`), intent: IntentAudio, conf: 0.88},
	{re: regexp.MustCompile(`(?i)^audio\s*:`), intent: IntentAudio, conf: 0.92},
	{re: regexp.MustCompile(`(?i)\b(convert|turn).{0,15}(to|into)\s+(audio|speech|voice)\b`), intent: IntentAudio, conf: 0.90},
}

// RoutePrompt detects the intent of a user prompt using pattern matching.
// Returns a RouteResult with the detected intent, confidence, and list of
// available models for that intent (based on the given config & profiles).
func RoutePrompt(prompt string, cfg *config.Config, profileModels map[string][]ModelInfo) RouteResult {
	intent, conf := detectIntent(prompt)

	// Gather available models for the detected intent
	available := gatherModels(intent, cfg, profileModels)

	defaults := suggestDefaults(intent)

	return RouteResult{
		Intent:     intent,
		Confidence: conf,
		Models:     available,
		Available:  len(available) > 0,
		Defaults:   defaults,
	}
}

// detectIntent runs the regex patterns and returns the best match.
func detectIntent(prompt string) (PromptIntent, float64) {
	normalized := strings.TrimSpace(prompt)
	if normalized == "" {
		return IntentText, 0.0
	}

	bestIntent := IntentText
	bestConf := 0.0

	for _, p := range intentPatterns {
		if p.re.MatchString(normalized) {
			if p.conf > bestConf {
				bestIntent = p.intent
				bestConf = p.conf
			}
		}
	}

	// If no media patterns matched, it's a text prompt
	if bestConf == 0.0 {
		return IntentText, 1.0
	}

	return bestIntent, bestConf
}

// suggestDefaults provides sensible parameter defaults for each media intent.
func suggestDefaults(intent PromptIntent) map[string]string {
	switch intent {
	case IntentImage:
		return map[string]string{
			"size":    "1024x1024",
			"quality": "standard",
			"style":   "vivid",
			"n":       "1",
		}
	case IntentVideo:
		return map[string]string{
			"duration":     "5",
			"aspect_ratio": "16:9",
		}
	case IntentAudio:
		return map[string]string{
			"voice":  "alloy",
			"speed":  "1",
			"format": "mp3",
		}
	case IntentDocx:
		return map[string]string{
			"format": "docx",
		}
	case IntentPptx:
		return map[string]string{
			"format":       "pptx",
			"aspect_ratio": "16:9",
		}
	default:
		return nil
	}
}

// ---- Model Capability Registry ----

// knownCapabilities maps model-name patterns to their capabilities.
// Patterns are matched case-insensitively against model IDs.
var knownCapabilities = []struct {
	pattern *regexp.Regexp
	caps    []ModelCapability
}{
	// Image models
	{regexp.MustCompile(`(?i)dall-?e`), []ModelCapability{CapImage}},
	{regexp.MustCompile(`(?i)gpt-?image`), []ModelCapability{CapImage}},
	{regexp.MustCompile(`(?i)stable.?diffusion`), []ModelCapability{CapImage}},
	{regexp.MustCompile(`(?i)flux`), []ModelCapability{CapImage}},

	// Video models
	{regexp.MustCompile(`(?i)\bsora\b`), []ModelCapability{CapVideo}},
	{regexp.MustCompile(`(?i)runway`), []ModelCapability{CapVideo}},
	{regexp.MustCompile(`(?i)pika`), []ModelCapability{CapVideo}},

	// STT models
	{regexp.MustCompile(`(?i)whisper`), []ModelCapability{CapSTT}},

	// TTS / Audio models
	{regexp.MustCompile(`(?i)\btts\b`), []ModelCapability{CapTTS, CapAudio}},
	{regexp.MustCompile(`(?i)gpt-?audio`), []ModelCapability{CapTTS, CapAudio}},
	{regexp.MustCompile(`(?i)speech`), []ModelCapability{CapTTS, CapAudio}},

	// Text/chat models (catch-all for known families)
	{regexp.MustCompile(`(?i)(gpt-?[34]|claude|llama|mistral|mixtral|gemma|deepseek|qwen|nemotron|phi-|command|codellama|yi-)`), []ModelCapability{CapText}},
	{regexp.MustCompile(`(?i)o[134]-`), []ModelCapability{CapText}}, // o1-, o3-, o4- reasoning models
}

// classifyModel determines the capabilities of a model by its ID.
func classifyModel(modelID string) []ModelCapability {
	for _, kc := range knownCapabilities {
		if kc.pattern.MatchString(modelID) {
			return kc.caps
		}
	}
	// Unknown model — assume text
	return []ModelCapability{CapText}
}

// intentToCapability maps an intent to the required model capability.
func intentToCapability(intent PromptIntent) ModelCapability {
	switch intent {
	case IntentImage:
		return CapImage
	case IntentVideo:
		return CapVideo
	case IntentAudio:
		return CapAudio
	case IntentDocx, IntentPptx:
		return CapText // doc generation uses text-capable LLM models
	default:
		return CapText
	}
}

// gatherModels collects all models that support the given intent
// from both the media config and all LLM profiles.
func gatherModels(intent PromptIntent, cfg *config.Config, profileModels map[string][]ModelInfo) []ModelInfo {
	if cfg == nil {
		return nil
	}

	cap := intentToCapability(intent)
	seen := make(map[string]bool)
	var result []ModelInfo

	// 1. Check dedicated media config models
	mediaModels := mediaConfigModels(cfg)
	for _, m := range mediaModels {
		if hasCap(m.Capabilities, cap) && !seen[m.ID] {
			seen[m.ID] = true
			result = append(result, m)
		}
	}

	// 2. Check models discovered from each LLM profile
	for provider, models := range profileModels {
		for _, m := range models {
			caps := classifyModel(m.ID)
			if hasCap(caps, cap) && !seen[m.ID+"@"+provider] {
				seen[m.ID+"@"+provider] = true
				result = append(result, ModelInfo{
					ID:           m.ID,
					Name:         m.Name,
					Provider:     provider,
					Capabilities: caps,
				})
			}
		}
	}

	// 3. For text intent — also include all chat-capable models from profiles
	if intent == IntentText {
		for provider, models := range profileModels {
			for _, m := range models {
				caps := classifyModel(m.ID)
				key := m.ID + "@" + provider
				if !seen[key] {
					// Any model not classified as media-only is probably text-capable
					isMediaOnly := onlyHasCaps(caps, CapImage, CapVideo, CapSTT, CapTTS, CapAudio)
					if !isMediaOnly {
						seen[key] = true
						result = append(result, ModelInfo{
							ID:           m.ID,
							Name:         m.Name,
							Provider:     provider,
							Capabilities: append(caps, CapText),
						})
					}
				}
			}
		}
	}

	return result
}

// mediaConfigModels extracts models from the dedicated Media config section.
func mediaConfigModels(cfg *config.Config) []ModelInfo {
	var models []ModelInfo

	if cfg.Media.ImageModel != "" {
		models = append(models, ModelInfo{
			ID:           cfg.Media.ImageModel,
			Name:         cfg.Media.ImageModel,
			Provider:     cfg.Media.ImageProvider,
			Capabilities: []ModelCapability{CapImage},
		})
	}
	if cfg.Media.VideoModel != "" {
		models = append(models, ModelInfo{
			ID:           cfg.Media.VideoModel,
			Name:         cfg.Media.VideoModel,
			Provider:     cfg.Media.VideoProvider,
			Capabilities: []ModelCapability{CapVideo},
		})
	}
	if cfg.Media.TTSModel != "" {
		models = append(models, ModelInfo{
			ID:           cfg.Media.TTSModel,
			Name:         cfg.Media.TTSModel,
			Provider:     cfg.Media.TTSProvider,
			Capabilities: []ModelCapability{CapTTS, CapAudio},
		})
	}
	if cfg.Media.STTModel != "" {
		models = append(models, ModelInfo{
			ID:           cfg.Media.STTModel,
			Name:         cfg.Media.STTModel,
			Provider:     cfg.Media.STTProvider,
			Capabilities: []ModelCapability{CapSTT},
		})
	}

	return models
}

// hasCap checks if a capability list contains a given cap.
func hasCap(caps []ModelCapability, target ModelCapability) bool {
	for _, c := range caps {
		if c == target {
			return true
		}
	}
	return false
}

// onlyHasCaps checks if all capabilities in the list are within the given whitelist.
func onlyHasCaps(caps []ModelCapability, whitelist ...ModelCapability) bool {
	wl := make(map[ModelCapability]bool, len(whitelist))
	for _, c := range whitelist {
		wl[c] = true
	}
	for _, c := range caps {
		if !wl[c] {
			return false
		}
	}
	return true
}

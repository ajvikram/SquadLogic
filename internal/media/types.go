package media

// Config holds multimodal AI provider settings for STT, TTS, image, and video generation.
type Config struct {
	// Speech-to-Text (transcription)
	STTProvider  string `json:"stt_provider"`             // "openai", "groq", "azure", "custom"
	STTModel     string `json:"stt_model,omitempty"`       // "whisper-1", "whisper-large-v3"
	STTAPIKeyRef string `json:"stt_api_key_ref,omitempty"` // vault reference
	STTBaseURL   string `json:"stt_base_url,omitempty"`    // override API endpoint

	// Text-to-Speech
	TTSProvider  string `json:"tts_provider"`
	TTSModel     string `json:"tts_model,omitempty"`       // "tts-1", "tts-1-hd"
	TTSVoice     string `json:"tts_voice,omitempty"`       // "alloy", "echo", "fable", "onyx", "nova", "shimmer"
	TTSAPIKeyRef string `json:"tts_api_key_ref,omitempty"`
	TTSBaseURL   string `json:"tts_base_url,omitempty"`

	// Image Generation
	ImageProvider  string `json:"image_provider"`
	ImageModel     string `json:"image_model,omitempty"`     // "dall-e-3", "dall-e-2"
	ImageAPIKeyRef string `json:"image_api_key_ref,omitempty"`
	ImageBaseURL   string `json:"image_base_url,omitempty"`

	// Video Generation
	VideoProvider  string `json:"video_provider"`
	VideoModel     string `json:"video_model,omitempty"`
	VideoAPIKeyRef string `json:"video_api_key_ref,omitempty"`
	VideoBaseURL   string `json:"video_base_url,omitempty"`
}

// TranscribeResult is the output from a speech-to-text operation.
type TranscribeResult struct {
	Text     string  `json:"text"`
	Language string  `json:"language,omitempty"`
	Duration float64 `json:"duration,omitempty"` // seconds
}

// SpeechResult is the output from a text-to-speech operation.
type SpeechResult struct {
	AudioBase64 string `json:"audio_base64"` // base64-encoded MP3
	MimeType    string `json:"mime_type"`    // "audio/mpeg"
}

// ImageOptions controls image generation parameters.
type ImageOptions struct {
	Size    string `json:"size"`              // "1024x1024", "1792x1024", "1024x1792"
	Quality string `json:"quality,omitempty"` // "standard" or "hd"
	N       int    `json:"n,omitempty"`       // 1–4 images
	Style   string `json:"style,omitempty"`   // "vivid" or "natural"
}

// ImageResult is the output from an image generation operation.
type ImageResult struct {
	Images        []GeneratedImage `json:"images"`
	RevisedPrompt string           `json:"revised_prompt,omitempty"` // DALL-E 3 may revise the prompt
}

// GeneratedImage holds one generated image (either URL or base64 PNG).
type GeneratedImage struct {
	URL      string `json:"url,omitempty"`
	Base64   string `json:"b64_json,omitempty"`
	MimeType string `json:"mime_type"`
}

// VideoOptions controls video generation parameters.
type VideoOptions struct {
	Duration    string `json:"duration,omitempty"`     // seconds e.g. "5"
	AspectRatio string `json:"aspect_ratio,omitempty"` // "16:9", "9:16", "1:1"
	Quality     string `json:"quality,omitempty"`      // "standard", "hd"
}

// VideoResult is the output from a video generation operation.
type VideoResult struct {
	URL      string  `json:"url,omitempty"`
	Base64   string  `json:"b64,omitempty"`
	MimeType string  `json:"mime_type"`
	Duration float64 `json:"duration_seconds,omitempty"`
	JobID    string  `json:"job_id,omitempty"` // async job ID for polling
	Status   string  `json:"status"`           // "completed", "pending", "failed"
}

// AudioOptions controls audio generation parameters.
type AudioOptions struct {
	Voice  string  `json:"voice,omitempty"`  // "alloy", "echo", "fable", "onyx", "nova", "shimmer"
	Speed  float64 `json:"speed,omitempty"`  // 0.25–4.0, default 1.0 (omitted = API default)
	Format string  `json:"format,omitempty"` // "mp3", "opus", "aac", "flac"
}

// AudioResult is the output from an audio generation operation.
type AudioResult struct {
	AudioBase64 string `json:"audio_base64"` // base64-encoded audio
	MimeType    string `json:"mime_type"`    // "audio/mpeg", "audio/opus", etc.
}

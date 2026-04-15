package media

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/squadlogic/squadlogic/internal/security"
)

// Client handles multimodal AI operations: STT, TTS, image generation, video generation.
type Client struct {
	cfg        Config
	resolveKey func(ref string) string // resolves vault references to plaintext keys
	httpClient *http.Client
}

// New creates a MediaClient with the supplied config and key resolver.
func New(cfg Config, resolveKey func(ref string) string) *Client {
	hc := security.ProxiedHTTPClient()
	hc.Timeout = 300 * time.Second // generous timeout for media operations
	return &Client{cfg: cfg, resolveKey: resolveKey, httpClient: hc}
}

// Available returns true when at least one capability is configured.
func (c *Client) Available() bool {
	return c.cfg.STTProvider != "" || c.cfg.TTSProvider != "" ||
		c.cfg.ImageProvider != "" || c.cfg.VideoProvider != ""
}

// Transcribe converts audio bytes (any format Whisper accepts) into text.
func (c *Client) Transcribe(ctx context.Context, audioBytes []byte, fileName, mimeType string) (*TranscribeResult, error) {
	baseURL := c.sttBaseURL()
	model := c.cfg.STTModel
	if model == "" {
		model = "whisper-1"
	}
	apiKey := c.key(c.cfg.STTAPIKeyRef)

	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("model", model)
	_ = w.WriteField("response_format", "json")
	fw, err := w.CreateFormFile("file", fileName)
	if err != nil {
		return nil, fmt.Errorf("create form file: %w", err)
	}
	if _, err := fw.Write(audioBytes); err != nil {
		return nil, fmt.Errorf("write audio: %w", err)
	}
	w.Close()

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/audio/transcriptions", &buf)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("STT API %d: %s", resp.StatusCode, string(body))
	}

	var result struct {
		Text     string  `json:"text"`
		Language string  `json:"language"`
		Duration float64 `json:"duration"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	return &TranscribeResult{Text: result.Text, Language: result.Language, Duration: result.Duration}, nil
}

// TextToSpeech converts text to speech audio and returns base64-encoded MP3.
func (c *Client) TextToSpeech(ctx context.Context, text, voice string) (*SpeechResult, error) {
	baseURL := c.ttsBaseURL()
	model := c.cfg.TTSModel
	if model == "" {
		model = "tts-1"
	}
	if voice == "" {
		voice = c.cfg.TTSVoice
	}
	if voice == "" {
		voice = "alloy"
	}
	apiKey := c.key(c.cfg.TTSAPIKeyRef)

	bodyMap := map[string]interface{}{
		"model": model,
		"input": text,
		"voice": voice,
	}
	bodyJSON, _ := json.Marshal(bodyMap)

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/audio/speech", bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	audioBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("TTS API %d: %s", resp.StatusCode, string(audioBytes))
	}

	return &SpeechResult{
		AudioBase64: base64.StdEncoding.EncodeToString(audioBytes),
		MimeType:    "audio/mpeg",
	}, nil
}

// GenerateImage creates one or more images from a text prompt.
func (c *Client) GenerateImage(ctx context.Context, prompt string, opts ImageOptions) (*ImageResult, error) {
	baseURL := c.imageBaseURL()
	model := c.cfg.ImageModel
	if model == "" {
		model = "dall-e-3"
	}
	apiKey := c.key(c.cfg.ImageAPIKeyRef)

	if opts.Size == "" {
		opts.Size = "1024x1024"
	}
	if opts.Quality == "" {
		opts.Quality = "standard"
	}
	if opts.N <= 0 {
		opts.N = 1
	}
	// DALL-E 3 supports only n=1; gpt-image-* also only n=1
	if strings.Contains(model, "dall-e-3") || strings.Contains(model, "gpt-image") {
		opts.N = 1
	}

	isGptImage := strings.Contains(model, "gpt-image")

	reqBody := map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"size":   opts.Size,
	}
	// gpt-image-* doesn't support response_format, style, or n>1; DALL-E does
	if !isGptImage {
		reqBody["n"] = opts.N
		reqBody["response_format"] = "b64_json"
		reqBody["quality"] = opts.Quality
		if opts.Style != "" {
			reqBody["style"] = opts.Style
		}
	} else {
		// gpt-image-1 accepts: low, medium, high
		switch opts.Quality {
		case "hd":
			reqBody["quality"] = "high"
		case "standard", "":
			reqBody["quality"] = "medium"
		default:
			reqBody["quality"] = opts.Quality
		}
	}
	bodyJSON, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/images/generations", bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("image API %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Data []struct {
			URL           string `json:"url"`
			B64JSON       string `json:"b64_json"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	var images []GeneratedImage
	revisedPrompt := ""
	for _, d := range result.Data {
		img := GeneratedImage{MimeType: "image/png"}
		if d.B64JSON != "" {
			img.Base64 = d.B64JSON
		} else {
			img.URL = d.URL
		}
		images = append(images, img)
		if d.RevisedPrompt != "" {
			revisedPrompt = d.RevisedPrompt
		}
	}
	return &ImageResult{Images: images, RevisedPrompt: revisedPrompt}, nil
}

// GenerateVideo creates a video from a text prompt.
// Tries multiple endpoint patterns in order:
//  1. /images/generations with video model — works through LiteLLM proxies
//  2. /videos/generations — native OpenAI Sora endpoint (direct API)
// The proxy routes based on the model name (e.g. "sora"), so using /images/generations
// with a video-capable model lets LiteLLM handle the routing.
func (c *Client) GenerateVideo(ctx context.Context, prompt string, opts VideoOptions) (*VideoResult, error) {
	baseURL := c.videoBaseURL()
	model := c.cfg.VideoModel
	if model == "" {
		model = "sora"
	}
	apiKey := c.key(c.cfg.VideoAPIKeyRef)

	if opts.Duration == "" {
		opts.Duration = "5"
	}
	if opts.AspectRatio == "" {
		opts.AspectRatio = "16:9"
	}

	size := aspectToSize(opts.AspectRatio)

	// Base request body — standard /images/generations params only.
	imgBody := map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"size":   size,
		"n":      1,
	}
	if opts.Quality != "" {
		imgBody["quality"] = opts.Quality
	}

	// Extended body for the dedicated /videos/generations endpoint (adds duration).
	vidBody := map[string]interface{}{
		"model":  model,
		"prompt": prompt,
		"size":   size,
		"n":      1,
	}
	if dur, err := strconv.Atoi(opts.Duration); err == nil {
		vidBody["duration"] = dur
	}
	if opts.Quality != "" {
		vidBody["quality"] = opts.Quality
	}

	// Attempt 1: Use /images/generations with the video model.
	// LiteLLM proxies support this endpoint and route by model name.
	// Do NOT send "duration" here — that param is not part of the images API.
	result, err := c.doVideoRequest(ctx, baseURL+"/images/generations", apiKey, imgBody)
	if err == nil {
		return result, nil
	}
	firstErr := err

	// Attempt 2: Try the dedicated /videos/generations endpoint (native Sora API).
	// This endpoint accepts video-specific params like "duration".
	result, err = c.doVideoRequest(ctx, baseURL+"/videos/generations", apiKey, vidBody)
	if err == nil {
		return result, nil
	}

	// Attempt 3: If using a proxy, try OpenAI directly with /images/generations.
	directBase := "https://api.openai.com/v1"
	if baseURL != directBase {
		result, err = c.doVideoRequest(ctx, directBase+"/images/generations", apiKey, imgBody)
		if err == nil {
			return result, nil
		}
	}

	return nil, firstErr
}

// doVideoRequest sends a video generation POST to the given full URL.
func (c *Client) doVideoRequest(ctx context.Context, url, apiKey string, reqBody map[string]interface{}) (*VideoResult, error) {
	bodyJSON, _ := json.Marshal(reqBody)

	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("video API %d: %s", resp.StatusCode, string(respBody))
	}

	// Parse response — supports both images-style and videos-style formats
	var gen struct {
		ID     string `json:"id"`
		Status string `json:"status"`
		URL    string `json:"url"`
		Data   []struct {
			URL           string `json:"url"`
			B64JSON       string `json:"b64_json"`
			RevisedPrompt string `json:"revised_prompt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &gen); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	vr := &VideoResult{
		MimeType: "video/mp4",
		JobID:    gen.ID,
	}

	if gen.URL != "" {
		vr.URL = gen.URL
		vr.Status = "completed"
	} else if len(gen.Data) > 0 {
		if gen.Data[0].URL != "" {
			vr.URL = gen.Data[0].URL
			vr.Status = "completed"
		} else if gen.Data[0].B64JSON != "" {
			vr.Base64 = gen.Data[0].B64JSON
			vr.Status = "completed"
		}
	}

	if vr.Status == "" {
		if gen.Status != "" {
			vr.Status = gen.Status
		} else {
			vr.Status = "pending"
		}
	}
	return vr, nil
}

// aspectToSize converts aspect ratio string to pixel dimensions for the Sora API.
func aspectToSize(ar string) string {
	switch ar {
	case "9:16":
		return "1080x1920"
	case "1:1":
		return "1080x1080"
	default: // 16:9
		return "1920x1080"
	}
}

// --- internal helpers ---

// GenerateAudio creates spoken audio from text.
// For tts-1/tts-1-hd uses /audio/speech; for gpt-audio-* uses /chat/completions with audio modality.
func (c *Client) GenerateAudio(ctx context.Context, text string, opts AudioOptions) (*AudioResult, error) {
	baseURL := c.ttsBaseURL()
	model := c.cfg.TTSModel
	if model == "" {
		model = "tts-1"
	}
	voice := opts.Voice
	if voice == "" {
		voice = c.cfg.TTSVoice
	}
	if voice == "" {
		voice = "alloy"
	}
	format := opts.Format
	if format == "" {
		format = "mp3"
	}
	apiKey := c.key(c.cfg.TTSAPIKeyRef)

	// gpt-audio-* models use the chat completions API with audio modality
	if strings.Contains(strings.ToLower(model), "gpt-audio") {
		return c.generateAudioViaChatCompletions(ctx, baseURL, model, text, voice, format, apiKey)
	}

	// Standard TTS models (tts-1, tts-1-hd) use /audio/speech
	bodyMap := map[string]interface{}{
		"model": model,
		"input": text,
		"voice": voice,
		"response_format": format,
	}
	if opts.Speed > 0 && opts.Speed != 1.0 {
		bodyMap["speed"] = opts.Speed
	}
	bodyJSON, _ := json.Marshal(bodyMap)

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/audio/speech", bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	audioBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("audio API %d: %s", resp.StatusCode, string(audioBytes))
	}

	mimeType := "audio/mpeg"
	switch format {
	case "opus":
		mimeType = "audio/opus"
	case "aac":
		mimeType = "audio/aac"
	case "flac":
		mimeType = "audio/flac"
	}
	return &AudioResult{
		AudioBase64: base64.StdEncoding.EncodeToString(audioBytes),
		MimeType:    mimeType,
	}, nil
}

// generateAudioViaChatCompletions handles gpt-audio-* models that use /chat/completions with audio output.
func (c *Client) generateAudioViaChatCompletions(ctx context.Context, baseURL, model, text, voice, format, apiKey string) (*AudioResult, error) {
	// gpt-audio format mapping: mp3, opus, aac, flac → wav, mp3, flac, opus, pcm16
	audioFmt := "mp3"
	switch format {
	case "opus":
		audioFmt = "opus"
	case "flac":
		audioFmt = "flac"
	case "aac":
		audioFmt = "mp3" // aac not supported by chat completions audio; fallback to mp3
	}
	bodyMap := map[string]interface{}{
		"model":      model,
		"modalities": []string{"text", "audio"},
		"audio": map[string]interface{}{
			"voice":  voice,
			"format": audioFmt,
		},
		"messages": []map[string]interface{}{
			{"role": "user", "content": text},
		},
	}
	bodyJSON, _ := json.Marshal(bodyMap)

	req, err := http.NewRequestWithContext(ctx, "POST", baseURL+"/chat/completions", bytes.NewReader(bodyJSON))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("audio API %d: %s", resp.StatusCode, string(respBody))
	}

	var result struct {
		Choices []struct {
			Message struct {
				Audio struct {
					Data       string `json:"data"`
					Transcript string `json:"transcript"`
				} `json:"audio"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}
	if len(result.Choices) == 0 || result.Choices[0].Message.Audio.Data == "" {
		return nil, fmt.Errorf("no audio in response")
	}

	mimeType := "audio/mpeg"
	switch audioFmt {
	case "opus":
		mimeType = "audio/opus"
	case "flac":
		mimeType = "audio/flac"
	case "wav":
		mimeType = "audio/wav"
	}
	return &AudioResult{
		AudioBase64: result.Choices[0].Message.Audio.Data,
		MimeType:    mimeType,
	}, nil
}

// key resolves a vault reference or returns the ref as-is if it is a plain key.
func (c *Client) key(ref string) string {
	if ref == "" || c.resolveKey == nil {
		return ""
	}
	return c.resolveKey(ref)
}

func (c *Client) sttBaseURL() string {
	if c.cfg.STTBaseURL != "" {
		return strings.TrimRight(c.cfg.STTBaseURL, "/")
	}
	switch c.cfg.STTProvider {
	case "groq":
		return "https://api.groq.com/openai/v1"
	default:
		return "https://api.openai.com/v1"
	}
}

func (c *Client) ttsBaseURL() string {
	if c.cfg.TTSBaseURL != "" {
		return strings.TrimRight(c.cfg.TTSBaseURL, "/")
	}
	return "https://api.openai.com/v1"
}

func (c *Client) imageBaseURL() string {
	if c.cfg.ImageBaseURL != "" {
		return strings.TrimRight(c.cfg.ImageBaseURL, "/")
	}
	return "https://api.openai.com/v1"
}

func (c *Client) videoBaseURL() string {
	if c.cfg.VideoBaseURL != "" {
		return strings.TrimRight(c.cfg.VideoBaseURL, "/")
	}
	return "https://api.openai.com/v1"
}

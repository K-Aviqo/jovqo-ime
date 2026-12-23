package modules

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"jovqo-ime/internal/config"
)

// VoiceProcessor handles spoken punctuation conversion and optional local Whisper ASR transcription.
type VoiceProcessor struct {
	privacy *PrivacyGuard
}

// NewVoiceProcessor constructs the voice helper.
func NewVoiceProcessor(privacy *PrivacyGuard) *VoiceProcessor {
	return &VoiceProcessor{privacy: privacy}
}

// PostProcessText cleans recognized voice transcripts and converts spoken punctuation when enabled.
func (vp *VoiceProcessor) PostProcessText(raw string, cfg config.Config) string {
	s := strings.TrimSpace(raw)
	if s == "" || !cfg.Voice.AutoPunctuation {
		return s
	}
	repl := strings.NewReplacer(
		"逗号", "，",
		"句号", "。",
		"问号", "？",
		"感叹号", "！",
		"冒号", "：",
		"分号", "；",
		"顿号", "、",
		"换行", "\n",
		"新的一行", "\n",
	)
	return repl.Replace(s)
}

// TranscribeWhisper forwards recorded audio to a user-configured local Whisper server (e.g. whisper.cpp server).
// Strictly allows loopback endpoints in Privacy Mode; external endpoints are checked by PrivacyGuard.
func (vp *VoiceProcessor) TranscribeWhisper(audioData []byte, filename string, cfg config.Config) (string, error) {
	endpoint := strings.TrimSpace(cfg.Voice.WhisperEndpoint)
	if endpoint == "" {
		return "", errors.New("未配置本地 Whisper 服务地址")
	}
	isLoopback := strings.HasPrefix(endpoint, "http://127.0.0.1") ||
		strings.HasPrefix(endpoint, "http://localhost") ||
		strings.HasPrefix(endpoint, "http://[::1]")

	if !isLoopback {
		allowed, reason := vp.privacy.AllowOutbound(cfg, "whisper_asr", endpoint)
		if !allowed {
			return "", errors.New(reason)
		}
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("file", filename)
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(audioData); err != nil {
		return "", err
	}
	_ = mw.WriteField("language", "zh")
	_ = mw.WriteField("response_format", "json")
	_ = mw.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", err
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return strings.TrimSpace(string(body)), nil
	}
	return vp.PostProcessText(parsed.Text, cfg), nil
}

// Ollama client for the reader lab: one image and a prompt in, the model's reply text out. Ollama is a local model
// server (default http://localhost:11434); nothing here talks to any other host unless reader.json says so, and the
// lab never sends an image anywhere without the reader's own config naming the host.

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sync/atomic"
	"time"
)

// ollamaChat asks one model about one PNG and returns its reply (as JSON when asJSON, else free text). The temperature is 0 so a run can be repeated.
// lastChatStats is what the server said about the last request's time, for the run log.
var lastChatStats atomic.Value

func ollamaChat(host, model, prompt string, png []byte, timeout time.Duration, options map[string]any, asJSON bool) (string, error) {
	opts := map[string]any{"temperature": 0}
	keep := ""
	for k, v := range options {
		if k == "keep_alive" { // not a model option: how long the server keeps the model loaded after a request (its default is 5 minutes)
			keep, _ = v.(string)
			continue
		}
		opts[k] = v
	}
	req := map[string]any{
		"model":    model,
		"stream":   false,
		"options":  opts,
		"messages": []map[string]any{{"role": "user", "content": prompt, "images": []string{base64.StdEncoding.EncodeToString(png)}}},
	}
	if keep != "" {
		req["keep_alive"] = keep
	}
	if asJSON { // text readers (OCR models that do not follow instructions) are asked for plain text
		req["format"] = "json"
	}
	body, err := json.Marshal(req)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: timeout}).Post(host+"/api/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("ollama at %s: %w (is it running, and is the model pulled?)", host, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama at %s: %s: %s", host, resp.Status, bytes.TrimSpace(raw))
	}
	var out struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	var stats struct {
		LoadDuration       int64 `json:"load_duration"`
		PromptEvalCount    int   `json:"prompt_eval_count"`
		PromptEvalDuration int64 `json:"prompt_eval_duration"`
		EvalCount          int   `json:"eval_count"`
		EvalDuration       int64 `json:"eval_duration"`
	}
	json.Unmarshal(raw, &stats)
	lastChatStats.Store(fmt.Sprintf("load %.0fs, prompt %d tokens in %.0fs, reply %d tokens in %.0fs (%.1f tokens/s)",
		float64(stats.LoadDuration)/1e9, stats.PromptEvalCount, float64(stats.PromptEvalDuration)/1e9, stats.EvalCount, float64(stats.EvalDuration)/1e9,
		float64(stats.EvalCount)/(float64(stats.EvalDuration)/1e9+1e-9)))
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("ollama reply is not JSON: %w", err)
	}
	return out.Message.Content, nil
}

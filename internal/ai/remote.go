package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"cooool-mark/internal/app"
	"cooool-mark/internal/locales"
	"cooool-mark/internal/model"
)

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func openAIURLAllowed(u *url.URL) bool {
	host := u.Hostname()
	if host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		if ip, err := netip.ParseAddr(host); err == nil {
			return ip.IsLoopback() || ip.IsPrivate()
		}
		host = strings.TrimSuffix(strings.ToLower(host), ".")
		return host == "localhost" || strings.HasSuffix(host, ".local")
	default:
		return false
	}
}

func polishOpenAI(ctx context.Context, s model.Settings, in app.PolishInput) (app.Polish, error) {
	baseURL := strings.TrimSpace(s.OpenAIURL)
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	modelName := strings.TrimSpace(s.OpenAIModel)
	if modelName == "" {
		return app.Polish{}, errors.New(locales.AiErrNoOpenAIModel())
	}

	var apiKey string
	if rawKey, err := app.LoadOpenAIKey(); err == nil {
		apiKey = strings.TrimSpace(string(rawKey))
	}

	return polishOpenAICompat(ctx, s, baseURL, apiKey, modelName, in, nil)
}

func polishOpenAICompat(
	ctx context.Context,
	s model.Settings,
	baseURL, apiKey, modelName string,
	in app.PolishInput,
	extraFields map[string]any,
) (app.Polish, error) {
	endpoint := strings.TrimRight(baseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	inst, prompt := buildPolishPrompt(in)
	payload := map[string]any{
		"model": modelName,
		"messages": []chatMessage{
			{Role: "system", Content: inst},
			{Role: "user", Content: prompt},
		},
		"temperature": 0.15,
		"max_tokens":  256,
	}
	for k, v := range extraFields {
		payload[k] = v
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return app.Polish{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return app.Polish{}, err
	}
	if !openAIURLAllowed(req.URL) {
		return app.Polish{}, errors.New(locales.AiErrURLScheme())
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	client := newHTTPClient(s, 0)
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if via[len(via)-1].URL.Scheme == "https" && next.URL.Scheme == "http" {
			return errors.New("HTTPS redirect cannot downgrade to HTTP")
		}
		if !openAIURLAllowed(next.URL) {
			return errors.New(locales.AiErrURLScheme())
		}
		return nil
	}
	resp, err := client.Do(req)
	if err != nil {
		return app.Polish{}, errors.New(locales.AiErrRequestFailed(err.Error()))
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return app.Polish{}, err
	}
	if resp.StatusCode == http.StatusUnauthorized && apiKey == "" {
		return app.Polish{}, errors.New(locales.AiErrNoOpenAIKey())
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return app.Polish{}, errors.New(locales.AiErrAPIStatus(resp.StatusCode, strings.TrimSpace(string(respBytes))))
	}

	var parsed struct {
		Choices []struct {
			Message chatMessage `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		return app.Polish{}, errors.New(locales.AiErrParseResponse(err.Error()))
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return app.Polish{}, errors.New(parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return app.Polish{}, errors.New(locales.AiErrEmptyResult())
	}
	return parsePolishJSON(parsed.Choices[0].Message.Content, in)
}

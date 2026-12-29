// Package assistant talks to a language model the user runs on this computer (/pending 905, ADR-258).
//
// # The method, and whose it is
//
// Nib bundles no model and no inference engine. It speaks the OpenAI-compatible chat API
// (`POST …/v1/chat/completions`, `GET …/v1/models`) that Ollama, LM Studio, llama.cpp's server, LocalAI and vLLM all
// serve — the way Wave Terminal's local-model mode works: the user installs and runs the model server, and the
// application is a client of it. Ollama's address is the default.
//
// # This computer only
//
// The endpoint must be `http://` on a loopback address. That is checked twice: `CheckEndpoint` refuses any other URL
// when the setting is saved and again before every call, and the dialer refuses a connection to any address that is
// not loopback AFTER the name is resolved (`dialLoopback`), so a `localhost` that a hosts file points elsewhere still
// sends nothing off the machine. No proxy is consulted (`Proxy: nil`): `HTTP_PROXY` would otherwise carry a document
// to the proxy. A redirect is not followed. A document's text therefore goes only to a process on this computer.
package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"syscall"
	"time"
)

// DefaultEndpoint is Ollama's OpenAI-compatible chat address.
const DefaultEndpoint = "http://127.0.0.1:11434/v1/chat/completions"

const (
	maxAnswerBytes = 1 << 20 // a model's reply is read to here and no further
	maxModels      = 200
	callTimeout    = 5 * time.Minute // a local model on a CPU is slow; the window says it is working
	listTimeout    = 10 * time.Second
)

// Refusals, each a sentence the window shows as it stands.
var (
	ErrNotLocal    = errors.New("the assistant's address must be on this computer (http://127.0.0.1, http://[::1] or http://localhost) — Nib does not send a document to another machine")
	ErrNoModel     = errors.New("choose a model for the assistant first: Settings → Toggle Features → Advanced features")
	ErrUnreachable = errors.New("nothing answered at the assistant's address — start your model server (for example Ollama) and try again")
)

// CheckEndpoint is the one judgement of an address: http, a loopback host or `localhost`, a path, no user name.
func CheckEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.Opaque != "" || u.Host == "" {
		return nil, ErrNotLocal
	}
	host := u.Hostname()
	if host != "localhost" {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return nil, ErrNotLocal
		}
	}
	return u, nil
}

// dialLoopback refuses, at the socket, any address that is not loopback: the resolved address is what is checked,
// never the name.
func dialLoopback(network, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrNotLocal
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return ErrNotLocal
	}
	return nil
}

// client is the one HTTP client: loopback-only dialer, no proxy, no redirects.
var client = &http.Client{
	Transport: &http.Transport{
		Proxy:       nil,
		DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: dialLoopback}).DialContext,
	},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// Message is one turn of the conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Ask sends the conversation to the model and returns its reply.
func Ask(ctx context.Context, endpoint, model string, messages []Message) (string, error) {
	u, err := CheckEndpoint(endpoint)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(model) == "" {
		return "", ErrNoModel
	}
	body, _ := json.Marshal(map[string]any{"model": model, "messages": messages, "stream": false})
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", ErrNotLocal
	}
	req.Header.Set("Content-Type", "application/json")
	// Wave sends a token the local server ignores; some servers (LM Studio, LocalAI) refuse a request with none.
	req.Header.Set("Authorization", "Bearer local")
	resp, err := client.Do(req)
	if err != nil {
		return "", reachErr(err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return "", reachErr(err)
	}
	if len(raw) > maxAnswerBytes {
		return "", errors.New("the model's answer was longer than Nib reads (1 MiB)")
	}
	if resp.StatusCode != http.StatusOK {
		return "", serverSaid(resp.StatusCode, raw)
	}
	var out struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &out) != nil || len(out.Choices) == 0 {
		return "", errors.New("the model server answered, but not with a chat reply — check that the address ends in /v1/chat/completions")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}

// Models lists the models the server offers, from the `/v1/models` beside the chat address.
func Models(ctx context.Context, endpoint string) ([]string, error) {
	u, err := CheckEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	lu := *u
	lu.RawQuery = ""
	if i := strings.LastIndex(lu.Path, "/chat/completions"); i >= 0 {
		lu.Path = lu.Path[:i] + "/models"
	} else {
		lu.Path = strings.TrimSuffix(lu.Path, "/") + "/models"
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, lu.String(), nil)
	req.Header.Set("Authorization", "Bearer local")
	resp, err := client.Do(req)
	if err != nil {
		return nil, reachErr(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	if resp.StatusCode != http.StatusOK {
		return nil, serverSaid(resp.StatusCode, raw)
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &out) != nil {
		return nil, errors.New("the model server did not list its models")
	}
	names := []string{}
	for _, d := range out.Data {
		if d.ID != "" && len(names) < maxModels {
			names = append(names, d.ID)
		}
	}
	sort.Strings(names)
	return names, nil
}

func reachErr(err error) error {
	if errors.Is(err, ErrNotLocal) {
		return ErrNotLocal
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("the model took longer than Nib waits (five minutes) — try a smaller model or a shorter question")
	}
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	return ErrUnreachable
}

// serverSaid words a refusal from the model server, with its own message when it gave one in the OpenAI shape. The
// message is the server's text, so it is cut short and printed as text.
func serverSaid(code int, raw []byte) error {
	var e struct {
		Error any `json:"error"`
	}
	msg := ""
	if json.Unmarshal(raw, &e) == nil {
		switch v := e.Error.(type) {
		case string:
			msg = v
		case map[string]any:
			msg, _ = v["message"].(string)
		}
	}
	if r := []rune(msg); len(r) > 200 {
		msg = string(r[:200]) + "…"
	}
	if msg == "" {
		return fmt.Errorf("the model server refused the request (HTTP %d) — check the address and the model name", code)
	}
	return fmt.Errorf("the model server said: %s", msg)
}

// Package assistant talks to the language model the user chose (/pending 905, ADR-258, ADR-259).
//
// # The method, and whose it is
//
// Nib bundles no model and no inference engine. It speaks the OpenAI-compatible chat API
// (`POST …/v1/chat/completions`, `GET …/v1/models`) that Ollama, LM Studio, llama.cpp's server, LocalAI and vLLM all
// serve on this computer, and that OpenAI, Anthropic, OpenRouter and other providers serve with an API key — the way
// Wave Terminal's AI modes work: the user runs or chooses the model, and the application is a client of it. Ollama's
// address is the default.
//
// # Where a document may go
//
// The endpoint is `https://` anywhere, or `http://` on a loopback address only (ADR-259): a document and a key are
// never sent in the clear off this computer. `CheckEndpoint` judges the address when the setting is saved and again
// before every call. A plain `http://` call goes through `localClient`, whose dialer refuses any address that is not
// loopback AFTER the name is resolved (`dialLoopback`) and which consults no proxy; an `https://` call goes through
// `cloudClient`, which verifies the provider's certificate and uses the environment's proxy (a proxy sees only the
// host, the TLS stream is end to end). Neither follows a redirect, so the key goes only to the address the user set.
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

	"nib/internal/addrscope"
)

// DefaultEndpoint is Ollama's OpenAI-compatible chat address.
const DefaultEndpoint = "http://127.0.0.1:11434/v1/chat/completions"

const (
	maxAnswerBytes = 1 << 20 // a model's reply is read to here and no further
	maxModels      = 200
	listTimeout    = 10 * time.Second
	maxKeyBytes    = 512
)

// How long a question waits for its answer, in minutes: DefaultMinutes unless the user sets another, from MinMinutes
// to MaxMinutes. A model on a computer with no graphics card reads a document at a few dozen tokens a second (23-32
// measured on an 8-thread laptop, /pending 1037), so a long document takes minutes before the first word arrives.
const (
	DefaultMinutes = 15
	MinMinutes     = 1
	MaxMinutes     = 120
)

// Minutes is the time limit a saved setting means: the default when none was set.
func Minutes(saved int) int {
	if saved == 0 {
		return DefaultMinutes
	}
	return saved
}

// CheckMinutes refuses a time limit outside MinMinutes..MaxMinutes.
func CheckMinutes(n int) error {
	if n < MinMinutes || n > MaxMinutes {
		return ErrMinutes
	}
	return nil
}

// Refusals, each a sentence the window shows as it stands.
var (
	ErrAddress     = errors.New("the assistant's address must start with https://, or be http:// on this computer (127.0.0.1, [::1] or localhost) — Nib does not send a document in the clear to another machine")
	ErrKey         = errors.New("that does not look like an API key: paste the key as the provider shows it")
	ErrNoModel     = errors.New("choose a model for the assistant first: Settings → Toggle Features → Advanced features")
	ErrMinutes     = fmt.Errorf("the time limit is a whole number of minutes from %d to %d", MinMinutes, MaxMinutes)
	ErrUnreachable = errors.New("nothing answered at the assistant's address — start your model server (for example Ollama), or check the address, and try again")
)

// CheckEndpoint is the one judgement of an address: https anywhere, or http on a loopback host or `localhost`; a host,
// no user name.
func CheckEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Opaque != "" || u.Host == "" {
		return nil, ErrAddress
	}
	switch {
	case u.Scheme == "https":
		return u, nil
	case u.Scheme == "http" && addrscope.Loopback(u.Hostname()):
		return u, nil
	}
	return nil, ErrAddress
}

// dialLoopback refuses, at the socket, any address that is not loopback: the resolved address is what is checked,
// never the name. The rule is addrscope's (one table, ADR-009). It guards the plain-http client only.
func dialLoopback(network, address string, _ syscall.RawConn) error {
	if addrscope.RefuseNonLoopbackDialAddress(address) != nil {
		return ErrAddress
	}
	return nil
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

// localClient carries plain http, to this computer only: loopback-only dialer, no proxy, no redirects.
var localClient = &http.Client{
	Transport: &http.Transport{
		Proxy:       nil,
		DialContext: (&net.Dialer{Timeout: 5 * time.Second, Control: dialLoopback}).DialContext,
	},
	CheckRedirect: noRedirect,
}

// cloudClient carries https, to the provider the user set: the certificate is verified as usual, the environment's
// proxy is used, no redirects. A var so the tests can trust their own certificate.
var cloudClient = &http.Client{
	Transport: &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   true,
	},
	CheckRedirect: noRedirect,
}

// clientFor is the one choice of client, by the scheme CheckEndpoint accepted.
func clientFor(u *url.URL) *http.Client {
	if u.Scheme == "https" {
		return cloudClient
	}
	return localClient
}

// authorize sets the one Authorization header: the user's key when there is one, else a token a local server ignores
// (Wave sends one too; LM Studio and LocalAI refuse a request with none).
func authorize(req *http.Request, key string) {
	if key == "" {
		key = "local"
	}
	req.Header.Set("Authorization", "Bearer "+key)
}

// CheckKey is the one judgement of an API key: printable ASCII without spaces, as every provider's keys are, and
// short. It is a header value, so nothing else may reach the request.
func CheckKey(key string) error {
	if len(key) > maxKeyBytes {
		return ErrKey
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 0x21 || key[i] > 0x7e {
			return ErrKey
		}
	}
	return nil
}

// Message is one turn of the conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Ask sends the conversation to the model and returns its reply, waiting at most limit for it. key is the user's API
// key, "" for none.
func Ask(ctx context.Context, endpoint, key, model string, messages []Message, limit time.Duration) (string, error) {
	u, err := CheckEndpoint(endpoint)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(model) == "" {
		return "", ErrNoModel
	}
	body, _ := json.Marshal(map[string]any{"model": model, "messages": messages, "stream": false})
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	slow := fmt.Sprintf("the model took longer than the %s Nib waits — raise the time limit under Settings → Toggle Features → Advanced features, or try a smaller model or a shorter question", limitWords(limit))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return "", ErrAddress
	}
	req.Header.Set("Content-Type", "application/json")
	authorize(req, key)
	resp, err := clientFor(u).Do(req)
	if err != nil {
		return "", reachErr(err, slow)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes+1))
	if err != nil {
		return "", reachErr(err, slow)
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

// anthropicHosts are the hosts whose model list is the Claude API's own rather than an OpenAI-compatible one, and
// anthropicVersion the API version that list is asked under (the Claude API reference, "List Models"). A var so a test
// can name its own server.
var anthropicHosts = map[string]bool{"api.anthropic.com": true}

const anthropicVersion = "2026-10-21"

// Models lists the models the server offers, from the `/v1/models` beside the chat address.
func Models(ctx context.Context, endpoint, key string) ([]string, error) {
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
	// Anthropic's compatibility layer answers the chat call only; its model list is the Claude API's own, which refuses a
	// request without an API version ("anthropic-version: header is required") and gives 20 models a page unless asked.
	anthropic := anthropicHosts[strings.ToLower(lu.Hostname())]
	if anthropic {
		q := lu.Query()
		q.Set("limit", "1000")
		lu.RawQuery = q.Encode()
	}
	ctx, cancel := context.WithTimeout(ctx, listTimeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, lu.String(), nil)
	authorize(req, key)
	if anthropic {
		req.Header.Set("anthropic-version", anthropicVersion)
	}
	resp, err := clientFor(&lu).Do(req)
	if err != nil {
		return nil, reachErr(err, "the model server did not list its models within ten seconds")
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

// limitWords says a time limit as the window shows it: whole minutes as minutes, anything else as Go writes it.
func limitWords(d time.Duration) string {
	if d >= time.Minute && d%time.Minute == 0 {
		if n := int(d / time.Minute); n != 1 {
			return fmt.Sprintf("%d minutes", n)
		}
		return "1 minute"
	}
	return d.String()
}

// reachErr words a failed call; slow is the sentence for a call that ran out of time.
func reachErr(err error, slow string) error {
	if errors.Is(err, ErrAddress) {
		return ErrAddress
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New(slow)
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

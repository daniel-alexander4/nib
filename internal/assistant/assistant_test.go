package assistant

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The plain-http dialer refuses a resolved address that is not loopback, whatever the name was.
func TestTheDialerRefusesAnAddressOffThisComputer(t *testing.T) {
	for _, a := range []string{"10.0.0.1:11434", "192.168.1.2:80", "[2001:db8::1]:80", "8.8.8.8:53", "nonsense"} {
		if err := dialLoopback("tcp", a, nil); !errors.Is(err, ErrAddress) {
			t.Errorf("dial %s = %v, want ErrAddress", a, err)
		}
	}
	for _, a := range []string{"127.0.0.1:11434", "127.9.9.9:1", "[::1]:11434"} {
		if err := dialLoopback("tcp", a, nil); err != nil {
			t.Errorf("dial %s refused: %v", a, err)
		}
	}
}

// ADR-259: https anywhere, plain http on this computer only, never a user name in the address.
func TestAnAddressIsHTTPSOrHTTPOnThisComputer(t *testing.T) {
	for _, ep := range []string{"", "http://192.168.0.9/v1/chat/completions", "http://api.openai.com/v1/chat/completions",
		"http://localhost.evil.com/", "http://u:p@127.0.0.1/", "https://u@api.example.com/v1/chat/completions",
		"127.0.0.1:11434", "http:///v1", "https:///v1", "http://0.0.0.0:11434/", "ftp://127.0.0.1/"} {
		if _, err := CheckEndpoint(ep); !errors.Is(err, ErrAddress) {
			t.Errorf("CheckEndpoint(%q) = %v, want ErrAddress", ep, err)
		}
	}
	for _, ep := range []string{DefaultEndpoint, "http://localhost:1234/v1/chat/completions", "http://[::1]:8080/v1/chat/completions",
		"https://api.openai.com/v1/chat/completions", "https://api.anthropic.com/v1/chat/completions", "https://localhost/v1/chat/completions"} {
		if _, err := CheckEndpoint(ep); err != nil {
			t.Errorf("CheckEndpoint(%q) = %v", ep, err)
		}
	}
}

// Every call judges the address again, before any dial, so a setting that reached the vault some other way sends
// nothing.
func TestACallRefusesAnAddressTheSettingWouldRefuse(t *testing.T) {
	for _, ep := range []string{"http://10.1.2.3:1/v1/chat/completions", "http://u@127.0.0.1:1/v1/chat/completions"} {
		if _, err := Ask(context.Background(), ep, "k", "m", []Message{{Role: "user", Content: "x"}}, time.Minute); !errors.Is(err, ErrAddress) {
			t.Errorf("Ask(%q) = %v, want ErrAddress", ep, err)
		}
		if _, err := Models(context.Background(), ep, "k"); !errors.Is(err, ErrAddress) {
			t.Errorf("Models(%q) = %v, want ErrAddress", ep, err)
		}
	}
}

func TestAKeyIsAHeaderValueAndNothingElse(t *testing.T) {
	for _, k := range []string{"", "sk-proj-abc_DEF-123", "sk-ant-api03-" + strings.Repeat("x", 90)} {
		if err := CheckKey(k); err != nil {
			t.Errorf("CheckKey(%q) = %v", k, err)
		}
	}
	for _, k := range []string{"a b", "sk\r\nX-Evil: 1", "sk\x00", "clé", strings.Repeat("k", maxKeyBytes+1)} {
		if err := CheckKey(k); !errors.Is(err, ErrKey) {
			t.Errorf("CheckKey(%q) = %v, want ErrKey", k, err)
		}
	}
}

// provider is an OpenAI-shaped https server, as a cloud provider serves one, keeping the Authorization it was sent.
type provider struct {
	mu    sync.Mutex
	auths []string
}

func (p *provider) server(t *testing.T, redirectTo string) *httptest.Server {
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.auths = append(p.auths, r.Header.Get("Authorization"))
		p.mu.Unlock()
		if redirectTo != "" {
			http.Redirect(w, r, redirectTo+r.URL.Path, http.StatusTemporaryRedirect)
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			io.WriteString(w, `{"data":[{"id":"gpt-small"}]}`)
		case "/v1/chat/completions":
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"From the cloud."}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

// trusting makes the https client trust the test server's certificate, keeping everything else about it.
func trusting(t *testing.T, ts *httptest.Server) {
	old := cloudClient
	tr := ts.Client().Transport.(*http.Transport).Clone()
	cloudClient = &http.Client{Transport: tr, CheckRedirect: old.CheckRedirect}
	t.Cleanup(func() { cloudClient = old })
}

// An https address is a provider: the key the user saved is the bearer token, at the chat call and the model list, and
// with no key the local placeholder goes instead.
func TestAProviderIsSentTheUsersKey(t *testing.T) {
	p := &provider{}
	ts := p.server(t, "")
	trusting(t, ts)
	ep := ts.URL + "/v1/chat/completions"
	got, err := Ask(context.Background(), ep, "sk-test-1", "gpt-small", []Message{{Role: "user", Content: "hi"}}, time.Minute)
	if err != nil || got != "From the cloud." {
		t.Fatalf("Ask = %q %v", got, err)
	}
	models, err := Models(context.Background(), ep, "sk-test-1")
	if err != nil || len(models) != 1 || models[0] != "gpt-small" {
		t.Fatalf("Models = %v %v", models, err)
	}
	if _, err := Ask(context.Background(), ep, "", "gpt-small", []Message{{Role: "user", Content: "hi"}}, time.Minute); err != nil {
		t.Fatal(err)
	}
	want := []string{"Bearer sk-test-1", "Bearer sk-test-1", "Bearer local"}
	if strings.Join(p.auths, "|") != strings.Join(want, "|") {
		t.Errorf("Authorization sent %q, want %q", p.auths, want)
	}
}

// A provider that redirects is not followed: the key and the document go to the address the user set and nowhere else.
func TestARedirectDoesNotCarryTheKeyOnward(t *testing.T) {
	elsewhere := &provider{}
	other := elsewhere.server(t, "")
	first := &provider{}
	ts := first.server(t, other.URL)
	trusting(t, ts)
	if _, err := Ask(context.Background(), ts.URL+"/v1/chat/completions", "sk-test-2", "m", []Message{{Role: "user", Content: "secret"}}, time.Minute); err == nil {
		t.Error("a redirect was answered as though it were a reply")
	}
	if len(first.auths) != 1 || len(elsewhere.auths) != 0 {
		t.Errorf("the address set heard %d requests, the redirect's target %d; want 1 and 0", len(first.auths), len(elsewhere.auths))
	}
}

// The scheme chooses the client: http the loopback-only one, https the provider one.
func TestTheSchemeChoosesTheClient(t *testing.T) {
	u, _ := CheckEndpoint(DefaultEndpoint)
	s, _ := CheckEndpoint("https://api.openai.com/v1/chat/completions")
	if clientFor(u) != localClient || clientFor(s) != cloudClient {
		t.Error("an http address does not go through the loopback-only client, or an https one through the provider's")
	}
	if localClient.Transport.(*http.Transport).Proxy != nil {
		t.Error("the plain-http client consults a proxy: HTTP_PROXY would carry a document off this computer in the clear")
	}
}

// A question waits as long as its limit and no longer, and the refusal names the limit and where to raise it. The
// same slow model answers under a longer limit, so the short one is what refused.
func TestAnAnswerIsWaitedForAsLongAsTheLimit(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"Late."}}]}`)
	}))
	t.Cleanup(ts.Close)
	ep := ts.URL + "/v1/chat/completions"
	msgs := []Message{{Role: "user", Content: "x"}}
	_, err := Ask(context.Background(), ep, "", "m", msgs, 100*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "longer than the 100ms Nib waits") || !strings.Contains(err.Error(), "raise the time limit") {
		t.Fatalf("a slow model under a 100ms limit = %v, want the limit named and where to raise it", err)
	}
	if got, err := Ask(context.Background(), ep, "", "m", msgs, 5*time.Second); err != nil || got != "Late." {
		t.Fatalf("the same model under a 5s limit = %q %v", got, err)
	}
}

func TestTheTimeLimitIsWholeMinutesFromOneToTwoHours(t *testing.T) {
	for _, n := range []int{0, -1, 121} {
		if !errors.Is(CheckMinutes(n), ErrMinutes) {
			t.Errorf("CheckMinutes(%d) accepted", n)
		}
	}
	for _, n := range []int{1, 15, 120} {
		if err := CheckMinutes(n); err != nil {
			t.Errorf("CheckMinutes(%d) = %v", n, err)
		}
	}
	if Minutes(0) != DefaultMinutes || Minutes(7) != 7 || DefaultMinutes != 15 {
		t.Errorf("Minutes(0) = %d, Minutes(7) = %d, default %d; want 15 when unset", Minutes(0), Minutes(7), DefaultMinutes)
	}
	for d, want := range map[time.Duration]string{time.Minute: "1 minute", 15 * time.Minute: "15 minutes", 1500 * time.Millisecond: "1.5s"} {
		if got := limitWords(d); got != want {
			t.Errorf("limitWords(%s) = %q, want %q", d, got, want)
		}
	}
}

// Anthropic's model list is the Claude API's own: it is asked with an API version and for every model in one page, and
// no other server is sent either (an OpenAI-compatible one has no use for them).
func TestAnthropicsModelListIsAskedWithItsAPIVersion(t *testing.T) {
	var version, limit []string
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version = append(version, r.Header.Get("anthropic-version"))
		limit = append(limit, r.URL.Query().Get("limit"))
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"claude-opus-5-6","display_name":"Claude Opus 5.6"}],"has_more":false}`)
	}))
	defer ts.Close()
	trusting(t, ts)
	ep := ts.URL + "/v1/chat/completions"
	if _, err := Models(context.Background(), ep, "sk-ant-test"); err != nil {
		t.Fatal(err)
	}
	host := strings.Split(strings.TrimPrefix(ts.URL, "https://"), ":")[0]
	anthropicHosts[host] = true
	defer delete(anthropicHosts, host)
	models, err := Models(context.Background(), ep, "sk-ant-test")
	if err != nil || len(models) != 1 || models[0] != "claude-opus-5-6" {
		t.Fatalf("Models = %v %v", models, err)
	}
	if strings.Join(version, "|") != "|"+anthropicVersion || strings.Join(limit, "|") != "|1000" {
		t.Errorf("anthropic-version sent %q and limit %q; want none to another server and %q, 1000 to Anthropic's", version, limit, anthropicVersion)
	}
}

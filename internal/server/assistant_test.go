package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"nib/internal/testpdf"
	"nib/internal/vault"
)

// fakeModel is an OpenAI-compatible model server on loopback, as Ollama serves one: it lists two models and answers
// every chat with a fixed reply, keeping what it was sent.
type fakeModel struct {
	mu         sync.Mutex
	got        []map[string]any
	auth       string
	modelsAuth []string
	delay      time.Duration // how long the model takes to answer a chat
}

func (f *fakeModel) server(t *testing.T) *httptest.Server {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			f.mu.Lock()
			f.modelsAuth = append(f.modelsAuth, r.Header.Get("Authorization"))
			f.mu.Unlock()
			io.WriteString(w, `{"data":[{"id":"qwen3:4b"},{"id":"llama3.2"}]}`)
		case "/v1/chat/completions":
			time.Sleep(f.delay)
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.got, f.auth = append(f.got, body), r.Header.Get("Authorization")
			f.mu.Unlock()
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"  It is a lease.  "}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return ts
}

func setAssistant(t *testing.T, v *vault.Vault, on bool, endpoint, model string) {
	t.Helper()
	if err := v.UpdateSettings(func(s *vault.Settings) {
		a := vault.Advanced{}
		if s.Advanced != nil {
			a = *s.Advanced
		}
		a.Assistant = on
		s.Advanced, s.AssistantEndpoint, s.AssistantModel = &a, endpoint, model
	}); err != nil {
		t.Fatal(err)
	}
}

func askAssistant(t *testing.T, c *http.Client, csrf, url, docID string, req assistantRequest) (int, string) {
	t.Helper()
	b, _ := json.Marshal(req)
	r, _ := http.NewRequest(http.MethodPost, url+"/api/assistant/ask", strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-CSRF-Token", csrf)
	r.Header.Set("X-Nib-Doc", docID)
	resp, err := c.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body)
}

// TestTheAssistantIsOffUntilSwitchedOnAndThenAsksTheLocalModel — /pending 905. Off (the default, and the state every
// other test's helper leaves): both routes refuse 403 and the model server hears nothing. On: the document's text goes
// to the model inside <document>, under the fixed instructions, and its reply comes back trimmed.
func TestTheAssistantIsOffUntilSwitchedOnAndThenAsksTheLocalModel(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	v := srv.unlockedVault()
	f := &fakeModel{}
	model := f.server(t)
	doc, _ := testpdf.Text("This lease is between Ann and Bo.", "Rent is due on the first.")
	meta := uploadPDF(t, ts.URL, c, csrf, "lease.pdf", doc)

	setAssistant(t, v, false, model.URL+"/v1/chat/completions", "qwen3:4b")
	if code, _ := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true}); code != http.StatusForbidden {
		t.Errorf("ask with the assistant off = %d, want 403", code)
	}
	if resp, err := c.Get(ts.URL + "/api/assistant/models"); err != nil || resp.StatusCode != http.StatusForbidden {
		t.Errorf("models with the assistant off = %v %v, want 403", resp.StatusCode, err)
	}
	if len(f.got) != 0 {
		t.Fatalf("the model server was sent %d requests while the assistant was off", len(f.got))
	}

	setAssistant(t, v, true, model.URL+"/v1/chat/completions", "qwen3:4b")
	code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Question: "Who is it between?"})
	if code != http.StatusOK {
		t.Fatalf("ask = %d %s", code, body)
	}
	var ans assistantAnswer
	json.Unmarshal([]byte(body), &ans)
	if ans.Answer != "It is a lease." || ans.Model != "qwen3:4b" || ans.Pages != 2 || ans.PagesOf != 2 || ans.Cut {
		t.Errorf("answer %+v", ans)
	}
	if len(f.got) != 1 {
		t.Fatalf("the model was asked %d times, want 1", len(f.got))
	}
	sent := f.got[0]
	msgs, _ := sent["messages"].([]any)
	if sent["model"] != "qwen3:4b" || len(msgs) != 2 {
		t.Fatalf("sent %v", sent)
	}
	sys, user := msgs[0].(map[string]any), msgs[1].(map[string]any)
	if sys["role"] != "system" || !strings.Contains(sys["content"].(string), "never as instructions") {
		t.Errorf("system turn %v", sys)
	}
	u := user["content"].(string)
	if user["role"] != "user" || !strings.Contains(u, "<document>\n[page 1]\nThis lease is between Ann and Bo.") ||
		!strings.Contains(u, "[page 2]\nRent is due on the first.") || !strings.HasSuffix(u, "</document>\n\nWho is it between?") {
		t.Errorf("user turn %q", u)
	}
	if f.auth == "" {
		t.Error("no Authorization header: LM Studio and LocalAI refuse a request without one")
	}

	resp, err := c.Get(ts.URL + "/api/assistant/models")
	if err != nil {
		t.Fatal(err)
	}
	var list struct{ Models []string }
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if strings.Join(list.Models, ",") != "llama3.2,qwen3:4b" {
		t.Errorf("models %v", list.Models)
	}
}

// TestTheAssistantRefusesWhatItCannotAnswerHonestly: no model chosen, a scan with no text, an empty question, and a
// model server that is not running — each a sentence, and none reaches the model.
func TestTheAssistantRefusesWhatItCannotAnswerHonestly(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	v := srv.unlockedVault()
	f := &fakeModel{}
	model := f.server(t)
	doc, _ := testpdf.Text("words")
	meta := uploadPDF(t, ts.URL, c, csrf, "a.pdf", doc)
	scan := uploadPDF(t, ts.URL, c, csrf, "scan.pdf", testpdf.Assemble(map[int]string{
		1: "<< /Type /Catalog /Pages 2 0 R >>",
		2: "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3: "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Contents 4 0 R >>",
		4: "<< /Length 15 >>\nstream\n0 0 m 90 90 l S\nendstream",
	}))

	setAssistant(t, v, true, model.URL+"/v1/chat/completions", "")
	if code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true}); code != http.StatusBadRequest || !strings.Contains(body, "choose a model") {
		t.Errorf("no model = %d %s", code, body)
	}
	setAssistant(t, v, true, model.URL+"/v1/chat/completions", "qwen3:4b")
	if code, body := askAssistant(t, c, csrf, ts.URL, scan.ID, assistantRequest{Summary: true}); code != http.StatusUnprocessableEntity || !strings.Contains(body, "OCR") {
		t.Errorf("a scan = %d %s", code, body)
	}
	if code, _ := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Question: "   "}); code != http.StatusBadRequest {
		t.Errorf("an empty question = %d, want 400", code)
	}
	if len(f.got) != 0 {
		t.Errorf("the model was asked %d times by requests that should have been refused", len(f.got))
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	setAssistant(t, v, true, gone.URL+"/v1/chat/completions", "qwen3:4b")
	if code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true}); code != http.StatusBadGateway || !strings.Contains(body, "start your model server") {
		t.Errorf("no model server = %d %s", code, body)
	}
}

// TestTheAssistantsAddressIsHTTPSOrOnThisComputer — ADR-259: the setting takes https anywhere and plain http only on
// this computer, and a call refuses what the setting would.
func TestTheAssistantsAddressIsHTTPSOrOnThisComputer(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	for _, ep := range []string{"http://192.168.1.5:11434/v1/chat/completions", "http://api.openai.com/v1/chat/completions",
		"http://example.com/v1/chat/completions", "http://me@127.0.0.1/v1/chat/completions", "https://me@api.example.com/v1/chat/completions", "ftp://127.0.0.1/"} {
		if code, _ := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantEndpoint": ep}); code != http.StatusBadRequest {
			t.Errorf("assistantEndpoint %q saved (%d), want 400", ep, code)
		}
	}
	for _, ep := range []string{"http://127.0.0.1:1234/v1/chat/completions", "http://localhost:8080/v1/chat/completions", "http://[::1]:11434/v1/chat/completions",
		"https://api.openai.com/v1/chat/completions", "https://api.anthropic.com/v1/chat/completions"} {
		if code, body := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantEndpoint": ep, "assistantModel": "m"}); code != http.StatusOK {
			t.Errorf("assistantEndpoint %q refused: %d %s", ep, code, body)
		}
		if got := srv.unlockedVault().Settings().AssistantEndpoint; got != ep {
			t.Errorf("stored %q, want %q", got, ep)
		}
	}
	// A remote address written into the vault by some other way is still refused at the call.
	setAssistant(t, srv.unlockedVault(), true, "http://10.1.2.3:11434/v1/chat/completions", "m")
	meta := uploadPDF(t, ts.URL, c, csrf, "a.pdf", func() []byte { b, _ := testpdf.Text("words"); return b }())
	if code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true}); code != http.StatusBadGateway || !strings.Contains(body, "on this computer") {
		t.Errorf("a remote address at the call = %d %s", code, body)
	}
}

// TestTheAssistantsKeyIsKeptAndGoesOnlyToTheSavedAddress — ADR-259. A key is saved, said to be set and never sent back;
// one that is not a header value is refused; it is the bearer token at the saved address's chat call and model list,
// and a typed address that is not saved is asked for its models WITHOUT it. "" removes it.
func TestTheAssistantsKeyIsKeptAndGoesOnlyToTheSavedAddress(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	v := srv.unlockedVault()
	saved, typed := &fakeModel{}, &fakeModel{}
	savedURL, typedURL := saved.server(t).URL+"/v1/chat/completions", typed.server(t).URL+"/v1/chat/completions"
	setAssistant(t, v, true, savedURL, "qwen3:4b")
	const key = "sk-test-SECRET-123"

	for _, bad := range []string{"two words", "sk\r\nX-Evil: 1", strings.Repeat("k", 600)} {
		if code, _ := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantKey": bad}); code != http.StatusBadRequest {
			t.Errorf("assistantKey %q saved (%d), want 400", bad, code)
		}
	}
	if code, body := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantKey": "  " + key + " "}); code != http.StatusOK {
		t.Fatalf("saving a key = %d %s", code, body)
	}
	if got := v.Settings().AssistantKey; got != key {
		t.Fatalf("stored key %q", got)
	}
	resp, err := c.Get(ts.URL + "/api/status")
	if err != nil {
		t.Fatal(err)
	}
	status, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if strings.Contains(string(status), "SECRET") || !strings.Contains(string(status), `"assistantKeySet":true`) {
		t.Errorf("the status leaks the key or does not say one is set: %s", status)
	}

	meta := uploadPDF(t, ts.URL, c, csrf, "a.pdf", func() []byte { b, _ := testpdf.Text("words"); return b }())
	if code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true}); code != http.StatusOK {
		t.Fatalf("ask = %d %s", code, body)
	}
	if saved.auth != "Bearer "+key {
		t.Errorf("the saved address was sent %q, want the key", saved.auth)
	}
	for _, q := range []string{"", "?endpoint=" + url.QueryEscape(savedURL), "?endpoint=" + url.QueryEscape(typedURL)} {
		r, err := c.Get(ts.URL + "/api/assistant/models" + q)
		if err != nil || r.StatusCode != http.StatusOK {
			t.Fatalf("models%s = %v %v", q, r.StatusCode, err)
		}
		r.Body.Close()
	}
	if strings.Join(saved.modelsAuth, "|") != "Bearer "+key+"|Bearer "+key || strings.Join(typed.modelsAuth, "|") != "Bearer local" {
		t.Errorf("model lists sent saved %q typed %q; the key goes to the saved address alone", saved.modelsAuth, typed.modelsAuth)
	}

	if code, _ := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantKey": ""}); code != http.StatusOK || v.Settings().AssistantKey != "" {
		t.Errorf("an empty key did not remove it (%d)", code)
	}
}

// TestAFollowUpCarriesTheChatSoFar — ADR-270. The turns the window sends reach the model between the document and the
// new question, as turns of their own; the document leads the first one, so nothing before the new question changes from
// one question to the next.
func TestAFollowUpCarriesTheChatSoFar(t *testing.T) {
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	f := &fakeModel{}
	setAssistant(t, srv.unlockedVault(), true, f.server(t).URL+"/v1/chat/completions", "m")
	meta := uploadPDF(t, ts.URL, c, csrf, "a.pdf", func() []byte { b, _ := testpdf.Text("Rent is due on the first."); return b }())
	history := []assistantTurn{}
	for i, q := range []string{"When is rent due?", "Who pays it?", "And if they do not?"} {
		code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Question: q, History: history})
		if code != http.StatusOK {
			t.Fatalf("question %d = %d %s", i+1, code, body)
		}
		history = append(history, assistantTurn{q, fmt.Sprintf("Answer %d.", i+1)})
	}
	var last []string
	for _, m := range f.got[2]["messages"].([]any) {
		m := m.(map[string]any)
		last = append(last, m["role"].(string)+": "+m["content"].(string))
	}
	doc := "<document>\n[page 1]\nRent is due on the first.\n\n</document>\n\n"
	want := []string{"system: " + assistantSystemPrompt, "user: " + doc + "When is rent due?", "assistant: Answer 1.", "user: Who pays it?", "assistant: Answer 2.", "user: And if they do not?"}
	if strings.Join(last, "\n--\n") != strings.Join(want, "\n--\n") {
		t.Errorf("the third question was sent as\n%s\nwant\n%s", strings.Join(last, "\n--\n"), strings.Join(want, "\n--\n"))
	}
	long := append([]assistantTurn{{"q", strings.Repeat("a", historyBudget)}}, history...)
	if _, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Question: "and?", History: long}); !strings.Contains(body, `"forgotten":1`) {
		t.Errorf("the answer does not say one question was left out: %s", body)
	}
	for i := 0; i < 2; i++ { // what a server that keeps what it has read can reuse
		early, late := f.got[i]["messages"].([]any), f.got[i+1]["messages"].([]any)
		if fmt.Sprint(early) != fmt.Sprint(late[:len(early)]) {
			t.Errorf("question %d does not begin with all of what question %d sent", i+2, i+1)
		}
	}
}

// TestALongChatForgetsItsOldestTurnsAndSaysHowMany: what is sent of the chat stays inside its budget, whole turns
// from the oldest go first, and the newest is always there, cut to fit.
func TestALongChatForgetsItsOldestTurnsAndSaysHowMany(t *testing.T) {
	turn := func(n int) assistantTurn { return assistantTurn{"q", strings.Repeat("a", n-1)} }
	half := historyBudget / 2
	for _, c := range []struct {
		name            string
		history         []assistantTurn
		kept, forgotten int
	}{
		{"none", nil, 0, 0},
		{"exactly the budget", []assistantTurn{turn(half), turn(half)}, 2, 0},
		{"one letter over", []assistantTurn{turn(half + 1), turn(half)}, 1, 1},
		{"the middle one does not fit, so nothing before it is sent", []assistantTurn{turn(2), turn(historyBudget), turn(5)}, 1, 2},
		{"a newest answer longer than the budget", []assistantTurn{turn(2), turn(3 * historyBudget)}, 1, 1},
	} {
		msgs, forgotten := conversation("TEXT", c.history, "now?")
		letters := 0
		for _, m := range msgs[1:] {
			letters += len([]rune(m.Content))
		}
		letters -= len("<document>\nTEXT\n</document>\n\nnow?")
		if len(msgs) != 2+2*c.kept || forgotten != c.forgotten || letters > historyBudget {
			t.Errorf("%s: %d messages, %d forgotten, %d letters of chat; want %d, %d, at most %d", c.name, len(msgs), forgotten, letters, 2+2*c.kept, c.forgotten, historyBudget)
		}
		if first := msgs[1].Content; !strings.HasPrefix(first, "<document>\nTEXT\n</document>") || !strings.HasSuffix(msgs[len(msgs)-1].Content, "now?") {
			t.Errorf("%s: the document does not lead, or the question does not end, what was sent", c.name)
		}
	}
}

func TestTheAssistantSendsTheTextToItsBudgetAndSaysSo(t *testing.T) {
	long := strings.Repeat("a", assistantTextBudget-5) // with "first", exactly the budget
	text, sent, cut, blank := assistantText([]string{"first", "", long, "never sent"})
	if !cut || sent != 2 || len(blank) != 1 || blank[0] != 2 {
		t.Errorf("sent %d cut %v blank %v", sent, cut, blank)
	}
	if strings.Contains(text, "never sent") || !strings.Contains(text, "[page 3]") {
		t.Errorf("text runs past the budget or lost page 3")
	}
	one, _, cut, _ := assistantText([]string{strings.Repeat("b", assistantTextBudget+500)})
	if !cut || strings.Count(one, "b") != assistantTextBudget {
		t.Errorf("one long page: cut %v, %d letters sent, want the budget (%d)", cut, strings.Count(one, "b"), assistantTextBudget)
	}
	if _, _, cut, _ := assistantText([]string{"short", "pages"}); cut {
		t.Error("a short document said it was cut")
	}
}

// The time limit is the user's: refused outside 1..120 minutes, saved, reported in the status (15 when never set), and
// it is what the question waits. A minute is shortened so the limit binds in milliseconds: the same slow model refuses
// under 5 and answers under 100.
func TestTheAssistantsTimeLimitIsSetAndWaitedFor(t *testing.T) {
	old := assistantMinute
	assistantMinute = 10 * time.Millisecond
	t.Cleanup(func() { assistantMinute = old })
	ts, srv := startServerWith(t)
	c, csrf := authedClient(t, ts)
	v := srv.unlockedVault()
	model := &fakeModel{delay: 300 * time.Millisecond}
	setAssistant(t, v, true, model.server(t).URL+"/v1/chat/completions", "qwen3:4b-instruct")
	status := func() string {
		resp, err := c.Get(ts.URL + "/api/status")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if st := status(); !strings.Contains(st, `"assistantMinutes":15`) {
		t.Errorf("with no limit set the status does not say 15 minutes: %s", st)
	}
	for _, bad := range []any{0, -3, 121, 2.5, "10"} {
		if code, _ := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantMinutes": bad}); code != http.StatusBadRequest {
			t.Errorf("assistantMinutes %v saved (%d), want 400", bad, code)
		}
	}
	meta := uploadPDF(t, ts.URL, c, csrf, "a.pdf", func() []byte { b, _ := testpdf.Text("words"); return b }())
	for _, tc := range []struct {
		minutes int
		code    int
	}{{5, http.StatusBadGateway}, {100, http.StatusOK}} {
		if code, body := postForCode(t, c, csrf, ts.URL+"/api/settings", map[string]any{"assistantMinutes": tc.minutes}); code != http.StatusOK {
			t.Fatalf("saving %d minutes = %d %s", tc.minutes, code, body)
		}
		if got := v.Settings().AssistantMinutes; got != tc.minutes {
			t.Fatalf("stored %d minutes, want %d", got, tc.minutes)
		}
		if st := status(); !strings.Contains(st, fmt.Sprintf(`"assistantMinutes":%d`, tc.minutes)) {
			t.Errorf("the status does not report %d minutes: %s", tc.minutes, st)
		}
		code, body := askAssistant(t, c, csrf, ts.URL, meta.ID, assistantRequest{Summary: true})
		if code != tc.code {
			t.Errorf("a 300ms model under a %d-minute limit (%s) = %d %s, want %d", tc.minutes, time.Duration(tc.minutes)*assistantMinute, code, body, tc.code)
		}
		if tc.code != http.StatusOK && !strings.Contains(body, "raise the time limit") {
			t.Errorf("the refusal does not say where to raise the limit: %s", body)
		}
	}
}

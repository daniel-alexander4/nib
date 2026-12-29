# ADR-258 — the assistant is a model the user runs on this computer, switched on in Settings

**Status:** accepted
**Date:** 2026-12-29
**Context:** `/pending 905`. Dan, 2026-12-29: *"figure out how waveterminal is shipping with a local LLM and utilize
the same method. #5 needs to be completely optional and only enabled through a toggle in settings."* Read that day
(docs.waveterm.dev/waveai-modes; legacydocs.waveterm.dev/features/supportedLLMs/ollama): Wave bundles **no** model and
no inference engine. Its local mode is a client of a server the user runs (Ollama, LM Studio, llama.cpp, LocalAI,
vLLM), configured with `ai:apitype: "openai-chat"`, `ai:model`, the full `ai:endpoint`
(`http://localhost:11434/v1/chat/completions`) and a token the local server ignores. So "ships with a local LLM" is a
client, not a model; that is the method adopted. Every competitor's assistant in the README sends the document to a
cloud model.

**Decision.**

1. **An Advanced feature, `assistant`, off by default and never seeded on** (`vault.Advanced.Assistant`,
   `featAssistant`). Off refuses both routes (403, `refuseIfOff`) and hides the File group and the Settings fields
   (`data-adv="assistant"`).
2. **`internal/assistant` is the one client**: OpenAI-compatible `POST …/chat/completions` (non-streaming) and
   `GET …/models`, `Authorization: Bearer local`. Defaults to Ollama's address; model chosen from the server's list.
3. **This computer only, at three places**: `CheckEndpoint` (http, loopback IP or `localhost`, no user info) when the
   setting is saved AND at every call; the dialer's `Control` refuses any resolved address that is not loopback; the
   transport has `Proxy: nil` and redirects are not followed. No cloud key is accepted (unlike Wave) — a decision at
   rung 2, reversible.
4. **The server makes the call, never the page**: the page's CSP is unchanged. Text comes through `pdfops.SearchText`,
   pages headed `[page N]`, cut at 48,000 runes (`cut` in the answer); pages with no text are named; a scan with none
   is refused with the OCR pointer. A fixed system prompt treats the document as data.
5. **The answer is text**: written with `textContent`, never markup; the window says which model answered, from how
   many pages, and that a model can be wrong.

**Consequences.** Questions and summaries about a document with no network at all. Not built: streaming, a
conversation history, selection-scoped questions, cloud providers, `nib ask`. Not verified against a real Ollama on the
build machine (none installed): the tests drive an OpenAI-shaped fake server on loopback.

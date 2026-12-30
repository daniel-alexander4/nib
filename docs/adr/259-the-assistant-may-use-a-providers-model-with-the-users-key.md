# ADR-259 — the assistant may use a provider's model, with the user's key

**Status:** accepted
**Date:** 2026-12-29
**Supersedes:** ADR-258 §3 ("this computer only … no cloud key is accepted") and its consequence "not built: cloud
providers". The rest of ADR-258 stands.
**Context:** Dan, 2026-12-29, on ADR-258's parked question (local only, or cloud providers too): *"they should have
option add use cloud providers. no warning necessary."* Wave Terminal's AI modes take a provider's address and a key
(`ai:endpoint`, `ai:apitoken`) as well as a local server; that is the method ADR-258 adopted, now in full. OpenAI,
Anthropic (its OpenAI SDK compatibility layer), OpenRouter and others serve the same OpenAI-compatible
`…/chat/completions`, so one client still covers them all.

**Decision.**

1. **An address is `https://` anywhere, or `http://` on a loopback address** (`assistant.CheckEndpoint`, at save and
   at every call; one refusal, `ErrAddress`). A document and a key never travel in the clear off this computer. A LAN
   model server over plain http is refused: declared, reversible.
2. **The scheme chooses the client** (`clientFor`): http → `localClient` (the loopback `Control` hook through
   `addrscope.RefuseNonLoopbackDialAddress`, `Proxy: nil`, ADR-258 unchanged); https → `cloudClient` (certificate
   verified as Go does by default, `http.ProxyFromEnvironment` — a proxy sees the host, not the stream). Neither follows
   a redirect, so the key and the document go only to the address set.
3. **One key, in the vault** (`vault.Settings.AssistantKey`, encrypted with the rest). Saved through `/api/settings`
   `assistantKey` ("" removes it), judged by `assistant.CheckKey` (printable ASCII, no space, ≤ 512 bytes — it is a
   header value). The window is told only `assistantKeySet`; the key is never sent back, logged or put in a refusal.
   It is the bearer token (`authorize`), else the `local` placeholder.
4. **The key goes with the SAVED address only**: `GET /api/assistant/models?endpoint=` for a typed address that is not
   the saved one is asked without it.
5. **No warning** (Dan): the switch's help says the text goes to the address set; README's *What leaves your
   computer* row names both destinations, as documentation.

**Consequences.** A user without a local model can use a provider's. The text budget stays 48,000 runes for both, so
an answer does not depend on where it came from. *Find models* may get no list from a provider whose `/models` wants
another header; the model's name is then typed. Not verified against a real provider (no key on the build machine):
the tests drive an OpenAI-shaped `httptest` TLS server.

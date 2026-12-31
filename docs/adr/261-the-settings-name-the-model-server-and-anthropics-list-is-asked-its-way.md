# ADR-261 — the settings name the model server, and Anthropic's model list is asked its own way

**Status:** accepted
**Date:** 2026-12-30
**Extends:** ADR-259 (one OpenAI-compatible client, a provider's key in the vault). Nothing there changes: the address
rules, the key's handling and the chat call stand.
**Context:** Dan, 2026-12-30, on the Assistant card: *"This is ugly and hard to use and when I put in anthropic, it's not
retrieving a list of models"*. The card was four inline labels wrapping at whatever width they met, a key field shown
for a model on this computer that takes none, and a paragraph listing five addresses to copy by hand. Anthropic's
OpenAI-compatible layer answers the chat call with a bearer key, but its `GET /v1/models` is the Claude API's own: with
no `anthropic-version` header it answers "anthropic-version: header is required" (measured against api.anthropic.com),
and it returns 20 models a page unless asked for more (the Claude API reference, "List Models").

**Decision.**

1. **A model server choice fills the address.** `#assistantProvider` offers Ollama and LM Studio on this computer,
   OpenAI, Anthropic, OpenRouter and another address. `ASSISTANT_SERVERS` (web/app.js) is the one table of their chat
   addresses and one-line hints. Nothing new is stored: the choice is read back from the saved address
   (`assistantServerOf`), so a hand-typed address that matches a row shows that row. Ollama's row stores "", the
   default address. Choosing a server saves its address and empties the model, since a model named for one server
   means nothing to another.
2. **The key row shows only where a key can go**: an `https://` address, or while a key is saved (so it can be
   removed). `paintAssistantServer` is its one writer.
3. **The list is a choice under the field.** Find models fills `#assistantModelPick`, shown once something was found;
   choosing from it saves the model. The datalist is gone (it showed nothing until the field was pressed).
4. **One layout:** a label column and a control column (`.assistantset`, a grid), one column below 520px.
5. **Anthropic's list is asked its way, in the client.** `assistant.Models` adds `anthropic-version` and `limit=1000`
   for a host in `anthropicHosts` (api.anthropic.com) and for no other server. The key still goes as a bearer token,
   which the Claude API accepts. This is the client's one provider-specific line; Nib does not switch to Anthropic's
   SDK (the client stays provider-neutral, ADR-259).

**Consequences.** `TestAnthropicsModelListIsAskedWithItsAPIVersion` holds both halves (sent to Anthropic, not to another
server); `test/jsdom/assistant.test.mjs` drives the choice, the key row and the list; `test/ui/assistantdrawer.test.mjs`
measures the two layouts. A provider whose list needs another header gets its own row in `anthropicHosts`' place only
with a new ADR.

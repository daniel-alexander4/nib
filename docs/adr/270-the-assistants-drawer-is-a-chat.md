# ADR-270 — the assistant's drawer is a chat

**Status:** accepted
**Date:** 2026-12-31
**Supersedes:** ADR-260's drawer contents only (one question box, one answer place) and its "Ctrl+Enter in the question
asks". The card, the drawer, how it opens and closes, and the routes stand.
**Context:** Dan, 2026-12-31: *"make the AI drawer look like a text chat, with a textbox at bottom where I can ask the
question, the question displayed in a bubble on the right of the chat box and the answer displayed in a bubble on the
left. Q bubbles should have a colored background, A bubbles just white."*

**Decision.**

1. **The chat takes the drawer's height, and the box is at the bottom.** `#assistantChat` is a `role="log"` list of
   lines, each added by `chatLine`: a question bubble on the right, its answer's bubble on the left, and a small note
   under the answer with the model, the pages and the document it read (ADR-001: the document is the one in front when
   the question was asked).
2. **Colours.** A question is on the theme's `--blue` with `--question-text`; an answer is white in both themes, with
   fixed dark text, because a white bubble with the dark theme's light text could not be read. Both pass 4.5:1.
3. **Enter asks and Shift+Enter starts a new line**, as in any chat. An Enter that accepts an input method's word does
   neither. The box is emptied when the question is asked.
4. **A refusal is an answer's bubble**, and the question goes back in the box to be asked again.
5. **A long answer is shown from its start**, under its question, not scrolled to its end.
6. **Looks, not memory.** Each question still goes to the model on its own with the document's text. The drawer says so,
   because a chat invites "and what about the second one?". Sending the conversation is /pending 1037.

**Consequences.** The chat lives in the window and nowhere else: a reload empties it, and nothing is stored. It is one
chat for the window, not one for each document, which is why every answer names its document.
`test/jsdom/assistant.test.mjs` drives it; `test/ui/assistantdrawer.test.mjs` measures the sides, the colours and the
contrast in both themes at a desktop's and a phone's width.

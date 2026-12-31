# ADR-270 — the assistant's drawer is a chat

**Status:** accepted
**Date:** 2026-12-31
**Supersedes:** ADR-260's drawer contents only (one question box, one answer place, "one answer is kept, not a
conversation") and its "Ctrl+Enter in the question
asks". The card, the drawer, how it opens and closes, and the routes stand.
**Context:** Dan, 2026-12-31: *"make the AI drawer look like a text chat, with a textbox at bottom where I can ask the
question, the question displayed in a bubble on the right of the chat box and the answer displayed in a bubble on the
left. Q bubbles should have a colored background, A bubbles just white."*

**Decision.**

1. **The chat takes the drawer's height, and the box is at the bottom.** `#assistantChat` is a `role="log"` list of
   lines, each added by `chatLine`: a question bubble on the right, its answer's bubble on the left, and a small note
   under the answer only when the model was not given something: a document cut to its start, pages with no text, or
   earlier questions left out. The drawer explains nothing else (Dan: *"remove the extraneous explanation in the chat
   window"*): no hint lines, and the model is named in Settings. `#assistantAbout` names the document (ADR-001).
2. **Colours.** A question is on the theme's `--blue` with `--question-text`; an answer is white in both themes, with
   fixed dark text, because a white bubble with the dark theme's light text could not be read. Both pass 4.5:1.
3. **Enter asks and Shift+Enter starts a new line**, as in any chat. An Enter that accepts an input method's word does
   neither. The box is emptied when the question is asked.
4. **A refusal is an answer's bubble**, and the question goes back in the box to be asked again.
5. **A long answer is shown from its start**, under its question, not scrolled to its end.
6. **A question carries the chat so far** (Dan, the same day: *"every AI session needs to build context so I can refer
   to the previous answers in my next question"*). The window sends the answered turns with each question, and
   `conversation` (internal/server/assistant.go) builds what the model is given: the instructions, the document at the
   head of the first turn, the earlier questions and answers, the new question. A question that was refused is no turn.
7. **The document leads and does not move.** Everything sent for one question is the beginning of what is sent for the
   next, so a server that keeps what it has read (Ollama and llama.cpp do) reads only the new turns. On a computer
   with no graphics card that is seconds against minutes.
8. **The chat has its own budget**, `historyBudget`, 8,000 runes beside the text's 48,000. Past it the oldest turns are
   left out whole and the note under the answer says how many; the newest is always sent, cut to fit. The two budgets
   together stay inside the 16,384-token context the README tells an Ollama user to set. Past a model's context it is
   the start of the conversation that is lost, and here that is the document.
9. **One chat for each document**, kept on its view (`chatOf`): switching tabs switches the chat, an answer lands in the
   chat it was asked in, and one document's questions never go to the model with another's. *New chat* starts over.

**Consequences.** The chat lives in the window and nowhere else: closing the document or reloading the window ends it,
and nothing is stored. With a provider's model, the earlier questions and answers are sent again with each question, to
the same address and under the same key as before; the README's network table says so.
**Declared.** With Ollama's default 4,096-token context a long chat about a document that only just fitted pushes the
document out, and nothing tells Nib. The README's setting is the remedy.
`test/jsdom/assistant.test.mjs` drives it; `test/ui/assistantdrawer.test.mjs` measures the sides, the colours and the
contrast in both themes at a desktop's and a phone's width, and holds two documents' chats apart.

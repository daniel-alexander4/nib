# ADR-260 — the assistant is a card in the window's corner that opens a drawer

**Status:** accepted
**Date:** 2026-12-30
**Supersedes:** ADR-258's placement of the assistant in the File tab ("File → Ask the Assistant"). Everything else in
ADR-258 and ADR-259 stands: the switch, the routes, the address rules and the key.
**Context:** Dan, 2026-12-30: *"if the ai assistant is enabled, a small card should float in the bottom right of the nib
window. When I click it it should slide a drawer out from the right side with a place for me to ask my question and a
place to display the answer"*. A question to a model is something a reader does beside the document while reading it.
In the File tab the question, the answer and the document were never on screen together once another tab was chosen,
and a forty-line answer was squeezed into a menu column.

**Decision.**

1. **One surface.** `#assistantLauncher`, a button fixed to the window's bottom-right corner, and `#assistantDrawer`, an
   `aside` fixed to the right edge and the full height of the window, are both `data-adv="assistant"`: `applyAdvanced`
   shows them with the switch and hides them without it, and the File-tab group is removed rather than kept as a
   second door to the same question (ADR-009). The question, Ask, Summarise, the status and the answer keep their ids.
2. **Not a modal.** The document stays in reach beside the drawer, so focus is not trapped and there is no scrim.
   Opening focuses the question; ✕, Escape inside the drawer, and the card again close it, and focus goes back to the
   card when it was in the drawer. `setAssistantOpen` is the ONE writer of the open state (`.open`, `inert`, the card's
   `aria-expanded`). Closed, the drawer is off the screen, `visibility: hidden` and `inert`, so Tab never reaches it;
   the slide is skipped under `prefers-reduced-motion`. Ctrl+Enter in the question asks.
3. **The answer has its own place**, the drawer's remaining height, scrolled, its text written as text (ADR-258).
4. **It names the document.** `paintAssistantAbout`, called from `setDocControls`, says which document a question would
   be about; the note under an answer names the document it was asked of, captured at the press (ADR-001), since the
   answer can land after another tab is in front.
5. **The corner is shared.** z-index 50: above the page overlays and `#noticeStack`, below Open…'s panel, the modals,
   the overlays and the toast. While the card shows (`body.assistant-on`) the corner's notices stand above it, so
   neither covers the other. Presentation hides both.

**Consequences.** `test/jsdom/assistant.test.mjs` drives the card and the drawer; `test/ui/assistantdrawer.test.mjs`
measures them in a real window (the corner, the slide, focus, the notices above the card, a phone's width). One
answer is kept, not a conversation; a follow-up question is a new question (/pending 1037 holds conversation).

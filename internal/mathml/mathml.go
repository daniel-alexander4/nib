// Package mathml will hold the closed MathML node tree a formula is carried as once the parser is sure (PLAN-pdf-maths
// D7's tree pin, P03.S01/P04): elements from an enum and leaf text, never a markup string. It is a leaf — it imports
// nothing of nib's — so `docmodel`, `mathgeom` and the html writer can all name it. Empty until P03.S01 (P02.S01 makes
// it exist so the model can point at its home).
package mathml

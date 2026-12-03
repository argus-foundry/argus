## Context

Work cards use the shared response queue and the revision-checked FYI actions endpoint.

## Goals / Non-Goals

An action or todo note can queue feedback. Done, Dropped, and Start it continue to carry optional notes according to their existing semantics.

## Decisions

Send work feedback as a comment on the existing endpoint. Commit the receipt and pending coordinator notice together. An open item keeps its current revision and lifecycle state. An existing unqueued note or a note held after a revision conflict can be explicitly queued from its card.

Fold a queued card after the navigation or toolbar click takes effect. Folding earlier can move the control under the pointer as the page scrolls.

## Risks / Trade-offs

Receipt replay precedes current item checks so a lost response can be reconciled even after closure. A fresh note rejected after closure remains in the existing copyable recovery row.

## Context

The browser currently scrolls cards in the document viewport. The sticky footer spans that viewport and intercepts taps when a choice scrolls underneath it.

## Goals / Non-Goals

Keep the submit controls visible while the phone board scrolls. Preserve the animated answer receipt, focus hand-off, and live scroll restoration.

## Decisions

Give the phone board a bounded scroll area between the page header and submit bar. Use that scroll area for card navigation, board resets, and live scroll preservation. Keep the receipt flight in document coordinates because it renders in the document overlay.

## Risks / Trade-offs

A card can grow taller than the available space. Tests must scroll to choices on consecutive cards with the submit bar on screen.

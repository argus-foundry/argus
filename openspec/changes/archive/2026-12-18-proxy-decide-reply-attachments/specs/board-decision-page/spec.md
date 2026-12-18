## ADDED Requirements

### Requirement: Reply image routes through the Decide proxy

The Argus Decide proxy SHALL forward `PUT /api/v1/boards/{board}/items/{item}/reply-attachments/{attachment}` and `GET /api/v1/boards/{board}/receipts/{principal}/{action}/attachments/{attachment}` under the existing exact-path, scoped review-session and origin rules. It SHALL preserve the browser's Origin, CSRF, content type and expected revision headers and pass through Takk's CSP. The upload route SHALL accept bodies through 2.5 MiB at the proxy and return 413 above that limit. Takk SHALL continue to enforce its own upload limit. The proxy cap SHALL apply only to the upload route.

#### Scenario: Paste a screenshot in framed Decide

- **WHEN** a reviewer pastes a supported screenshot from the Argus Projects frame and Decide stages its image bytes
- **THEN** the PUT reaches Takk with the scoped review cookie and upload headers, and same-origin and blob image previews are permitted by Takk's CSP

#### Scenario: Reject an oversized upload

- **WHEN** a staged upload exceeds 2.5 MiB, including when the request has no declared length
- **THEN** Argus returns 413 before forwarding it

#### Scenario: Fetch a receipt image

- **WHEN** Decide fetches a receipt image
- **THEN** the proxy forwards the scoped review cookie, strips any bearer authorization, and preserves Takk's authorization result and image content type

#### Scenario: Browser storage refuses a pasted screenshot

- **WHEN** a reviewer pastes a supported screenshot in framed Decide and the browser refuses local draft storage
- **THEN** embedded Takk v1.7.1 keeps the image available in page memory so the reviewer can preview, stage and submit it through Argus

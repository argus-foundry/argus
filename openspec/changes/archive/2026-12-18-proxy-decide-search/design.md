## Design

The proxy matches exact paths before forwarding. `/api/v1/search` has no path parameters, so it joins the existing exact GET list (`/api/v1/boards`, `/api/v1/events`). The reverse proxy forwards the raw query unchanged. Argus strips bearer credentials and forwards only the `board_review` cookie, so Takk decides authorization: a request without a valid scoped review cookie gets Takk's 401.

## ADDED Requirements

### Requirement: Search route through the Decide proxy

The Argus Decide proxy SHALL forward `GET /api/v1/search` under the existing exact-path and scoped review-session rules, with the query string passed through unchanged. It SHALL strip bearer credentials and forward only the scoped review cookie, so Takk rejects a request without a valid review session. Other methods and sub-paths SHALL return 404.

#### Scenario: Search from Decide through Argus

- **WHEN** a reviewer searches from Decide opened through Argus
- **THEN** the GET reaches Takk with its query string and the scoped review cookie

#### Scenario: Search without a review session

- **WHEN** a request to the search route carries only a bearer token
- **THEN** the bearer is stripped and Takk's 401 is returned

#### Scenario: Other search routes

- **WHEN** a non-GET request or a sub-path of the search route is sent
- **THEN** Argus returns 404

## MODIFIED Requirements

### Requirement: Daemon-served decision page

The daemon SHALL serve Takk's phone-width Decide page through the allowlisted same-origin proxy at `GET /decide`. The shell SHALL be available before the Takk browser session is established and SHALL contain no board data or credentials. The browser SHALL load page resources and make board requests through the same origin. It SHALL safely render authored board text including paragraphs, lists, paired bold spans and inline code.

#### Scenario: Shell without data

- **WHEN** a client requests `/decide` with no credentials
- **THEN** the proxied Takk page shell is served and contains no board data, item ids or tokens

#### Scenario: No third-party requests

- **WHEN** the page loads
- **THEN** it issues no request to any external host, including web-font hosts

#### Scenario: Hostile board text

- **WHEN** an item subject, body, option or note contains markup such as `<img onerror=…>`
- **THEN** it is displayed as literal text and nothing executes

### Requirement: Scoped launch and session

The browser SHALL remove the launch fragment from the address bar and history before exchanging the one-time ticket with Takk through the Argus proxy. Takk SHALL establish the browser session with its scoped HttpOnly cookie. A fresh ticket SHALL replace the previous session. TUI and phone launches SHALL use the same scoped Takk session contract. Optional board and item fragment fields SHALL select initial focus without granting access. The session SHALL cover only the boards visible at launch and requests SHALL continue to honor current board visibility. The page SHALL never read the Argus PWA device credential, and the ticket and session credential SHALL stay out of query strings, browser storage accessible to scripts, and logs. If the session is unavailable the page SHALL keep written drafts recoverable and offer a return to Argus when the launch provides that link.

#### Scenario: Fragment removed

- **WHEN** the page opens with a launch fragment
- **THEN** it removes the fragment before exchange and neither address bar nor history entry retains it

#### Scenario: TUI preselection and scope

- **WHEN** o opens coordinator 12 and the user selects another visible coordinator
- **THEN** the same Takk session can review that board when it was in the launch scope and cannot use general Argus API routes

#### Scenario: Visibility revoked

- **WHEN** a selected coordinator becomes hidden or archived after page load
- **THEN** Takk denies subsequent requests for that board while retaining access to authorized visible siblings

#### Scenario: Expired session and reload

- **WHEN** the page reloads within its session lifetime
- **THEN** it uses the Takk session cookie and reloads the drafts, with written feedback recoverable if the session is rejected

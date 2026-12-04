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


### Requirement: Live change awareness and drafts

While visible and unfinished the page SHALL automatically reconcile scoped board navigation and open-item snapshots. It SHALL use existing canonical visibility, hide-empty and ordering rules for the rail, including keeping the selected board visible when empty. Existing cards SHALL keep their relative positions and new cards SHALL appear at the end of the applicable tab or deferred group. Tab and rail counts SHALL reflect the current open items and existing queue count rules. A live update SHALL preserve the selected board, tab and card, focused control, scroll, typed notes and queued responses, except where a control becomes unavailable. The page SHALL show `Live updates paused – reload` only when it cannot receive or apply live updates.

An item resolved outside the page SHALL remain in place on the selected board, visually subdued and labeled `Resolved elsewhere`. It SHALL have no available answer controls and SHALL leave the actionable queue. Written feedback SHALL remain recoverable with a Copy control. On navigation away from that board, the card SHALL disappear and its written feedback SHALL remain available through the existing recovery disclosure. Frozen uncertain payloads SHALL remain immutable until reconciled. Confirmed successful local submissions SHALL continue to clear their confirmed cards and drafts.

Untouched cards SHALL show the latest authored content immediately. An authored edit to a card with typed or queued work SHALL show the new content and `Changed since you answered`, keeping the response queued but ineligible for submission until Aaron explicitly reconfirms or clears it. Old annotation anchors SHALL remain recoverable and require reanchoring or removal. An edit to metadata alone SHALL preserve the ability to submit, subject to the existing revision and receipt checks.

Server-side visibility restrictions SHALL apply on every board read and write. Drafts for unavailable items SHALL never block unrelated submissions. Written notes/annotations SHALL remain recoverable with Copy and Discard. Selection SHALL stay on the same authorized role or move to the first remaining board with non-deferred open items, then the first with deferred items, or no selection. Drafts SHALL persist in localStorage without credentials and survive tab changes, reloads and expiry. Copy responses SHALL copy or expose selectable plain text for queued responses across boards.

#### Scenario: Arrival while composing

- **WHEN** a board receives a new item while Aaron is typing in an existing card
- **THEN** the item appends at the end of its group and counts update while the selected card, focus, scroll, typing and queued responses persist

#### Scenario: Rail membership changes

- **WHEN** a board gains its first open item or loses its last one
- **THEN** its row appears or disappears in canonical order with the existing selected-board and ancestor exceptions

#### Scenario: Elsewhere resolution

- **WHEN** an item on the selected board resolves elsewhere
- **THEN** its disabled card remains in place with the resolved label and Copy for any typed feedback, and disappears on the next board navigation

#### Scenario: Authored edit

- **WHEN** a coordinator revises an untouched card and another card with a typed or queued draft
- **THEN** both show the new content and only the touched card requires reconfirmation or clearing, while retaining its draft

#### Scenario: Native relaunch renews live updates

- **WHEN** a native relaunch opens a fresh Takk launch ticket in the current tab
- **THEN** the page exchanges the ticket for a new scoped Takk session, reconnects to the proxied Takk event stream and keeps the existing editor and drafts for work that remains in view

#### Scenario: Connection interruption

- **WHEN** the live connection drops
- **THEN** the pause fallback is shown, local work remains intact and a successful catch-up clears the fallback

#### Scenario: Copy fallback

- **WHEN** Copy responses is used on an unfinished mixed round
- **THEN** decisions and FYI actions/notes across tabs are copied or selected for manual copying with coordinator labels

## ADDED Requirements

### Requirement: Hosted approval presentation preserves Argus grant authority

Argus SHALL remain authoritative for resident approval state, exact matching and grant consumption. The board service SHALL store a restricted presentation of the approval. An explicit human action authorized by Argus is required to grant a retry. Argus SHALL overlay its current approval state on Argus board reads while projection is pending and reconcile pending updates by stable operation ID.

#### Scenario: Hosted board resolution cannot approve execution

- **WHEN** an agent or a generic service human session attempts to resolve a resident approval
- **THEN** the operation does not grant execution and Argus continues enforcing the current approval state

#### Scenario: Approval projection is delayed

- **WHEN** Argus records an approval outcome but the service projection is unavailable
- **THEN** Argus retains the outcome and one durable notice, shows the current authoritative approval state in Argus views that can display the item, and retries the projection after the service returns

## MODIFIED Requirements

### Requirement: Resident permission requests become durable decisions

The system SHALL intercept supported resident PermissionRequest events, store the exact tool and canonical input in Argus, atomically queue the hosted board projection with a stable item ID, and deny the current attempt with a model-visible queued explanation and interrupt:false. Repeated identical pending attempts SHALL reuse the decision, and the reply SHALL say the call is already queued. A new request whose content matches older pending requests (same task, cwd, tool and canonical input, ignoring launch and session) SHALL supersede them: they close with the note "superseded by #N", and the reply names them. The queued reply SHALL tell the resident to do other work, never to retry or route around the approval, how to wait for the decision when Aaron is present (`hera_inbox` with a timeout), and that it can withdraw an item it no longer needs. Ordinary tasks SHALL retain existing hooks. Native deny/ask policy SHALL remain unchanged.

#### Scenario: Connector write waits while Solo continues

- **WHEN** Solo requests a connector write or Bash call requiring native permission
- **THEN** its current attempt does not execute, the durable approval identifies the exact call in Argus and its hosted presentation is queued, and Solo receives instructions to continue other work until an `[argus] ` decision notice arrives

#### Scenario: Re-sending an identical call supersedes the old item

- **WHEN** #562 is pending from an earlier launch or session and Solo sends the identical call again
- **THEN** a new pending item #574 is queued, #562 closes with the note "superseded by #574", and the reply says #574 replaces #562

#### Scenario: Re-sending while still pending on the same launch

- **WHEN** Solo re-sends a call that is still pending on the current launch
- **THEN** no new item is created and the reply says the call is already queued as that item

#### Scenario: Hook unavailable

- **WHEN** the hook cannot authenticate, parse its bounded input or reach the daemon
- **THEN** the call is denied and never silently approved

#### Scenario: Other native dialogs

- **WHEN** PermissionRequest concerns a tool other than Bash or an MCP tool
- **THEN** both the hook matcher and binary leave the dialog to native behavior without queuing a decision

### Requirement: Approval items close when they can no longer act

The daemon SHALL check resident approvals on every resident manager tick and at startup. A pending or approved item recorded under a launch other than the current one SHALL become `stale`, with the board note "lapsed: relaunched before use". An approved item past its window SHALL become `expired`, with the note "approved, expired unused". Each lapse SHALL atomically record the authoritative resolved state, queue an idempotent hosted board projection and queue one `[argus] ` notice to the requesting role naming the item and its reason, carrying the stored canonical call, and saying nothing ran and the call can be re-sent if it is still needed. A consumed, denied, withdrawn or superseded item SHALL never be announced again.

#### Scenario: Relaunch voids a pending item

- **WHEN** #562 is pending and Solo is relaunched by an account move
- **THEN** #562 is resolved with a "lapsed" note and Solo receives one `[argus]` notice telling it to re-send the call if still needed

#### Scenario: Approved grant goes unused

- **WHEN** Aaron approves #574 and Solo does not retry within 60 minutes
- **THEN** #574's note becomes "approved, expired unused" and Solo is told the approval expired without running

#### Scenario: Lapse is announced once

- **WHEN** the sweep runs again after an item lapsed
- **THEN** no further notice is queued for it

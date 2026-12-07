## ADDED Requirements

### Requirement: Safe launch policy projections
The authenticated API SHALL serve cache-only `GET /api/launch-routing` (advisory project/backend/model/account/profile/archetype query), `GET /api/launch-routing/policies` (read-only settings summary) and `GET /api/tasks/{id}/launch-route` (last decision plus separately observed model when available). The single-task raw response MAY include an applied `launch_route` projection. A missing policy/record is represented by an empty state, and missing observations SHALL NOT be fabricated from config. The route metadata namespace `argus.launch_routing` SHALL be read-only to metadata clients. Credential paths and tokens SHALL NOT be included.

#### Scenario: Read without mutating
- **WHEN** an authenticated client opens a task form or reads settings
- **THEN** the preview SHALL read existing caches only, with no usage probe, credential lookup, reservation or launch

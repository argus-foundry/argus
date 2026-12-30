## MODIFIED Requirements

### Requirement: Items left counts what waits on the person
The Decide page through Argus SHALL count only open, non-deferred decisions, FYIs and actions that have not been sent back and are not waiting on a pending trigger as items left, never todos or tasks. A waiting action SHALL stay listed in the Actions tab. Argus's own per-board read (`decide-items`) SHALL apply the same rule to its action count, SHALL NOT count a sent-back todo as a todo, and SHALL still return both items.

#### Scenario: A board with one item of each kind
- **WHEN** a board holds one open decision, FYI, action, todo and task
- **THEN** the page says three items are left

#### Scenario: A waiting action
- **WHEN** a board holds one open decision and one action whose trigger is pending
- **THEN** the page says one item is left and `decide-items` returns both items with an action count of zero

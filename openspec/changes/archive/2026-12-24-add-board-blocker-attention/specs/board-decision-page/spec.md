## ADDED Requirements

### Requirement: Decide button names blockers

While any visible board has blockers, the web app's Decide button SHALL show a warning mark with their number and the accessible name "N blocking", beside the unchanged total. It SHALL show nothing extra when there are none or counts are unavailable.

#### Scenario: Blocker present

- **WHEN** one board has one blocking action
- **THEN** the Decide button shows the total and "1 blocking"

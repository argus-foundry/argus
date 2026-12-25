## ADDED Requirements

### Requirement: Workspace blocker mark

A workspace task row whose coordinator has blockers SHALL show a warning mark with the number, named "N blocking", that does not replace the status icon or the unread mailbox. The coordinator Inbox SHALL label each blocker "Blocking".

#### Scenario: Read blocker

- **WHEN** a coordinator has one read blocking action
- **THEN** its task row shows the mark, its status icon stays visible and the Inbox labels the item

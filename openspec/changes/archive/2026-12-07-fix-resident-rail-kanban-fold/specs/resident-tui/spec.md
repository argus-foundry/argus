## ADDED Requirements

### Requirement: The resident rail always shows the standing team

The resident view SHALL show the standing team's rows on its rail and bind the team's coordinator to the pane, regardless of which kanban group the Projects tab last focused. The Projects tab's kanban group focus SHALL NOT fold any part of the resident rail.

#### Scenario: Projects was focused on a non-Active group

- **WHEN** the Projects tab's rail is focused on the Backlog, Blocked or Done group and the user switches to the resident tab
- **THEN** the resident rail shows the team's coordinator and worker rows and the coordinator pane is bound to the team's coordinator

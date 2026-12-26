## ADDED Requirements

### Requirement: Markdown in item bodies

Decide item bodies SHALL render the Markdown the pinned Takk release supports, including italics, pipe tables, alert quotes, nested lists and attribute-free `<details>` blocks. Other HTML SHALL remain text and images SHALL NOT load. Wide content SHALL NOT make the page scroll sideways on a phone.

#### Scenario: Formatted body on desktop and phone

- **WHEN** an item body has italics, a table, an alert, a nested list and a details block
- **THEN** each renders as formatting at desktop and phone widths

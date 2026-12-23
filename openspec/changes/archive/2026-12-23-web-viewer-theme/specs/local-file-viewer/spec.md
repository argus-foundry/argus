## ADDED Requirements

### Requirement: Web file viewer follows the app theme

In the Argus web app the file viewer, its details menu and Markdown previews SHALL use the app's theme colors, including when the system prefers a light color scheme. HTML and PDF previews SHALL keep their own document background.

#### Scenario: Open a Markdown file

- **WHEN** Aaron opens a Markdown file in the web app
- **THEN** the viewer and the rendered document share the app's surface and text colors

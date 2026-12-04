## Context

Hera draws either the coordinator Plan or Board in the lower Details region. The Board renderer also serves standalone task boards.

## Decisions

- Draw the Plan pill from the coordinator Board's open attention count and existing icon preference.
- Use the Board title's border-derived style for the inline count. The standalone task board continues using its title badge.
- Fit the complete count before painting it so a narrow pane keeps its border intact.

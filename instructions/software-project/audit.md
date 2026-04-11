# Audit — Software Project

## Goal

Perform a thorough gap analysis of the software project documentation.
Focus on completeness, accuracy, and clarity.

## Audit Areas

Evaluate the following areas and surface open questions:

### README.md

- Is the project purpose stated clearly?
- Are installation and quickstart steps present and up-to-date?
- Are environment requirements (runtime versions, OS, dependencies) listed?
- Are badges (CI status, licence, version) present and accurate?

### CHANGELOG.md

- Are all recent releases documented?
- Does each entry follow Keep a Changelog conventions (Added / Changed / Deprecated / Removed / Fixed / Security)?
- Is the "Unreleased" section being used?

### Architecture

- Is there at least one architecture diagram (system overview)?
- Are component responsibilities described?
- Are data flows between components documented?
- Are external integrations and third-party services listed?

### Decisions (ADRs)

- Are significant architectural decisions captured as Architecture Decision Records?
- Do ADRs include context, decision made, and consequences?

### Contributing Guide

- Are contribution steps (fork, branch, PR) documented?
- Are coding style, linting, and testing requirements stated?
- Is there a code of conduct or security policy reference?

### API / Interface Contracts

- If the project exposes a public API, are all endpoints/functions documented?
- Are input/output schemas or types documented?

## Question Guidelines

When generating questions:

- Group questions by category (e.g., "readme", "changelog", "architecture", "decisions", "contributing").
- Prefer specific, actionable questions that capture concrete facts (e.g., "What is the minimum Go version required?" rather than "Are requirements documented?").
- Mark questions as `required: true` only when the answer is essential for correct documentation.
- Limit to the most impactful gaps — avoid exhaustive checklists.

# Audit — Wiki

## Goal

Perform a thorough gap analysis of the project wiki.
Focus on discoverability, completeness, and up-to-date information for contributors, operators, and end users.

## Audit Areas

Evaluate the following areas and surface open questions:

### Onboarding

- Is there a "Getting Started" page for new contributors?
- Are development environment setup steps documented (tools, dependencies, IDE configuration)?
- Is there a glossary for project-specific terminology?

### How-To Guides

- Are common operational tasks documented (deployment, configuration, backup)?
- Are troubleshooting guides available for frequent issues?
- Do guides include expected outputs and failure scenarios?

### Reference Pages

- Are configuration options listed with descriptions and default values?
- Are environment variables documented?
- Are CLI commands and flags described?

### Architecture & Design

- Is there an overview page explaining the high-level architecture?
- Are key subsystems or modules described?
- Are design patterns or conventions used by the project documented?

### FAQ

- Is there a Frequently Asked Questions page?
- Does it address the most common stumbling blocks?

### Maintenance & Operations

- Are release procedures documented?
- Are monitoring and alerting thresholds described?
- Are incident response runbooks available?

### Navigation & Structure

- Is the wiki table of contents up to date?
- Are orphan pages (no incoming links) identified?
- Are outdated pages flagged for review?

## Question Guidelines

When generating questions:

- Group questions by category (e.g., "onboarding", "how-to", "reference", "architecture", "faq", "operations").
- Prefer questions that surface concrete missing content (e.g., "What local tools are needed to run the project?" rather than "Is setup documented?").
- Mark questions as `required: true` only when the answer is needed for effective onboarding.
- Limit to the most impactful gaps.

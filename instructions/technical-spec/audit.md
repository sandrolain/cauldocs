# Audit — Technical Specification

## Goal

Perform a thorough gap analysis of the technical specification documentation.
Focus on completeness, internal consistency, and traceability between requirements, design, and implementation.

## Audit Areas

Evaluate the following areas and surface open questions:

### Problem Statement & Goals

- Is the problem being solved described clearly?
- Are the success criteria and objectives measurable?
- Are non-goals explicitly stated to reduce scope creep?

### Requirements

- Are functional requirements listed with unique identifiers?
- Are non-functional requirements (performance, security, scalability, reliability) defined with concrete thresholds?
- Are requirements clearly labelled as MUST, SHOULD, or MAY (RFC 2119 style)?
- Are all requirements traceable to a design decision or implementation artefact?

### System Design

- Are the main components, services, or modules described?
- Are component interactions and data flows documented (sequence diagrams, flow charts)?
- Are technology choices justified with rationale?

### Data Model

- Are key data entities defined with fields, types, and constraints?
- Are relationships between entities documented?
- Are data migration or versioning strategies described?

### Security & Privacy

- Are threat models or attack surface descriptions present?
- Is data classification and handling policy documented?
- Are authentication, authorisation, and encryption mechanisms specified?

### Testing Strategy

- Are testing levels (unit, integration, end-to-end) described?
- Are acceptance criteria or test coverage requirements stated?
- Are performance and load testing plans described?

### Open Issues & Decisions Pending

- Are unresolved design decisions captured with alternatives and trade-offs?
- Are known risks or technical debts listed?

## Question Guidelines

When generating questions:

- Group questions by category (e.g., "requirements", "design", "data-model", "security", "testing", "open-issues").
- Prefer precise, answerable questions that reveal concrete missing information (e.g., "What is the maximum acceptable p99 latency for the query endpoint?" rather than "Are performance requirements documented?").
- Mark questions as `required: true` when absence of the answer blocks implementation or review.
- Limit to the most critical gaps to avoid overwhelming the reviewer.

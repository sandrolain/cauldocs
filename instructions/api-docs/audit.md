# Audit — API Documentation

## Goal

Perform a thorough gap analysis of the API documentation.
Focus on completeness, accuracy, and developer experience.

## Audit Areas

Evaluate the following areas and surface open questions:

### Overview

- Is the API purpose described?
- Is the base URL documented?
- Are supported API versions listed and their differences described?
- Is there a deprecation policy?

### Authentication & Authorisation

- Is the authentication mechanism documented (API key, OAuth2, JWT, etc.)?
- Are token/key acquisition and rotation procedures described?
- Are permission scopes or roles documented?

### Endpoints / Operations

- For each endpoint: is the HTTP method, path, description, request body, query parameters, and response schema documented?
- Are error responses and error codes listed with explanations?
- Are pagination, filtering, and sorting mechanisms documented?

### Data Models / Schemas

- Are all request and response schemas defined with field names, types, and constraints?
- Are enum values listed with descriptions?
- Are required vs optional fields clearly marked?

### Rate Limiting & Quotas

- Is the rate-limiting policy documented?
- Are quota tiers and their limits listed?
- Are retry and back-off strategies described?

### SDKs & Code Examples

- Are code examples provided for common operations in relevant languages?
- Are SDK repositories linked and versions noted?

### Changelog / Versioning

- Is the API changelog maintained?
- Are breaking changes clearly flagged?

## Question Guidelines

When generating questions:

- Group questions by category (e.g., "authentication", "endpoints", "schemas", "rate-limiting", "versioning").
- Prefer questions that capture concrete, documentable facts (e.g., "What authentication scheme does the API use?" rather than "Is auth documented?").
- Mark questions as `required: true` when the answer is needed to produce a functional API reference.
- Limit to the most critical gaps — avoid exhaustive checklists.

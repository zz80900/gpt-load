# Backend Development Guidelines

> Best practices for backend development in this project.

---

## Overview

This directory contains guidelines for backend development. Fill in each file with your project's specific conventions.

---

## Guidelines Index

| Guide | Description | Status |
|-------|-------------|--------|
| [Directory Structure](./directory-structure.md) | Module organization and file layout | Partial |
| [Database Guidelines](./database-guidelines.md) | ORM patterns, queries, migrations | Partial |
| [Request Log Pipeline](./request-log-pipeline.md) | Six-layer field contract for request logs | Filled |
| [Model Name Contract](./model-name-contract.md) | Three name sets, context-suffix canonicalization, collision policy, detail-response count contract, frontend shared alias module | Filled |
| [Converted Route Fields](./converted-route-fields.md) | Field semantics across protocol conversion: fast-mode carriers, ExtraParams passthrough, shared native/converted builder | Filled |
| [Channel Route Coverage](./channel-route-coverage.md) | Channel route tables must cover every operation the client protocol emits; missing pairs become zero-attempt 503s | Filled |
| [Opaque Response & Model Caps](./opaque-response-and-model-caps.md) | Keep image/embedding bodies un-materialized end to end; register Bifrost capability records for versionless Gemini models | Filled |
| [Error Handling](./error-handling.md) | Error types, handling strategies | To fill |
| [Quality Guidelines](./quality-guidelines.md) | Code standards, forbidden patterns | To fill |
| [Logging Guidelines](./logging-guidelines.md) | Structured logging, log levels | To fill |

---

## How to Fill These Guidelines

For each guideline file:

1. Document your project's **actual conventions** (not ideals)
2. Include **code examples** from your codebase
3. List **forbidden patterns** and why
4. Add **common mistakes** your team has made

The goal is to help AI assistants and new team members understand how YOUR project works.

---

**Language**: All documentation should be written in **English**.

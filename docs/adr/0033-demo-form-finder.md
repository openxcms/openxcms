# 0033. Match demo form requests through OpenRouter

- Status: Accepted
- Date: 2026-12-04

## Context

Visitors browsing fictional forms at `/try/forms/` can describe a filing goal in their own words. The demo needs a way to map that description to the packets already available on the page.

## Decision

Use OpenRouter from the development server for packet classification. The browser sends a short fictional prompt to the same-origin API. The development server sends the prompt and the fictional filing catalog to OpenRouter, validates packet codes against that catalog, and returns those codes. The browser displays the existing packet cards for those codes. The development service reads the provider key from its environment.

## Consequences

The finder depends on a configured key and provider availability. The packet catalog remains available for direct browsing. The integration has no connection to court records, filings, or the command queue.

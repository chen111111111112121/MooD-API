# Codex forced image model design

## Goal

When a Codex Responses request declares the `image_generation` tool, route the
image operation through `gpt-image-2` and provide a renderable image result to
Responses clients.

## Scope

- Codex `/v1/responses` only.
- Detect an explicit `image_generation` tool in a non-compact request.
- Extract text input, create the existing Codex image-tool envelope with
  `gpt-image-2`, and force streaming internally.
- Preserve upstream Responses events and, before completion, append a standard
  text-delta event containing a Markdown data-URL for each final image result.
- Leave ordinary text requests, compact Responses, and `/v1/images/*`
  behaviour unchanged.

## Validation

- Unit tests prove an image-tool request is converted to `gpt-image-2`.
- Stream tests prove both original image events and renderable Markdown image
  output reach the client.
- Existing Codex, relay, and DTO tests remain green.

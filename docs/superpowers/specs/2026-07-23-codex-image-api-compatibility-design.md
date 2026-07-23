# Codex Image API Compatibility Design

## Goal

Allow a New API Codex channel authenticated through Codex OAuth to serve `gpt-image-2` through the existing OpenAI-compatible endpoints:

- `POST /v1/images/generations`
- `POST /v1/images/edits`

The implementation must preserve the project's existing routing, request-size accounting, parameter overrides, quota handling, logging, and status-code mapping. It must not change the behavior of `/v1/responses`, `/v1/chat/completions`, or non-Codex channels.

## Approach

Add a Codex-specific image adapter inside `relay/channel/codex`. The adapter converts the existing `dto.ImageRequest` into a request for the Codex Responses backend at `/backend-api/codex/responses`, using `gpt-image-2` as an `image_generation` tool. It then consumes the upstream SSE response and converts the completed tool result back into `dto.ImageResponse`.

This keeps the compatibility layer at the channel boundary. The shared image relay remains responsible for model mapping, parameter overrides, outbound body accounting, retries, billing, and response status mapping.

## Request Conversion

### Common envelope

The upstream request uses:

- outer Responses model: `gpt-5.4-mini`;
- tool type: `image_generation`;
- tool model: the mapped image model, normally `gpt-image-2`;
- `stream: true` and `store: false`;
- an empty `instructions` value, as required by the Codex backend;
- forced `tool_choice` for `image_generation`;
- a single user message containing the text prompt and, for edits, image inputs.

The Codex adaptor always performs this conversion, even when global request pass-through is enabled, because the public Images request is not valid for the upstream Responses endpoint. The converted JSON still passes through the existing parameter-override and outbound-body accounting pipeline.

### Generations

`/v1/images/generations` maps the prompt to `input_text` and sets the image tool action to `generate`.

The following options are forwarded when present:

- `size`
- `quality`
- `background`
- `output_format`
- `output_compression`
- `moderation`
- `partial_images`

Unsupported values are left for the upstream to validate so that New API does not maintain a second, potentially stale model capability table.

### Edits

`/v1/images/edits` sets the tool action to `edit`. It accepts both standard multipart requests and JSON-compatible requests.

Multipart input support:

- `image`
- repeated `image[]`
- indexed fields such as `image[0]`
- optional `mask`
- `input_fidelity` and the common image options as form fields

JSON input support:

- `image` as one image URL or data URL;
- `images` as an array of strings or objects containing `image_url`;
- `mask` as a string or an object containing `image_url`;
- `input_fidelity` and the common image options from the typed DTO fields.

Uploaded files are converted to data URLs. Their media type is verified from the bytes when the multipart header is absent or generic. An edit without at least one usable image returns HTTP 400 before contacting the upstream.

## Response Conversion

The Codex backend is expected to return SSE even though the public Images endpoint is non-streaming. The adapter collects events using the project's configured stream-scanner size limit.

Result precedence is:

1. image results in `response.completed`;
2. completed `response.output_item.done` image items when the final response omits its output array;
3. partial-image events only when the stream ends without a final image result.

The public response uses the existing OpenAI-compatible shape:

```json
{
  "created": 0,
  "data": [
    {
      "b64_json": "...",
      "revised_prompt": "..."
    }
  ]
}
```

`b64_json` is the default. When the client requests `response_format: "url"`, the response contains a `data:` URL because this project has no image object-storage contract in scope. Response metadata such as `background`, `output_format`, `quality`, `size`, and usage is included when supplied by the upstream.

An SSE stream that fails, disconnects before producing an image, or completes without image output returns a gateway error instead of a successful empty response.

## Error Handling and Safety

- Preserve the upstream HTTP status for non-2xx responses and apply the existing status-code mapping afterward.
- Extract messages from Codex JSON, SSE, and plain-text error bodies.
- Bound error previews and SSE event sizes to avoid logging or retaining unexpectedly large bodies.
- Do not log base64 image payloads unless the project's existing debug behavior explicitly enables request-body logging.
- Reuse the global inbound request-size limit for multipart uploads.
- Keep image conversion local to the Codex API type so other image adaptors are unaffected.

## Billing and Usage

The adapter returns a normalized `dto.Usage`. Input/output token fields are mapped to prompt/completion fields when necessary. If the upstream omits usage, the existing image relay fallback supplies the minimum usage values used by current quota handling.

The requested image count continues to use the existing `n` price ratio. No separate Responses tool billing is introduced because these public requests are billed through the image relay path.

## Code Boundaries

Expected changes are limited to:

- `relay/channel/codex/adaptor.go`: enable image relay modes and dispatch request/response conversion;
- `relay/channel/codex/constants.go`: expose `gpt-image-2` and define the bridge model/tool constants;
- new focused Codex image and error helpers under `relay/channel/codex`;
- `relay/image_handler.go`: require conversion for Codex requests while retaining the existing outbound-body pipeline and Codex-aware error parsing;
- `dto/openai_image.go` and `dto/openai_response.go`: represent response metadata and image-generation output fields;
- focused unit tests in `relay/channel/codex`.

No new public routes, settings, database fields, frontend controls, or dependencies are required.

## Tests

Unit tests will cover:

- generation request conversion and option forwarding;
- default model, forced stream, tool choice, and tool model;
- multipart single-image, multi-image, indexed-image, mask, and media detection;
- JSON single-image, multi-image, object-form image, and mask parsing;
- rejection of edits without an image;
- conversion of `response.completed` into `b64_json`;
- fallback to `response.output_item.done`;
- requested `url` response as a data URL;
- usage normalization;
- JSON, SSE, and plain-text upstream errors;
- no behavior change for ordinary Codex Responses requests.

Verification will run the Codex package tests, related relay tests, and a repository build or broader Go test command as permitted by the current test suite runtime.

## Acceptance Criteria

1. A Codex channel listing `gpt-image-2` successfully serves both public image endpoints.
2. Generation clients receive a valid OpenAI-compatible image response.
3. Edit clients can supply multipart or JSON images, optional multiple images, and a mask.
4. Existing request accounting, overrides, quota settlement, and error mapping still execute.
5. Non-Codex image channels and normal Codex Responses requests retain their current behavior.
6. Focused tests cover successful conversion, response aggregation, malformed input, and upstream failures.

## Non-Goals

- Image generation through `/v1/responses` or `/v1/chat/completions`.
- `/backend-api/codex/*` public alias routes.
- Hosting generated images at persistent HTTP URLs.
- Automatic Codex account-pool management or quota re-enablement.
- Frontend image-generation controls.

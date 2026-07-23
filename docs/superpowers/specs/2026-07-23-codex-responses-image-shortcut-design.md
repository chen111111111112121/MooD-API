# Codex Responses Image Shortcut Design

## Goal

Allow a standard `POST /v1/responses` request using model `gpt-image-2` to generate an image through the Codex channel and return normal OpenAI Responses image tool events that clients can render.

## Scope

- Apply only to the Codex adaptor, `RelayModeResponses`, model `gpt-image-2`, and requests without an explicit `image_generation` tool.
- Convert the request to the existing Codex Responses image-generation envelope: `image_generation` tool, `tool_choice` required, `stream: true`, and `store: false`.
- Reuse the existing Responses stream and non-stream handlers so `response.output_item.done` and `response.completed` retain `image_generation_call.result` and `output_format` unchanged.
- Keep explicit caller-provided image tools unchanged; do not infer image generation from prompt text.
- Do not change `/v1/chat/completions`, `/v1/images/*`, non-Codex channels, or normal Responses requests.

## Error Handling

The shortcut accepts only a usable user prompt from a string or supported user-message input. Missing or unsupported input returns the existing client-error path without contacting the upstream. Upstream image failures retain the native Responses error event.

## Verification

Tests cover shortcut request construction, explicit-tool and non-image pass-through, output-item/completed image event preservation, and existing Codex/relay regression suites.

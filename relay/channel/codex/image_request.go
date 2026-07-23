package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
)

const contextKeyCodexImageResponseFormat = "codex_image_response_format"

func buildCodexImageResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.ImageRequest) (dto.OpenAIResponsesRequest, error) {
	if info == nil || info.RelayMode != relayconstant.RelayModeImagesGenerations {
		mode := relayconstant.RelayModeUnknown
		if info != nil {
			mode = info.RelayMode
		}
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("unsupported image relay mode: %d", mode)
	}

	tool := map[string]any{
		"type":   imageGenerationTool,
		"action": "generate",
		"model":  firstNonEmpty(request.Model, CodexImageModel),
	}
	if err := applyImageToolOptions(tool, request, nil); err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("apply image tool options: %w", err)
	}

	input, err := common.Marshal([]map[string]any{{
		"type": "message",
		"role": "user",
		"content": []map[string]string{{
			"type": "input_text",
			"text": request.Prompt,
		}},
	}})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal input: %w", err)
	}
	include, err := common.Marshal([]string{"reasoning.encrypted_content"})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal include: %w", err)
	}
	instructions, err := common.Marshal("")
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal instructions: %w", err)
	}
	parallelToolCalls, err := common.Marshal(true)
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal parallel_tool_calls: %w", err)
	}
	store, err := common.Marshal(false)
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal store: %w", err)
	}
	toolChoice, err := common.Marshal(map[string]string{"type": imageGenerationTool})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal tool_choice: %w", err)
	}
	tools, err := common.Marshal([]map[string]any{tool})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("marshal tools: %w", err)
	}

	c.Set(contextKeyCodexImageResponseFormat, normalizeImageResponseFormat(request.ResponseFormat, nil))
	return dto.OpenAIResponsesRequest{
		Model:             defaultImagesMainModel,
		Input:             input,
		Include:           include,
		Instructions:      instructions,
		ParallelToolCalls: parallelToolCalls,
		Reasoning: &dto.Reasoning{
			Effort:  "medium",
			Summary: "auto",
		},
		Store:      store,
		Stream:     common.GetPointer(true),
		ToolChoice: toolChoice,
		Tools:      tools,
	}, nil
}

func applyImageToolOptions(tool map[string]any, request dto.ImageRequest, form *multipart.Form) error {
	setStringToolOption(tool, "size", firstNonEmpty(firstFormValue(form, "size"), request.Size))
	setStringToolOption(tool, "quality", firstNonEmpty(firstFormValue(form, "quality"), request.Quality))
	for _, option := range []struct {
		key string
		raw json.RawMessage
	}{
		{key: "background", raw: request.Background},
		{key: "output_format", raw: request.OutputFormat},
		{key: "output_compression", raw: request.OutputCompression},
		{key: "moderation", raw: request.Moderation},
		{key: "partial_images", raw: request.PartialImages},
		{key: "input_fidelity", raw: request.InputFidelity},
	} {
		if err := setRawOrFormOption(tool, option.key, option.raw, form); err != nil {
			return err
		}
	}
	return nil
}

func setStringToolOption(tool map[string]any, key, value string) {
	if value = strings.TrimSpace(value); value != "" {
		tool[key] = value
	}
}

func setRawOrFormOption(tool map[string]any, key string, raw json.RawMessage, form *multipart.Form) error {
	if value := firstFormValue(form, key); value != "" {
		if isIntegerImageToolOption(key) {
			integer, err := strconv.ParseInt(value, 10, 64)
			if err != nil {
				return fmt.Errorf("%s must be a base-10 integer: %w", key, err)
			}
			tool[key] = integer
			return nil
		}
		setStringToolOption(tool, key, value)
		return nil
	}
	return setRawToolOption(tool, key, raw)
}

func setRawToolOption(tool map[string]any, key string, raw json.RawMessage) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}

	if isIntegerImageToolOption(key) {
		var value int64
		if err := common.Unmarshal(raw, &value); err != nil {
			return fmt.Errorf("%s must be a JSON integer: %w", key, err)
		}
		tool[key] = value
		return nil
	}

	var value string
	if err := common.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%s must be a JSON string: %w", key, err)
	}
	tool[key] = value
	return nil
}

func isIntegerImageToolOption(key string) bool {
	return key == "output_compression" || key == "partial_images"
}

func firstFormValue(form *multipart.Form, key string) string {
	if form == nil {
		return ""
	}
	return firstNonEmpty(form.Value[key]...)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func normalizeImageResponseFormat(requestFormat string, form *multipart.Form) string {
	format := firstNonEmpty(firstFormValue(form, "response_format"), requestFormat)
	if format == "" {
		return "b64_json"
	}
	return strings.ToLower(format)
}

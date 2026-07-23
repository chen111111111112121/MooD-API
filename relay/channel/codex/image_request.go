package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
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
	applyImageToolOptions(tool, request, nil)

	input, err := common.Marshal([]map[string]any{{
		"type": "message",
		"role": "user",
		"content": []map[string]string{{
			"type": "input_text",
			"text": request.Prompt,
		}},
	}})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	include, err := common.Marshal([]string{"reasoning.encrypted_content"})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	instructions, err := common.Marshal("")
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	parallelToolCalls, err := common.Marshal(true)
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	store, err := common.Marshal(false)
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	toolChoice, err := common.Marshal(map[string]string{"type": imageGenerationTool})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	tools, err := common.Marshal([]map[string]any{tool})
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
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

func applyImageToolOptions(tool map[string]any, request dto.ImageRequest, form *multipart.Form) {
	setStringToolOption(tool, "size", firstNonEmpty(firstFormValue(form, "size"), request.Size))
	setStringToolOption(tool, "quality", firstNonEmpty(firstFormValue(form, "quality"), request.Quality))
	setRawOrFormOption(tool, "background", request.Background, form)
	setRawOrFormOption(tool, "output_format", request.OutputFormat, form)
	setRawOrFormOption(tool, "output_compression", request.OutputCompression, form)
	setRawOrFormOption(tool, "moderation", request.Moderation, form)
	setRawOrFormOption(tool, "partial_images", request.PartialImages, form)
	setRawOrFormOption(tool, "input_fidelity", request.InputFidelity, form)
}

func setStringToolOption(tool map[string]any, key, value string) {
	if value = strings.TrimSpace(value); value != "" {
		tool[key] = value
	}
}

func setRawOrFormOption(tool map[string]any, key string, raw json.RawMessage, form *multipart.Form) {
	if value := firstFormValue(form, key); value != "" {
		setStringToolOption(tool, key, value)
		return
	}
	setRawToolOption(tool, key, raw)
}

func setRawToolOption(tool map[string]any, key string, raw json.RawMessage) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return
	}

	var value any
	if err := common.Unmarshal(raw, &value); err == nil {
		tool[key] = value
	}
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

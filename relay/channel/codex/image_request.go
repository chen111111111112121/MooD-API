package codex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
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
	if info == nil || (info.RelayMode != relayconstant.RelayModeImagesGenerations && info.RelayMode != relayconstant.RelayModeImagesEdits) {
		mode := relayconstant.RelayModeUnknown
		if info != nil {
			mode = info.RelayMode
		}
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("unsupported image relay mode: %d", mode)
	}

	action := "generate"
	if info.RelayMode == relayconstant.RelayModeImagesEdits {
		action = "edit"
	}
	tool := map[string]any{
		"type":   imageGenerationTool,
		"action": action,
		"model":  firstNonEmpty(request.Model, CodexImageModel),
	}
	var (
		content = []map[string]string{{
			"type": "input_text",
			"text": request.Prompt,
		}}
		form *multipart.Form
	)
	if info.RelayMode == relayconstant.RelayModeImagesEdits {
		images, mask, parsedForm, err := collectImageEditInputs(c, request)
		if err != nil {
			return dto.OpenAIResponsesRequest{}, err
		}
		form = parsedForm
		if form != nil {
			defer form.RemoveAll()
		}
		if len(images) == 0 {
			return dto.OpenAIResponsesRequest{}, fmt.Errorf("image is required")
		}
		for _, imageURL := range images {
			content = append(content, map[string]string{
				"type":      "input_image",
				"image_url": imageURL,
			})
		}
		if mask != "" {
			tool["input_image_mask"] = map[string]string{"image_url": mask}
		}
	}
	if err := applyImageToolOptions(tool, request, form); err != nil {
		return dto.OpenAIResponsesRequest{}, fmt.Errorf("apply image tool options: %w", err)
	}

	input, err := common.Marshal([]map[string]any{{
		"type":    "message",
		"role":    "user",
		"content": content,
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

	c.Set(contextKeyCodexImageResponseFormat, normalizeImageResponseFormat(request.ResponseFormat, form))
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

func collectImageEditInputs(c *gin.Context, request dto.ImageRequest) ([]string, string, *multipart.Form, error) {
	if c != nil && c.Request != nil && strings.HasPrefix(strings.ToLower(c.Request.Header.Get("Content-Type")), "multipart/form-data") {
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			return nil, "", nil, fmt.Errorf("parse multipart image edit form: %w", err)
		}
		images, err := multipartFilesToDataURLs(collectMultipartImageFiles(form), "image")
		if err != nil {
			_ = form.RemoveAll()
			return nil, "", nil, err
		}
		var mask string
		if files := form.File["mask"]; len(files) > 0 {
			mask, err = multipartFileToDataURL("mask", files[0])
			if err != nil {
				_ = form.RemoveAll()
				return nil, "", nil, err
			}
		}
		return images, mask, form, nil
	}

	image, err := parseImageReference(request.Image, "image")
	if err != nil {
		return nil, "", nil, err
	}
	images := make([]string, 0, 1)
	if image != "" {
		images = append(images, image)
	}
	moreImages, err := parseImageReferences(request.Images, "images")
	if err != nil {
		return nil, "", nil, err
	}
	images = append(images, moreImages...)
	mask, err := parseImageReference(request.Mask, "mask")
	if err != nil {
		return nil, "", nil, err
	}
	return images, mask, nil, nil
}

func collectMultipartImageFiles(form *multipart.Form) []*multipart.FileHeader {
	if form == nil {
		return nil
	}
	files := append([]*multipart.FileHeader(nil), form.File["image"]...)
	files = append(files, form.File["image[]"]...)
	indexedFields := make([]string, 0)
	for field := range form.File {
		if isIndexedImageField(field) {
			indexedFields = append(indexedFields, field)
		}
	}
	sort.Strings(indexedFields)
	for _, field := range indexedFields {
		files = append(files, form.File[field]...)
	}
	return files
}

func isIndexedImageField(field string) bool {
	if !strings.HasPrefix(field, "image[") || !strings.HasSuffix(field, "]") {
		return false
	}
	index := field[len("image[") : len(field)-1]
	if index == "" {
		return false
	}
	for _, char := range index {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}

func multipartFilesToDataURLs(files []*multipart.FileHeader, field string) ([]string, error) {
	urls := make([]string, 0, len(files))
	for _, file := range files {
		url, err := multipartFileToDataURL(field, file)
		if err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}
	return urls, nil
}

func multipartFileToDataURL(field string, header *multipart.FileHeader) (string, error) {
	if header == nil {
		return "", fmt.Errorf("%s file is invalid", field)
	}
	file, err := header.Open()
	if err != nil {
		return "", fmt.Errorf("open %s file %q: %w", field, header.Filename, err)
	}
	data, readErr := io.ReadAll(file)
	closeErr := file.Close()
	if readErr != nil {
		return "", fmt.Errorf("read %s file %q: %w", field, header.Filename, readErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close %s file %q: %w", field, header.Filename, closeErr)
	}

	contentType, _, _ := mime.ParseMediaType(header.Header.Get("Content-Type"))
	contentType = strings.ToLower(strings.TrimSpace(contentType))
	if !strings.HasPrefix(contentType, "image/") {
		contentType = http.DetectContentType(data)
		if !strings.HasPrefix(contentType, "image/") {
			return "", fmt.Errorf("%s file %q is not an image (detected %s)", field, header.Filename, contentType)
		}
	}
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func parseImageReference(raw json.RawMessage, field string) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return "", fmt.Errorf("%s must not be null", field)
	}

	var value string
	if err := common.Unmarshal(raw, &value); err == nil {
		return strings.TrimSpace(value), nil
	}
	var object struct {
		ImageURL string `json:"image_url"`
	}
	if err := common.Unmarshal(raw, &object); err != nil {
		return "", fmt.Errorf("%s must be a JSON string or object with image_url: %w", field, err)
	}
	if value = strings.TrimSpace(object.ImageURL); value == "" {
		return "", fmt.Errorf("%s object must contain a non-empty image_url", field)
	}
	return value, nil
}

func parseImageReferences(raw json.RawMessage, field string) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return nil, fmt.Errorf("%s must not be null", field)
	}
	var items []json.RawMessage
	if err := common.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%s must be a JSON array: %w", field, err)
	}
	images := make([]string, 0, len(items))
	for index, item := range items {
		image, err := parseImageReference(item, fmt.Sprintf("%s[%d]", field, index))
		if err != nil {
			return nil, err
		}
		if image != "" {
			images = append(images, image)
		}
	}
	return images, nil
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

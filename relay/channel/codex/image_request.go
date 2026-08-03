package codex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

const contextKeyCodexImageResponseFormat = "codex_image_response_format"
const contextKeyCodexResponsesImageShortcut = "codex_responses_image_shortcut"

const maxImageEditFileBytes int64 = 50 << 20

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
		images, mask, parsedForm, ownsForm, err := collectImageEditInputs(c, request)
		if err != nil {
			return dto.OpenAIResponsesRequest{}, err
		}
		form = parsedForm
		if ownsForm && form != nil {
			defer form.RemoveAll()
		}
		if len(images) == 0 {
			return dto.OpenAIResponsesRequest{}, imageRequestClientErrorf("image is required")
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

	responseFormat, err := normalizeImageResponseFormat(request.ResponseFormat, form)
	if err != nil {
		return dto.OpenAIResponsesRequest{}, err
	}
	c.Set(contextKeyCodexImageResponseFormat, responseFormat)
	return buildCodexImageToolResponsesRequest(content, tool)
}

func buildCodexResponsesImageShortcutRequest(request dto.OpenAIResponsesRequest, isCompact bool) (dto.OpenAIResponsesRequest, bool, error) {
	if isCompact || (strings.TrimSpace(request.Model) != CodexImageModel && !hasImageGenerationTool(request.Tools)) {
		return dto.OpenAIResponsesRequest{}, false, nil
	}

	prompt := strings.TrimSpace(extractResponsesShortcutPrompt(request))
	if prompt == "" {
		return dto.OpenAIResponsesRequest{}, true, imageRequestClientErrorf("gpt-image-2 responses request requires a text input")
	}
	tool := map[string]any{
		"type":   imageGenerationTool,
		"action": "generate",
		"model":  CodexImageModel,
	}
	converted, err := buildCodexImageToolResponsesRequest([]map[string]string{{
		"type": "input_text",
		"text": prompt,
	}}, tool)
	return converted, true, err
}

func extractResponsesShortcutPrompt(request dto.OpenAIResponsesRequest) string {
	texts := make([]string, 0)
	for _, input := range request.ParseInput() {
		if input.Type == "input_text" && strings.TrimSpace(input.Text) != "" {
			texts = append(texts, strings.TrimSpace(input.Text))
		}
	}
	return strings.Join(texts, "\n")
}

func hasImageGenerationTool(raw json.RawMessage) bool {
	if len(raw) == 0 || common.GetJsonType(raw) != "array" {
		return false
	}
	var tools []map[string]any
	if err := common.Unmarshal(raw, &tools); err != nil {
		return false
	}
	for _, tool := range tools {
		if common.Interface2String(tool["type"]) == imageGenerationTool {
			return true
		}
	}
	return false
}

func buildCodexImageToolResponsesRequest(content []map[string]string, tool map[string]any) (dto.OpenAIResponsesRequest, error) {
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

func collectImageEditInputs(c *gin.Context, request dto.ImageRequest) ([]string, string, *multipart.Form, bool, error) {
	if c != nil && c.Request != nil && strings.HasPrefix(strings.ToLower(c.Request.Header.Get("Content-Type")), "multipart/form-data") {
		form := c.Request.MultipartForm
		ownsForm := false
		if form == nil {
			var err error
			form, err = common.ParseMultipartFormReusable(c)
			if err != nil {
				if common.IsRequestBodyTooLargeError(err) {
					return nil, "", nil, false, imageRequestTooLargeErrorf("parse multipart image edit form: %w", err)
				}
				return nil, "", nil, false, fmt.Errorf("parse multipart image edit form: %w", err)
			}
			ownsForm = true
		}
		cleanupOwnedForm := func() {
			if ownsForm {
				_ = form.RemoveAll()
			}
		}
		files, err := collectMultipartImageFiles(form)
		if err != nil {
			cleanupOwnedForm()
			return nil, "", nil, false, err
		}
		totalLimit := maxImageEditTotalBytes()
		images, totalSize, err := multipartFilesToDataURLsWithLimits(files, "image", maxImageEditFileBytes, totalLimit)
		if err != nil {
			cleanupOwnedForm()
			return nil, "", nil, false, err
		}
		var mask string
		if files := form.File["mask"]; len(files) > 0 {
			if len(files) > 1 {
				cleanupOwnedForm()
				return nil, "", nil, false, imageRequestClientErrorf("only one mask file is allowed")
			}
			if files[0].Size > totalLimit-totalSize {
				cleanupOwnedForm()
				return nil, "", nil, false, aggregateImageEditLimitError(totalLimit)
			}
			var maskSize int64
			mask, maskSize, err = multipartFileToDataURLWithLimit("mask", files[0], minImageEditLimit(maxImageEditFileBytes, totalLimit-totalSize))
			if err != nil {
				cleanupOwnedForm()
				return nil, "", nil, false, err
			}
			if maskSize > totalLimit-totalSize {
				cleanupOwnedForm()
				return nil, "", nil, false, aggregateImageEditLimitError(totalLimit)
			}
		}
		return images, mask, form, ownsForm, nil
	}

	image, err := parseImageReference(request.Image, "image")
	if err != nil {
		return nil, "", nil, false, err
	}
	images := make([]string, 0, 1)
	if image != "" {
		images = append(images, image)
	}
	moreImages, err := parseImageReferences(request.Images, "images")
	if err != nil {
		return nil, "", nil, false, err
	}
	images = append(images, moreImages...)
	mask, err := parseImageReference(request.Mask, "mask")
	if err != nil {
		return nil, "", nil, false, err
	}
	return images, mask, nil, false, nil
}

func collectMultipartImageFiles(form *multipart.Form) ([]*multipart.FileHeader, error) {
	if form == nil {
		return nil, nil
	}
	files := append([]*multipart.FileHeader(nil), form.File["image"]...)
	files = append(files, form.File["image[]"]...)
	type indexedField struct {
		field string
		index uint64
	}
	indexedFields := make([]indexedField, 0)
	seenIndexes := make(map[uint64]string)
	for field := range form.File {
		index, ok, err := indexedImageFieldIndex(field)
		if err != nil {
			return nil, err
		}
		if ok {
			if existing, exists := seenIndexes[index]; exists {
				return nil, imageRequestClientErrorf("duplicate image index %d in %q and %q", index, existing, field)
			}
			seenIndexes[index] = field
			indexedFields = append(indexedFields, indexedField{field: field, index: index})
		}
	}
	sort.Slice(indexedFields, func(i, j int) bool { return indexedFields[i].index < indexedFields[j].index })
	for _, indexed := range indexedFields {
		files = append(files, form.File[indexed.field]...)
	}
	return files, nil
}

func indexedImageFieldIndex(field string) (uint64, bool, error) {
	if !strings.HasPrefix(field, "image[") || !strings.HasSuffix(field, "]") {
		return 0, false, nil
	}
	index := field[len("image[") : len(field)-1]
	if index == "" {
		return 0, false, nil
	}
	for _, char := range index {
		if char < '0' || char > '9' {
			return 0, false, nil
		}
	}
	parsed, err := strconv.ParseUint(index, 10, 64)
	if err != nil {
		return 0, false, imageRequestClientErrorf("image index %q is out of range", index)
	}
	return parsed, true, nil
}

func multipartFilesToDataURLsWithLimits(files []*multipart.FileHeader, field string, fileLimit, totalLimit int64) ([]string, int64, error) {
	urls := make([]string, 0, len(files))
	var totalSize int64
	for _, file := range files {
		remainingLimit := totalLimit - totalSize
		if file != nil && file.Size > remainingLimit {
			return nil, 0, aggregateImageEditLimitError(totalLimit)
		}
		url, size, err := multipartFileToDataURLWithLimit(field, file, minImageEditLimit(fileLimit, remainingLimit))
		if err != nil {
			return nil, 0, err
		}
		if size > totalLimit-totalSize {
			return nil, 0, aggregateImageEditLimitError(totalLimit)
		}
		urls = append(urls, url)
		totalSize += size
	}
	return urls, totalSize, nil
}

func minImageEditLimit(left, right int64) int64 {
	if left < right {
		return left
	}
	return right
}

func multipartFileToDataURLWithLimit(field string, header *multipart.FileHeader, limit int64) (string, int64, error) {
	if header == nil {
		return "", 0, fmt.Errorf("%s file is invalid", field)
	}
	file, err := header.Open()
	if err != nil {
		return "", 0, fmt.Errorf("open %s file %q: %w", field, header.Filename, err)
	}
	url, size, readErr := imageDataURLFromReader(field, header.Filename, file, limit)
	closeErr := file.Close()
	if readErr != nil {
		return "", 0, readErr
	}
	if closeErr != nil {
		return "", 0, fmt.Errorf("close %s file %q: %w", field, header.Filename, closeErr)
	}
	return url, size, nil
}

func imageDataURLFromReader(field, filename string, reader io.Reader, limit int64) (string, int64, error) {
	if limit < 0 {
		return "", 0, fmt.Errorf("invalid %s file read limit for %q: %d", field, filename, limit)
	}
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return "", 0, fmt.Errorf("read %s file %q: %w", field, filename, err)
	}
	if int64(len(data)) > limit {
		return "", 0, perFileImageEditLimitError(field, filename, limit)
	}
	contentType := http.DetectContentType(data)
	if !strings.HasPrefix(contentType, "image/") {
		return "", 0, imageRequestClientErrorf("%s file %q is not an image (detected %s)", field, filename, contentType)
	}
	return "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data), int64(len(data)), nil
}

func perFileImageEditLimitError(field, filename string, limit int64) error {
	return imageRequestTooLargeErrorf("%s file %q exceeds per-file limit %s", field, filename, formatImageEditLimit(limit))
}

func aggregateImageEditLimitError(limit int64) error {
	return imageRequestTooLargeErrorf("total image edit upload size exceeds aggregate limit %s", formatImageEditLimit(limit))
}

func formatImageEditLimit(limit int64) string {
	const mib = int64(1 << 20)
	if limit >= 0 && limit%mib == 0 {
		return fmt.Sprintf("%d MiB", limit/mib)
	}
	return fmt.Sprintf("%d bytes", limit)
}

func maxImageEditTotalBytes() int64 {
	maxMB := constant.MaxRequestBodyMB
	if maxMB <= 0 {
		maxMB = 128
	}
	return int64(maxMB) << 20
}

func parseImageReference(raw json.RawMessage, field string) (string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return "", nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return "", imageRequestClientErrorf("%s must not be null", field)
	}

	var value string
	if err := common.Unmarshal(raw, &value); err == nil {
		return strings.TrimSpace(value), nil
	}
	var object struct {
		ImageURL string `json:"image_url"`
	}
	if err := common.Unmarshal(raw, &object); err != nil {
		return "", imageRequestClientErrorf("%s must be a JSON string or object with image_url: %v", field, err)
	}
	if value = strings.TrimSpace(object.ImageURL); value == "" {
		return "", imageRequestClientErrorf("%s object must contain a non-empty image_url", field)
	}
	return value, nil
}

func parseImageReferences(raw json.RawMessage, field string) ([]string, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, nil
	}
	if bytes.Equal(raw, []byte("null")) {
		return nil, imageRequestClientErrorf("%s must not be null", field)
	}
	var items []json.RawMessage
	if err := common.Unmarshal(raw, &items); err != nil {
		return nil, imageRequestClientErrorf("%s must be a JSON array: %v", field, err)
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
				return imageRequestClientErrorf("%s must be a base-10 integer: %v", key, err)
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
			return imageRequestClientErrorf("%s must be a JSON integer: %v", key, err)
		}
		tool[key] = value
		return nil
	}

	var value string
	if err := common.Unmarshal(raw, &value); err != nil {
		return imageRequestClientErrorf("%s must be a JSON string: %v", key, err)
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

func normalizeImageResponseFormat(requestFormat string, form *multipart.Form) (string, error) {
	format := strings.ToLower(firstNonEmpty(firstFormValue(form, "response_format"), requestFormat))
	switch format {
	case "":
		return "b64_json", nil
	case "b64_json", "url":
		return format, nil
	default:
		return "", imageRequestClientErrorf("response_format must be one of b64_json or url")
	}
}

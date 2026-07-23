package codex

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

const codexPartialImageEvent = "response.image_generation_call.partial_image"

type codexImageStreamEvent struct {
	Type               string                       `json:"type"`
	Response           *dto.OpenAIResponsesResponse `json:"response,omitempty"`
	Item               *dto.ResponsesOutput         `json:"item,omitempty"`
	Error              any                          `json:"error,omitempty"`
	PartialImageBase64 string                       `json:"partial_image_b64,omitempty"`
	OutputFormat       string                       `json:"output_format,omitempty"`
	Background         string                       `json:"background,omitempty"`
	Quality            string                       `json:"quality,omitempty"`
	Size               string                       `json:"size,omitempty"`
	RevisedPrompt      string                       `json:"revised_prompt,omitempty"`
}

type codexImageAccumulator struct {
	outputs  []dto.ResponsesOutput
	priority int
	retained int64
	created  int64
	usage    *dto.Usage
}

type codexImageUpstreamError struct {
	openAIError types.OpenAIError
	statusCode  int
}

func (e *codexImageUpstreamError) Error() string {
	return e.openAIError.Message
}

func CodexImageHandler(c *gin.Context, resp *http.Response, _ *relaycommon.RelayInfo) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewOpenAIError(
			fmt.Errorf("invalid Codex image response"),
			types.ErrorCodeBadResponse,
			http.StatusBadGateway,
		)
	}
	defer service.CloseResponseBodyGracefully(resp)

	imageResponse, err := parseCodexImageResponse(c, resp)
	if err != nil {
		var upstreamError *codexImageUpstreamError
		if errors.As(err, &upstreamError) {
			return nil, types.WithOpenAIError(upstreamError.openAIError, upstreamError.statusCode)
		}
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}
	responseBody, err := common.Marshal(imageResponse)
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	c.Writer.Header().Set("Content-Type", "application/json")
	c.Writer.WriteHeader(http.StatusOK)
	if _, err = c.Writer.Write(responseBody); err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if imageResponse.Usage == nil {
		return &dto.Usage{}, nil
	}
	return imageResponse.Usage, nil
}

func parseCodexImageResponse(c *gin.Context, resp *http.Response) (*dto.ImageResponse, error) {
	if resp == nil || resp.Body == nil {
		return nil, fmt.Errorf("invalid Codex image response")
	}

	limit := codexImageResponseLimit()
	var (
		accumulator codexImageAccumulator
		err         error
	)
	if isEventStream(resp.Header.Get("Content-Type")) {
		err = collectCodexImageSSE(resp.Body, limit, &accumulator)
	} else {
		err = collectCodexImageJSON(resp.Body, limit, &accumulator)
	}
	if err != nil {
		return nil, err
	}
	if len(accumulator.outputs) == 0 {
		return nil, fmt.Errorf("Codex image response contains no image result")
	}

	responseFormat := "b64_json"
	if c != nil {
		responseFormat = strings.ToLower(strings.TrimSpace(c.GetString(contextKeyCodexImageResponseFormat)))
		if responseFormat == "" {
			responseFormat = "b64_json"
		}
	}
	imageResponse := &dto.ImageResponse{
		Created: accumulator.created,
		Usage:   accumulator.usage,
		Data:    make([]dto.ImageData, 0, len(accumulator.outputs)),
	}
	for _, output := range accumulator.outputs {
		result := strings.TrimSpace(output.Result)
		if result == "" {
			continue
		}
		imageData := dto.ImageData{RevisedPrompt: output.RevisedPrompt}
		if responseFormat == "url" {
			imageData.Url = codexImageDataURL(result, output.OutputFormat)
		} else {
			imageData.B64Json = codexImageBase64(result)
		}
		imageResponse.Data = append(imageResponse.Data, imageData)
		imageResponse.Background = firstNonEmpty(imageResponse.Background, output.Background)
		imageResponse.OutputFormat = firstNonEmpty(imageResponse.OutputFormat, output.OutputFormat)
		imageResponse.Quality = firstNonEmpty(imageResponse.Quality, output.Quality)
		imageResponse.Size = firstNonEmpty(imageResponse.Size, output.Size)
	}
	if len(imageResponse.Data) == 0 {
		return nil, fmt.Errorf("Codex image response contains no usable image result")
	}
	return imageResponse, nil
}

func collectCodexImageSSE(reader io.Reader, limit int64, accumulator *codexImageAccumulator) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, helper.InitialScannerBufferSize), int(limit))

	var eventData strings.Builder
	flush := func() (bool, error) {
		data := strings.TrimSpace(eventData.String())
		eventData.Reset()
		if data == "" || data == "[DONE]" {
			return false, nil
		}
		var event codexImageStreamEvent
		if err := common.UnmarshalJsonStr(data, &event); err != nil {
			return false, fmt.Errorf("decode Codex image SSE event: %w", err)
		}
		return applyCodexImageEvent(accumulator, event, limit)
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			done, err := flush()
			if err != nil {
				return err
			}
			if done {
				return nil
			}
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		added := len(data)
		if eventData.Len() > 0 {
			added++
		}
		if int64(eventData.Len()+added) > limit {
			return fmt.Errorf("Codex image SSE event exceeds %d bytes", limit)
		}
		if eventData.Len() > 0 {
			eventData.WriteByte('\n')
		}
		eventData.WriteString(data)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan Codex image SSE response: %w", err)
	}
	_, err := flush()
	return err
}

func collectCodexImageJSON(reader io.Reader, limit int64, accumulator *codexImageAccumulator) error {
	body, err := readBoundedCodexResponse(reader, limit)
	if err != nil {
		return err
	}
	var event codexImageStreamEvent
	if err = common.Unmarshal(body, &event); err != nil {
		return fmt.Errorf("decode Codex image JSON response: %w", err)
	}
	if isCodexImageEventType(event.Type) {
		if _, err = applyCodexImageEvent(accumulator, event, limit); err != nil {
			return err
		}
		return nil
	}

	var response dto.OpenAIResponsesResponse
	if err = common.Unmarshal(body, &response); err != nil {
		return fmt.Errorf("decode Codex image JSON response: %w", err)
	}
	event = codexImageStreamEvent{Type: "response.completed", Response: &response}
	_, err = applyCodexImageEvent(accumulator, event, limit)
	return err
}

func isCodexImageEventType(eventType string) bool {
	switch eventType {
	case "response.completed",
		dto.ResponsesOutputTypeItemDone,
		codexPartialImageEvent,
		"response.failed",
		"response.error",
		"error":
		return true
	default:
		return false
	}
}

func applyCodexImageEvent(accumulator *codexImageAccumulator, event codexImageStreamEvent, limit int64) (bool, error) {
	switch event.Type {
	case "response.error", "response.failed", "error":
		return false, codexImageStreamFailure(event)

	case "response.completed":
		if event.Response == nil {
			return false, nil
		}
		if upstreamError := event.Response.GetOpenAIError(); upstreamError != nil && upstreamError.Message != "" {
			return false, newCodexImageUpstreamError(*upstreamError, event.Type)
		}
		accumulator.created = int64(event.Response.CreatedAt)
		accumulator.usage = normalizeCodexImageUsage(event.Response.Usage)
		outputs := imageGenerationOutputs(event.Response.Output)
		if len(outputs) == 0 {
			return false, nil
		}
		if err := accumulator.replace(outputs, 3, limit); err != nil {
			return false, err
		}
		return true, nil

	case dto.ResponsesOutputTypeItemDone:
		if event.Item == nil || event.Item.Type != dto.ResponsesOutputTypeImageGenerationCall ||
			strings.TrimSpace(event.Item.Result) == "" || accumulator.priority >= 3 {
			return false, nil
		}
		if accumulator.priority < 2 {
			accumulator.clearOutputs()
			accumulator.priority = 2
		}
		return false, accumulator.appendOutput(*event.Item, limit)

	case codexPartialImageEvent:
		if accumulator.priority >= 2 || strings.TrimSpace(event.PartialImageBase64) == "" {
			return false, nil
		}
		if accumulator.priority < 1 {
			accumulator.clearOutputs()
			accumulator.priority = 1
		}
		return false, accumulator.appendOutput(dto.ResponsesOutput{
			Type:          dto.ResponsesOutputTypeImageGenerationCall,
			Result:        event.PartialImageBase64,
			RevisedPrompt: event.RevisedPrompt,
			OutputFormat:  event.OutputFormat,
			Background:    event.Background,
			Quality:       event.Quality,
			Size:          event.Size,
		}, limit)
	default:
		return false, nil
	}
}

func codexImageStreamFailure(event codexImageStreamEvent) error {
	if upstreamError := dto.GetOpenAIError(event.Error); upstreamError != nil && upstreamError.Message != "" {
		return newCodexImageUpstreamError(*upstreamError, event.Type)
	}
	if event.Response != nil {
		if upstreamError := event.Response.GetOpenAIError(); upstreamError != nil && upstreamError.Message != "" {
			return newCodexImageUpstreamError(*upstreamError, event.Type)
		}
	}
	return newCodexImageUpstreamError(types.OpenAIError{
		Message: fmt.Sprintf("Codex image generation failed with event type %q", event.Type),
		Type:    "upstream_error",
		Code:    event.Type,
	}, event.Type)
}

func newCodexImageUpstreamError(openAIError types.OpenAIError, eventType string) error {
	if openAIError.Message == "" {
		openAIError.Message = fmt.Sprintf("Codex image generation failed with event type %q", eventType)
	}
	if openAIError.Type == "" {
		openAIError.Type = "upstream_error"
	}
	if openAIError.Code == nil || openAIError.Code == "" {
		openAIError.Code = eventType
	}
	return &codexImageUpstreamError{
		openAIError: openAIError,
		statusCode:  http.StatusBadGateway,
	}
}

func imageGenerationOutputs(outputs []dto.ResponsesOutput) []dto.ResponsesOutput {
	images := make([]dto.ResponsesOutput, 0, len(outputs))
	for _, output := range outputs {
		if output.Type == dto.ResponsesOutputTypeImageGenerationCall && strings.TrimSpace(output.Result) != "" {
			images = append(images, output)
		}
	}
	return images
}

func (a *codexImageAccumulator) replace(outputs []dto.ResponsesOutput, priority int, limit int64) error {
	a.clearOutputs()
	a.priority = priority
	for _, output := range outputs {
		if err := a.appendOutput(output, limit); err != nil {
			a.clearOutputs()
			return err
		}
	}
	return nil
}

func (a *codexImageAccumulator) appendOutput(output dto.ResponsesOutput, limit int64) error {
	size := int64(len(output.Result) + len(output.RevisedPrompt) + len(output.OutputFormat) +
		len(output.Background) + len(output.Quality) + len(output.Size))
	if size > limit-a.retained {
		return fmt.Errorf("Codex image response aggregation exceeds %d bytes", limit)
	}
	a.outputs = append(a.outputs, output)
	a.retained += size
	return nil
}

func (a *codexImageAccumulator) clearOutputs() {
	a.outputs = nil
	a.retained = 0
}

func normalizeCodexImageUsage(source *dto.Usage) *dto.Usage {
	if source == nil {
		return nil
	}
	usage := *source
	if usage.PromptTokens == 0 {
		usage.PromptTokens = usage.InputTokens
	}
	if usage.InputTokens == 0 {
		usage.InputTokens = usage.PromptTokens
	}
	if usage.CompletionTokens == 0 {
		usage.CompletionTokens = usage.OutputTokens
	}
	if usage.OutputTokens == 0 {
		usage.OutputTokens = usage.CompletionTokens
	}
	if usage.InputTokensDetails != nil {
		if usage.PromptTokensDetails.CachedTokens == 0 {
			usage.PromptTokensDetails.CachedTokens = usage.InputTokensDetails.CachedTokens
		}
		if usage.PromptTokensDetails.TextTokens == 0 {
			usage.PromptTokensDetails.TextTokens = usage.InputTokensDetails.TextTokens
		}
		if usage.PromptTokensDetails.AudioTokens == 0 {
			usage.PromptTokensDetails.AudioTokens = usage.InputTokensDetails.AudioTokens
		}
		if usage.PromptTokensDetails.ImageTokens == 0 {
			usage.PromptTokensDetails.ImageTokens = usage.InputTokensDetails.ImageTokens
		}
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return &usage
}

func readBoundedCodexResponse(reader io.Reader, limit int64) ([]byte, error) {
	if reader == nil {
		return nil, fmt.Errorf("Codex image response body is nil")
	}
	if limit <= 0 {
		return nil, fmt.Errorf("Codex image response limit must be positive")
	}
	body, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, fmt.Errorf("read Codex image response: %w", err)
	}
	if int64(len(body)) > limit {
		return nil, fmt.Errorf("Codex image response exceeds %d bytes", limit)
	}
	return body, nil
}

func codexImageResponseLimit() int64 {
	if constant.StreamScannerMaxBufferMB > 0 {
		return int64(constant.StreamScannerMaxBufferMB) << 20
	}
	return helper.DefaultMaxScannerBufferSize
}

func codexImageBase64(result string) string {
	result = strings.TrimSpace(result)
	if !strings.HasPrefix(strings.ToLower(result), "data:") {
		return result
	}
	if comma := strings.IndexByte(result, ','); comma >= 0 {
		return result[comma+1:]
	}
	return result
}

func codexImageDataURL(result, outputFormat string) string {
	result = strings.TrimSpace(result)
	if strings.HasPrefix(strings.ToLower(result), "data:") {
		return result
	}
	return "data:" + codexImageMIMEType(outputFormat) + ";base64," + result
}

func codexImageMIMEType(outputFormat string) string {
	outputFormat = strings.ToLower(strings.TrimSpace(outputFormat))
	if mediaType, _, err := mime.ParseMediaType(outputFormat); err == nil && strings.HasPrefix(mediaType, "image/") {
		return mediaType
	}
	switch outputFormat {
	case "jpg", "jpeg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	case "gif":
		return "image/gif"
	default:
		return "image/png"
	}
}

func isEventStream(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	return err == nil && strings.EqualFold(mediaType, "text/event-stream")
}

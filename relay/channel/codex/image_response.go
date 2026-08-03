package codex

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"sort"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const codexPartialImageEvent = "response.image_generation_call.partial_image"

// A Responses image call can emit up to three partial images, item completion,
// response completion, and framing/tool events. Keep the whole-stream budget
// separate from the per-event scanner cap while retaining a finite read bound.
const codexImageStreamTotalBudgetMultiplier int64 = 8

// codexImageResponse preserves Codex-specific image metadata while emitting
// the OpenAI Images response shape. RelayKit's shared ImageResponse deliberately
// omits these upstream-only fields, so they stay private to this channel.
type codexImageResponse struct {
	Data         []dto.ImageData `json:"data"`
	Created      int64           `json:"created"`
	Metadata     json.RawMessage `json:"metadata,omitempty"`
	Background   string          `json:"background,omitempty"`
	OutputFormat string          `json:"output_format,omitempty"`
	Quality      string          `json:"quality,omitempty"`
	Size         string          `json:"size,omitempty"`
	Usage        *dto.Usage      `json:"usage,omitempty"`
}

// codexImageOutput supplements RelayKit's ResponsesOutput with fields that
// Codex sends only for image-generation calls.
type codexImageOutput struct {
	dto.ResponsesOutput
	RevisedPrompt string `json:"revised_prompt,omitempty"`
	OutputFormat  string `json:"output_format,omitempty"`
	Background    string `json:"background,omitempty"`
	Quality       string `json:"quality,omitempty"`
	Size          string `json:"size,omitempty"`
}

type codexImageResponsesResponse struct {
	CreatedAt int64              `json:"created_at"`
	Error     any                `json:"error,omitempty"`
	Output    []codexImageOutput `json:"output"`
	Usage     *dto.Usage         `json:"usage"`
	Metadata  json.RawMessage    `json:"metadata"`
}

func (r *codexImageResponsesResponse) GetOpenAIError() *types.OpenAIError {
	if r == nil {
		return nil
	}
	return dto.GetOpenAIError(r.Error)
}

type codexImageStreamEvent struct {
	Type               string                       `json:"type"`
	Response           *codexImageResponsesResponse `json:"response,omitempty"`
	Item               *codexImageOutput            `json:"item,omitempty"`
	Error              any                          `json:"error,omitempty"`
	PartialImageBase64 string                       `json:"partial_image_b64,omitempty"`
	PartialImageIndex  *int                         `json:"partial_image_index,omitempty"`
	ItemID             string                       `json:"item_id,omitempty"`
	OutputIndex        *int                         `json:"output_index,omitempty"`
	OutputFormat       string                       `json:"output_format,omitempty"`
	Background         string                       `json:"background,omitempty"`
	Quality            string                       `json:"quality,omitempty"`
	Size               string                       `json:"size,omitempty"`
	RevisedPrompt      string                       `json:"revised_prompt,omitempty"`
}

type codexImageAccumulator struct {
	completedOutputs []codexImageOutput
	candidates       []*codexImageCandidate
	retained         int64
	created          int64
	usage            *dto.Usage
	metadata         json.RawMessage
	completed        bool
	nextOrder        int
}

type codexImageCandidate struct {
	itemID            string
	outputIndex       *int
	partialImageIndex int
	state             int
	order             int
	output            codexImageOutput
}

type codexImageStreamBudgetReader struct {
	limited *io.LimitedReader
	limit   int64
	read    int64
}

func newCodexImageStreamBudgetReader(reader io.Reader, limit int64) *codexImageStreamBudgetReader {
	readLimit := limit
	const maxInt64 = int64(^uint64(0) >> 1)
	if readLimit < maxInt64 {
		readLimit++
	}
	return &codexImageStreamBudgetReader{
		limited: &io.LimitedReader{R: reader, N: readLimit},
		limit:   limit,
	}
}

func (r *codexImageStreamBudgetReader) Read(buffer []byte) (int, error) {
	read, err := r.limited.Read(buffer)
	r.read += int64(read)
	return read, err
}

func (r *codexImageStreamBudgetReader) exceeded() bool {
	return r.read > r.limit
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

func parseCodexImageResponse(c *gin.Context, resp *http.Response) (*codexImageResponse, error) {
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
	outputs := accumulator.selectedOutputs()
	if len(outputs) == 0 {
		return nil, fmt.Errorf("Codex image response contains no image result")
	}

	responseFormat := "b64_json"
	if c != nil {
		responseFormat = strings.ToLower(strings.TrimSpace(c.GetString(contextKeyCodexImageResponseFormat)))
		if responseFormat == "" {
			responseFormat = "b64_json"
		}
	}
	imageResponse := &codexImageResponse{
		Created:  accumulator.created,
		Usage:    accumulator.usage,
		Metadata: append(json.RawMessage(nil), accumulator.metadata...),
		Data:     make([]dto.ImageData, 0, len(outputs)),
	}
	for _, output := range outputs {
		result := strings.TrimSpace(output.Result)
		if result == "" {
			continue
		}
		rawBase64, dataURL, err := normalizeCodexImagePayload(result, output.OutputFormat)
		if err != nil {
			return nil, err
		}
		imageData := dto.ImageData{RevisedPrompt: output.RevisedPrompt}
		if responseFormat == "url" {
			imageData.Url = dataURL
		} else {
			imageData.B64Json = rawBase64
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
	return collectCodexImageSSEWithLimits(
		reader,
		limit,
		codexImageStreamTotalLimit(limit),
		accumulator,
	)
}

func collectCodexImageSSEWithLimits(
	reader io.Reader,
	eventLimit int64,
	totalLimit int64,
	accumulator *codexImageAccumulator,
) error {
	if eventLimit <= 0 || totalLimit < eventLimit {
		return fmt.Errorf(
			"invalid Codex image SSE limits: event=%d total=%d",
			eventLimit,
			totalLimit,
		)
	}
	budgetReader := newCodexImageStreamBudgetReader(reader, totalLimit)
	scanner := bufio.NewScanner(budgetReader)
	scanner.Buffer(make([]byte, helper.InitialScannerBufferSize), int(eventLimit))

	var (
		eventData    strings.Builder
		sawCompleted bool
	)
	flush := func() (bool, error) {
		data := strings.TrimSpace(eventData.String())
		eventData.Reset()
		if data == "" {
			return false, nil
		}
		if data == "[DONE]" {
			return true, nil
		}
		if sawCompleted {
			return false, nil
		}
		var event codexImageStreamEvent
		if err := common.UnmarshalJsonStr(data, &event); err != nil {
			return false, fmt.Errorf("decode Codex image SSE event: %w", err)
		}
		completed, err := applyCodexImageEvent(accumulator, event, eventLimit)
		if completed {
			sawCompleted = true
		}
		return false, err
	}

	for scanner.Scan() {
		if budgetReader.exceeded() {
			return fmt.Errorf("Codex image SSE response exceeds total limit %d bytes", totalLimit)
		}
		line := scanner.Text()
		if line == "" {
			terminal, err := flush()
			if err != nil {
				return err
			}
			if terminal {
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
		if int64(eventData.Len()+added) > eventLimit {
			return fmt.Errorf("Codex image SSE event exceeds %d bytes", eventLimit)
		}
		if eventData.Len() > 0 {
			eventData.WriteByte('\n')
		}
		eventData.WriteString(data)
	}
	if budgetReader.exceeded() {
		return fmt.Errorf("Codex image SSE response exceeds total limit %d bytes", totalLimit)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan Codex image SSE response: %w", err)
	}
	_, err := flush()
	return err
}

func codexImageStreamTotalLimit(eventLimit int64) int64 {
	const maxInt64 = int64(^uint64(0) >> 1)
	if eventLimit > maxInt64/codexImageStreamTotalBudgetMultiplier {
		return maxInt64
	}
	return eventLimit * codexImageStreamTotalBudgetMultiplier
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

	var response codexImageResponsesResponse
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
		accumulator.metadata = append(accumulator.metadata[:0], event.Response.Metadata...)
		outputs := imageGenerationOutputs(event.Response.Output)
		if len(outputs) == 0 {
			return false, nil
		}
		if err := accumulator.replaceCompleted(outputs, limit); err != nil {
			return false, err
		}
		return true, nil

	case dto.ResponsesOutputTypeItemDone:
		if event.Item == nil || event.Item.Type != dto.ResponsesOutputTypeImageGenerationCall ||
			strings.TrimSpace(event.Item.Result) == "" || accumulator.completed {
			return false, nil
		}
		itemID := firstNonEmpty(event.Item.ID, event.ItemID)
		if err := accumulator.setDone(itemID, event.OutputIndex, *event.Item, limit); err != nil {
			return false, err
		}
		return false, nil

	case codexPartialImageEvent:
		if accumulator.completed || strings.TrimSpace(event.PartialImageBase64) == "" {
			return false, nil
		}
		partialIndex := 0
		if event.PartialImageIndex != nil {
			partialIndex = *event.PartialImageIndex
		}
		if err := accumulator.setPartial(event.ItemID, event.OutputIndex, partialIndex, codexImageOutput{
			ResponsesOutput: dto.ResponsesOutput{
				Type:   dto.ResponsesOutputTypeImageGenerationCall,
				Result: event.PartialImageBase64,
			},
			RevisedPrompt: event.RevisedPrompt,
			OutputFormat:  event.OutputFormat,
			Background:    event.Background,
			Quality:       event.Quality,
			Size:          event.Size,
		}, limit); err != nil {
			return false, err
		}
		return false, nil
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

func imageGenerationOutputs(outputs []codexImageOutput) []codexImageOutput {
	images := make([]codexImageOutput, 0, len(outputs))
	for _, output := range outputs {
		if output.Type == dto.ResponsesOutputTypeImageGenerationCall && strings.TrimSpace(output.Result) != "" {
			images = append(images, output)
		}
	}
	return images
}

func (a *codexImageAccumulator) replaceCompleted(outputs []codexImageOutput, limit int64) error {
	var retained int64
	for _, output := range outputs {
		size := codexImageOutputSize(output)
		if size > limit-retained {
			return fmt.Errorf("Codex image response aggregation exceeds %d bytes", limit)
		}
		retained += size
	}
	a.completedOutputs = append(a.completedOutputs[:0], outputs...)
	a.candidates = nil
	a.retained = retained
	a.completed = true
	return nil
}

func (a *codexImageAccumulator) setPartial(
	itemID string,
	outputIndex *int,
	partialImageIndex int,
	output codexImageOutput,
	limit int64,
) error {
	candidate := a.findCandidate(itemID, outputIndex)
	if candidate != nil {
		if candidate.state >= 2 || partialImageIndex <= candidate.partialImageIndex {
			return nil
		}
		return a.updateCandidate(candidate, partialImageIndex, 1, output, limit)
	}
	candidate = a.newCandidate(itemID, outputIndex)
	if err := a.updateCandidate(candidate, partialImageIndex, 1, output, limit); err != nil {
		return err
	}
	a.candidates = append(a.candidates, candidate)
	return nil
}

func (a *codexImageAccumulator) setDone(
	itemID string,
	outputIndex *int,
	output codexImageOutput,
	limit int64,
) error {
	candidate := a.findCandidate(itemID, outputIndex)
	if candidate != nil {
		if candidate.state >= 2 {
			return nil
		}
		return a.updateCandidate(candidate, candidate.partialImageIndex, 2, output, limit)
	}
	candidate = a.newCandidate(itemID, outputIndex)
	if err := a.updateCandidate(candidate, 0, 2, output, limit); err != nil {
		return err
	}
	a.candidates = append(a.candidates, candidate)
	return nil
}

func (a *codexImageAccumulator) newCandidate(itemID string, outputIndex *int) *codexImageCandidate {
	candidate := &codexImageCandidate{
		itemID: itemID,
		order:  a.nextOrder,
	}
	a.nextOrder++
	if outputIndex != nil {
		index := *outputIndex
		candidate.outputIndex = &index
	}
	return candidate
}

func (a *codexImageAccumulator) findCandidate(itemID string, outputIndex *int) *codexImageCandidate {
	var (
		itemCandidate  *codexImageCandidate
		indexCandidate *codexImageCandidate
	)
	for _, candidate := range a.candidates {
		if itemID != "" && candidate.itemID == itemID {
			itemCandidate = candidate
		}
		if outputIndex != nil && candidate.outputIndex != nil && *candidate.outputIndex == *outputIndex {
			indexCandidate = candidate
		}
		if itemID == "" && outputIndex == nil && candidate.itemID == "" && candidate.outputIndex == nil {
			return candidate
		}
	}
	if itemCandidate != nil && indexCandidate != nil && itemCandidate != indexCandidate {
		return a.mergeCandidates(itemCandidate, indexCandidate, itemID, outputIndex)
	}
	candidate := itemCandidate
	if candidate == nil {
		candidate = indexCandidate
	}
	if candidate != nil {
		candidate.bindIdentity(itemID, outputIndex)
	}
	return candidate
}

func (a *codexImageAccumulator) mergeCandidates(
	left *codexImageCandidate,
	right *codexImageCandidate,
	itemID string,
	outputIndex *int,
) *codexImageCandidate {
	selected := preferredCodexImageCandidate(left, right)
	merged := *selected
	merged.itemID = firstNonEmpty(itemID, left.itemID, right.itemID)
	merged.outputIndex = mergedCodexImageOutputIndex(outputIndex, left.outputIndex, right.outputIndex)
	if right.order < left.order {
		merged.order = right.order
	} else {
		merged.order = left.order
	}

	a.retained -= codexImageOutputSize(left.output)
	a.retained -= codexImageOutputSize(right.output)
	a.retained += codexImageOutputSize(merged.output)
	*left = merged
	for index, candidate := range a.candidates {
		if candidate == right {
			a.candidates = append(a.candidates[:index], a.candidates[index+1:]...)
			break
		}
	}
	return left
}

func preferredCodexImageCandidate(left, right *codexImageCandidate) *codexImageCandidate {
	if left.state != right.state {
		if right.state > left.state {
			return right
		}
		return left
	}
	if left.state == 1 && left.partialImageIndex != right.partialImageIndex {
		if right.partialImageIndex > left.partialImageIndex {
			return right
		}
		return left
	}
	if right.order < left.order {
		return right
	}
	return left
}

func mergedCodexImageOutputIndex(indexes ...*int) *int {
	for _, index := range indexes {
		if index != nil {
			value := *index
			return &value
		}
	}
	return nil
}

func (c *codexImageCandidate) bindIdentity(itemID string, outputIndex *int) {
	if c.itemID == "" {
		c.itemID = itemID
	}
	if c.outputIndex == nil && outputIndex != nil {
		index := *outputIndex
		c.outputIndex = &index
	}
}

func (a *codexImageAccumulator) updateCandidate(
	candidate *codexImageCandidate,
	partialImageIndex int,
	state int,
	output codexImageOutput,
	limit int64,
) error {
	oldSize := codexImageOutputSize(candidate.output)
	newSize := codexImageOutputSize(output)
	retainedWithoutOld := a.retained - oldSize
	if newSize > limit-retainedWithoutOld {
		return fmt.Errorf("Codex image response aggregation exceeds %d bytes", limit)
	}
	candidate.partialImageIndex = partialImageIndex
	candidate.state = state
	candidate.output = output
	a.retained = retainedWithoutOld + newSize
	return nil
}

func (a *codexImageAccumulator) selectedOutputs() []codexImageOutput {
	if a.completed {
		return append([]codexImageOutput(nil), a.completedOutputs...)
	}
	candidates := append([]*codexImageCandidate(nil), a.candidates...)
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := candidates[i], candidates[j]
		switch {
		case left.outputIndex != nil && right.outputIndex != nil:
			if *left.outputIndex != *right.outputIndex {
				return *left.outputIndex < *right.outputIndex
			}
		case left.outputIndex != nil:
			return true
		case right.outputIndex != nil:
			return false
		}
		return left.order < right.order
	})
	outputs := make([]codexImageOutput, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.output.Result) != "" {
			outputs = append(outputs, candidate.output)
		}
	}
	return outputs
}

func codexImageOutputSize(output codexImageOutput) int64 {
	return int64(len(output.Result) + len(output.RevisedPrompt) + len(output.OutputFormat) +
		len(output.Background) + len(output.Quality) + len(output.Size))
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

func normalizeCodexImagePayload(result, outputFormat string) (string, string, error) {
	result = strings.TrimSpace(result)
	if result == "" {
		return "", "", fmt.Errorf("invalid Codex image result: empty payload")
	}
	if !strings.HasPrefix(strings.ToLower(result), "data:") {
		if err := validateCodexImageBase64(result); err != nil {
			return "", "", fmt.Errorf("invalid Codex image result: %w", err)
		}
		return result, "data:" + codexImageMIMEType(outputFormat) + ";base64," + result, nil
	}

	comma := strings.IndexByte(result, ',')
	if comma < 0 {
		return "", "", fmt.Errorf("invalid Codex image result: data URL is missing comma separator")
	}
	header := result[len("data:"):comma]
	payload := result[comma+1:]
	parts := strings.Split(header, ";")
	if len(parts) != 2 || !strings.EqualFold(strings.TrimSpace(parts[1]), "base64") {
		return "", "", fmt.Errorf("invalid Codex image result: data URL must use ;base64 encoding")
	}
	mediaType, _, err := mime.ParseMediaType(strings.TrimSpace(parts[0]))
	if err != nil || !strings.HasPrefix(strings.ToLower(mediaType), "image/") ||
		len(mediaType) <= len("image/") {
		return "", "", fmt.Errorf("invalid Codex image result: data URL media type must be image/*")
	}
	if err := validateCodexImageBase64(payload); err != nil {
		return "", "", fmt.Errorf("invalid Codex image result: %w", err)
	}
	mediaType = strings.ToLower(mediaType)
	return payload, "data:" + mediaType + ";base64," + payload, nil
}

func validateCodexImageBase64(payload string) error {
	if payload == "" {
		return fmt.Errorf("base64 payload is empty")
	}
	if strings.IndexFunc(payload, unicode.IsSpace) >= 0 {
		return fmt.Errorf("base64 payload contains whitespace")
	}
	for _, encoding := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
		decoder := base64.NewDecoder(encoding, strings.NewReader(payload))
		decodedBytes, err := io.Copy(io.Discard, decoder)
		if err == nil && decodedBytes > 0 {
			return nil
		}
	}
	return fmt.Errorf("base64 payload is malformed")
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

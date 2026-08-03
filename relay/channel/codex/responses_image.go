package codex

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// CodexResponsesImageStreamHandler preserves Codex's native Responses events
// and adds Markdown image deltas for clients that cannot render image tool calls.
func CodexResponsesImageStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, types.NewError(fmt.Errorf("invalid response"), types.ErrorCodeBadResponse)
	}
	defer service.CloseResponseBodyGracefully(resp)

	usage := &dto.Usage{}
	var responseTextBuilder strings.Builder
	renderedImages := make(map[string]struct{})

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		var streamResponse dto.ResponsesStreamResponse
		if err := common.UnmarshalJsonStr(data, &streamResponse); err != nil {
			logger.LogError(c, "failed to unmarshal stream response: "+err.Error())
			sr.Error(err)
			return
		}

		var rawEvent codexResponsesImageRawEvent
		if err := common.UnmarshalJsonStr(data, &rawEvent); err != nil {
			logger.LogError(c, "failed to unmarshal raw Codex image stream response: "+err.Error())
			sr.Error(err)
			return
		}

		switch streamResponse.Type {
		case "response.completed":
			if streamResponse.Response != nil {
				applyCodexResponsesUsage(c, info, usage, streamResponse.Response)
				emitCodexResponsesImageMarkdown(c, streamResponse.Response.Output, rawEvent.responseOutputFormats(), renderedImages)
			}
			helper.ResponseChunkData(c, streamResponse, data)
		case dto.ResponsesOutputTypeItemDone:
			helper.ResponseChunkData(c, streamResponse, data)
			if streamResponse.Item != nil {
				emitCodexResponsesImageMarkdown(c, []dto.ResponsesOutput{*streamResponse.Item}, rawEvent.itemOutputFormats(), renderedImages)
			}
		case "response.output_text.delta":
			responseTextBuilder.WriteString(streamResponse.Delta)
			helper.ResponseChunkData(c, streamResponse, data)
		default:
			helper.ResponseChunkData(c, streamResponse, data)
		}
	})

	if usage.CompletionTokens == 0 {
		if text := responseTextBuilder.String(); text != "" {
			usage.CompletionTokens = service.CountTextToken(text, info.UpstreamModelName)
		}
	}
	if usage.PromptTokens == 0 && usage.CompletionTokens != 0 {
		usage.PromptTokens = info.GetEstimatePromptTokens()
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	return usage, nil
}

func applyCodexResponsesUsage(c *gin.Context, info *relaycommon.RelayInfo, usage *dto.Usage, response *dto.OpenAIResponsesResponse) {
	if response.Usage != nil {
		usage.PromptTokens = response.Usage.InputTokens
		usage.CompletionTokens = response.Usage.OutputTokens
		usage.TotalTokens = response.Usage.TotalTokens
		if response.Usage.InputTokensDetails != nil {
			usage.PromptTokensDetails.CachedTokens = response.Usage.InputTokensDetails.CachedTokens
		}
	}
	if hasCodexImageGenerationCall(response) {
		c.Set("image_generation_call", true)
		c.Set("image_generation_call_quality", codexResponseImageQuality(response))
		c.Set("image_generation_call_size", codexResponseImageSize(response))
	}
	if info == nil || info.ResponsesUsageInfo == nil || info.ResponsesUsageInfo.BuiltInTools == nil {
		return
	}
	for _, tool := range response.Tools {
		if buildToolInfo, ok := info.ResponsesUsageInfo.BuiltInTools[common.Interface2String(tool["type"])]; ok && buildToolInfo != nil {
			buildToolInfo.CallCount++
		}
	}
}

type codexResponsesImageRawEvent struct {
	Item     *codexResponsesImageRawOutput   `json:"item,omitempty"`
	Response *codexResponsesImageRawResponse `json:"response,omitempty"`
}

type codexResponsesImageRawResponse struct {
	Output []codexResponsesImageRawOutput `json:"output,omitempty"`
}

type codexResponsesImageRawOutput struct {
	OutputFormat string `json:"output_format,omitempty"`
}

func (event codexResponsesImageRawEvent) itemOutputFormats() []string {
	if event.Item == nil {
		return nil
	}
	return []string{event.Item.OutputFormat}
}

func (event codexResponsesImageRawEvent) responseOutputFormats() []string {
	if event.Response == nil {
		return nil
	}
	formats := make([]string, len(event.Response.Output))
	for i, output := range event.Response.Output {
		formats[i] = output.OutputFormat
	}
	return formats
}

func emitCodexResponsesImageMarkdown(c *gin.Context, outputs []dto.ResponsesOutput, outputFormats []string, rendered map[string]struct{}) {
	for i, output := range outputs {
		if output.Type != dto.ResponsesOutputTypeImageGenerationCall || strings.TrimSpace(output.Result) == "" {
			continue
		}
		outputFormat := ""
		if i < len(outputFormats) {
			outputFormat = outputFormats[i]
		}
		_, dataURL, err := normalizeCodexImagePayload(output.Result, outputFormat)
		if err != nil {
			logger.LogError(c, "failed to normalize Codex image result: "+err.Error())
			continue
		}
		if _, exists := rendered[dataURL]; exists {
			continue
		}
		rendered[dataURL] = struct{}{}
		markdownEvent := dto.ResponsesStreamResponse{
			Type:  "response.output_text.delta",
			Delta: fmt.Sprintf("![generated image](%s)", dataURL),
		}
		data, err := common.Marshal(markdownEvent)
		if err != nil {
			logger.LogError(c, "failed to marshal Codex image Markdown event: "+err.Error())
			continue
		}
		helper.ResponseChunkData(c, markdownEvent, string(data))
	}
}

func hasCodexImageGenerationCall(response *dto.OpenAIResponsesResponse) bool {
	if response == nil {
		return false
	}
	for _, output := range response.Output {
		if output.Type == dto.ResponsesOutputTypeImageGenerationCall {
			return true
		}
	}
	return false
}

func codexResponseImageQuality(response *dto.OpenAIResponsesResponse) string {
	if response == nil {
		return ""
	}
	for _, output := range response.Output {
		if output.Type == dto.ResponsesOutputTypeImageGenerationCall {
			return output.Quality
		}
	}
	return ""
}

func codexResponseImageSize(response *dto.OpenAIResponsesResponse) string {
	if response == nil {
		return ""
	}
	for _, output := range response.Output {
		if output.Type == dto.ResponsesOutputTypeImageGenerationCall {
			return output.Size
		}
	}
	return ""
}

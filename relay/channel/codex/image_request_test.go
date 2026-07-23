package codex

import (
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func TestModelListIncludesGPTImage2(t *testing.T) {
	t.Parallel()
	for _, model := range ModelList {
		if model == "gpt-image-2" {
			return
		}
	}
	t.Fatalf("ModelList does not include gpt-image-2: %#v", ModelList)
}

func TestBuildCodexImageGenerationRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	request := dto.ImageRequest{
		Model:             CodexImageModel,
		Prompt:            "A watercolor lighthouse at sunset",
		Size:              "1536x1024",
		Quality:           "high",
		Background:        json.RawMessage(`"transparent"`),
		OutputFormat:      json.RawMessage(`"png"`),
		OutputCompression: json.RawMessage(`85`),
		Moderation:        json.RawMessage(`"low"`),
		PartialImages:     json.RawMessage(`2`),
		ResponseFormat:    "URL",
	}

	converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}, request)
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}

	if converted.Model != defaultImagesMainModel {
		t.Fatalf("Model = %q, want %q", converted.Model, defaultImagesMainModel)
	}
	if converted.Stream == nil || !*converted.Stream {
		t.Fatalf("Stream = %#v, want pointer to true", converted.Stream)
	}
	if string(converted.Store) != "false" {
		t.Fatalf("Store = %s, want false", converted.Store)
	}
	if string(converted.Instructions) != `""` {
		t.Fatalf("Instructions = %s, want JSON empty string", converted.Instructions)
	}

	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	jsonPayload := gjson.ParseBytes(payload)
	if got := jsonPayload.Get("input.0.type").String(); got != "message" {
		t.Fatalf("input[0].type = %q, want message", got)
	}
	if got := jsonPayload.Get("input.0.role").String(); got != "user" {
		t.Fatalf("input[0].role = %q, want user", got)
	}
	if got := jsonPayload.Get("input.0.content.0.type").String(); got != "input_text" {
		t.Fatalf("input[0].content[0].type = %q, want input_text", got)
	}
	if got := jsonPayload.Get("input.0.content.0.text").String(); got != request.Prompt {
		t.Fatalf("input text = %q, want %q", got, request.Prompt)
	}
	if got := jsonPayload.Get("tools.0.type").String(); got != imageGenerationTool {
		t.Fatalf("tools[0].type = %q, want %q", got, imageGenerationTool)
	}
	if got := jsonPayload.Get("tools.0.action").String(); got != "generate" {
		t.Fatalf("tools[0].action = %q, want generate", got)
	}
	if got := jsonPayload.Get("tools.0.model").String(); got != CodexImageModel {
		t.Fatalf("tools[0].model = %q, want %q", got, CodexImageModel)
	}
	for path, want := range map[string]string{
		"tools.0.size":          request.Size,
		"tools.0.quality":       request.Quality,
		"tools.0.background":    "transparent",
		"tools.0.output_format": "png",
		"tools.0.moderation":    "low",
	} {
		if got := jsonPayload.Get(path).String(); got != want {
			t.Fatalf("%s = %q, want %q", path, got, want)
		}
	}
	for path, want := range map[string]float64{
		"tools.0.output_compression": 85,
		"tools.0.partial_images":     2,
	} {
		value := jsonPayload.Get(path)
		if value.Type != gjson.Number || value.Float() != want {
			t.Fatalf("%s = %s (%s), want JSON number %v", path, value.Raw, value.Type, want)
		}
	}
	if got := jsonPayload.Get("tool_choice.type").String(); got != imageGenerationTool {
		t.Fatalf("tool_choice.type = %q, want %q", got, imageGenerationTool)
	}
	if got := c.GetString("codex_image_response_format"); got != "url" {
		t.Fatalf("stored response format = %q, want url", got)
	}
}

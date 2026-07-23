package codex

import (
	"encoding/json"
	"mime/multipart"
	"net/http/httptest"
	"strings"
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
		InputFidelity:     json.RawMessage(`"high"`),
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
		"tools.0.size":           request.Size,
		"tools.0.quality":        request.Quality,
		"tools.0.background":     "transparent",
		"tools.0.output_format":  "png",
		"tools.0.moderation":     "low",
		"tools.0.input_fidelity": "high",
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
	if !jsonPayload.Get("include").IsArray() || jsonPayload.Get("include.0").String() != "reasoning.encrypted_content" {
		t.Fatalf("include = %s, want reasoning.encrypted_content", jsonPayload.Get("include").Raw)
	}
	if value := jsonPayload.Get("parallel_tool_calls"); value.Type != gjson.True {
		t.Fatalf("parallel_tool_calls = %s (%s), want true", value.Raw, value.Type)
	}
	if got := jsonPayload.Get("reasoning.effort").String(); got != "medium" {
		t.Fatalf("reasoning.effort = %q, want medium", got)
	}
	if got := jsonPayload.Get("reasoning.summary").String(); got != "auto" {
		t.Fatalf("reasoning.summary = %q, want auto", got)
	}
	if got := c.GetString("codex_image_response_format"); got != "url" {
		t.Fatalf("stored response format = %q, want url", got)
	}
}

func TestBuildCodexImageGenerationRequestDefaultsAndOmitsNullOptions(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}, dto.ImageRequest{
		Model:             "   ",
		Prompt:            "draw a pine tree",
		Background:        json.RawMessage("null"),
		OutputFormat:      json.RawMessage{},
		OutputCompression: json.RawMessage("null"),
		Moderation:        json.RawMessage("null"),
		PartialImages:     json.RawMessage("null"),
		InputFidelity:     json.RawMessage("null"),
	})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}
	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	jsonPayload := gjson.ParseBytes(payload)
	if got := jsonPayload.Get("tools.0.model").String(); got != CodexImageModel {
		t.Fatalf("default tool model = %q, want %q", got, CodexImageModel)
	}
	for _, field := range []string{
		"background",
		"output_format",
		"output_compression",
		"moderation",
		"partial_images",
		"input_fidelity",
	} {
		if value := jsonPayload.Get("tools.0." + field); value.Exists() {
			t.Fatalf("tools[0].%s = %s, want omitted", field, value.Raw)
		}
	}
	if got := c.GetString(contextKeyCodexImageResponseFormat); got != "b64_json" {
		t.Fatalf("stored response format = %q, want b64_json", got)
	}
}

func TestBuildCodexImageGenerationRequestTrimsRequestedToolModel(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
	}, dto.ImageRequest{Model: "  custom-image-model  ", Prompt: "draw a pine tree"})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}
	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	if got := gjson.ParseBytes(payload).Get("tools.0.model").String(); got != "custom-image-model" {
		t.Fatalf("tool model = %q, want custom-image-model", got)
	}
}

func TestBuildCodexImageGenerationRequestRejectsInvalidRawOptions(t *testing.T) {
	tests := []struct {
		name  string
		field string
		raw   json.RawMessage
	}{
		{name: "background boolean", field: "background", raw: json.RawMessage("true")},
		{name: "output format number", field: "output_format", raw: json.RawMessage("1")},
		{name: "moderation object", field: "moderation", raw: json.RawMessage(`{}`)},
		{name: "input fidelity malformed", field: "input_fidelity", raw: json.RawMessage("invalid")},
		{name: "output compression numeric string", field: "output_compression", raw: json.RawMessage(`"85"`)},
		{name: "output compression fractional", field: "output_compression", raw: json.RawMessage("1.5")},
		{name: "partial images boolean", field: "partial_images", raw: json.RawMessage("false")},
		{name: "partial images malformed", field: "partial_images", raw: json.RawMessage("invalid")},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			request := dto.ImageRequest{Prompt: "draw a pine tree"}
			switch test.field {
			case "background":
				request.Background = test.raw
			case "output_format":
				request.OutputFormat = test.raw
			case "output_compression":
				request.OutputCompression = test.raw
			case "moderation":
				request.Moderation = test.raw
			case "partial_images":
				request.PartialImages = test.raw
			case "input_fidelity":
				request.InputFidelity = test.raw
			}

			_, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesGenerations,
			}, request)
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("error = %v, want field-specific %q error", err, test.field)
			}
		})
	}
}

func TestBuildCodexImageGenerationRequestRejectsUnsupportedModes(t *testing.T) {
	for _, test := range []struct {
		name string
		info *relaycommon.RelayInfo
	}{
		{name: "nil relay info"},
		{name: "image edit mode", info: &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := buildCodexImageResponsesRequest(httptestContext(), test.info, dto.ImageRequest{Prompt: "draw a pine tree"})
			if err == nil || !strings.Contains(err.Error(), "unsupported image relay mode") {
				t.Fatalf("error = %v, want unsupported image relay mode", err)
			}
		})
	}
}

func TestApplyImageToolOptionsMultipartPrecedenceAndTypes(t *testing.T) {
	tool := make(map[string]any)
	request := dto.ImageRequest{
		Size:              "1024x1024",
		Quality:           "medium",
		Background:        json.RawMessage(`"opaque"`),
		OutputFormat:      json.RawMessage(`"jpeg"`),
		OutputCompression: json.RawMessage(`75`),
		Moderation:        json.RawMessage(`"auto"`),
		PartialImages:     json.RawMessage(`1`),
		InputFidelity:     json.RawMessage(`"low"`),
	}
	form := &multipart.Form{Value: map[string][]string{
		"size":               {" 1536x1024 "},
		"quality":            {" high "},
		"background":         {" transparent "},
		"output_format":      {" png "},
		"output_compression": {" 85 "},
		"moderation":         {" low "},
		"partial_images":     {" 2 "},
		"input_fidelity":     {" high "},
	}}

	if err := applyImageToolOptions(tool, request, form); err != nil {
		t.Fatalf("applyImageToolOptions() error = %v", err)
	}
	for key, want := range map[string]string{
		"size":           "1536x1024",
		"quality":        "high",
		"background":     "transparent",
		"output_format":  "png",
		"moderation":     "low",
		"input_fidelity": "high",
	} {
		if got := tool[key]; got != want {
			t.Fatalf("tool[%q] = %#v, want %q", key, got, want)
		}
	}
	for key, want := range map[string]int64{
		"output_compression": 85,
		"partial_images":     2,
	} {
		if got, ok := tool[key].(int64); !ok || got != want {
			t.Fatalf("tool[%q] = %#v, want integer %d", key, tool[key], want)
		}
	}
}

func TestApplyImageToolOptionsRejectsInvalidMultipartIntegers(t *testing.T) {
	for _, test := range []struct {
		field string
		value string
	}{
		{field: "output_compression", value: "not-a-number"},
		{field: "partial_images", value: "1.5"},
	} {
		t.Run(test.field, func(t *testing.T) {
			err := applyImageToolOptions(make(map[string]any), dto.ImageRequest{}, &multipart.Form{
				Value: map[string][]string{test.field: {test.value}},
			})
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("error = %v, want field-specific %q error", err, test.field)
			}
		})
	}
}

func httptestContext() *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	return c
}

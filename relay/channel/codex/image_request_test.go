package codex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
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
			if clientErr, ok := AsImageRequestClientError(err); !ok || clientErr.StatusCode != http.StatusBadRequest {
				t.Fatalf("error = %#v, want typed HTTP 400 client error", err)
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
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := buildCodexImageResponsesRequest(httptestContext(), test.info, dto.ImageRequest{Prompt: "draw a pine tree"})
			if err == nil || !strings.Contains(err.Error(), "unsupported image relay mode") {
				t.Fatalf("error = %v, want unsupported image relay mode", err)
			}
		})
	}
}

func TestBuildCodexImageEditRequestJSONSingleImage(t *testing.T) {
	converted, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, dto.ImageRequest{
		Prompt: "make it dusk",
		Image:  json.RawMessage(`"https://example.test/source.png"`),
	})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}

	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	jsonPayload := gjson.ParseBytes(payload)
	if got := jsonPayload.Get("tools.0.action").String(); got != "edit" {
		t.Fatalf("tools[0].action = %q, want edit", got)
	}
	if got := jsonPayload.Get("input.0.content.0.text").String(); got != "make it dusk" {
		t.Fatalf("input prompt = %q, want make it dusk", got)
	}
	if got := jsonPayload.Get("input.0.content.1.image_url").String(); got != "https://example.test/source.png" {
		t.Fatalf("input image URL = %q, want source URL", got)
	}
}

func TestBuildCodexImageEditRequestJSONMultipleImagesAndInputFidelity(t *testing.T) {
	converted, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, dto.ImageRequest{
		Prompt:        "make them dusk",
		Image:         json.RawMessage(`"  https://example.test/first.png  "`),
		Images:        json.RawMessage(`["", "https://example.test/second.png", {"image_url":" https://example.test/third.png "}]`),
		InputFidelity: json.RawMessage(`"high"`),
	})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}
	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	jsonPayload := gjson.ParseBytes(payload)
	for index, want := range []string{
		"https://example.test/first.png",
		"https://example.test/second.png",
		"https://example.test/third.png",
	} {
		if got := jsonPayload.Get("input.0.content." + strconv.Itoa(index+1) + ".image_url").String(); got != want {
			t.Fatalf("input image %d = %q, want %q", index, got, want)
		}
	}
	if got := jsonPayload.Get("tools.0.input_fidelity").String(); got != "high" {
		t.Fatalf("input_fidelity = %q, want high", got)
	}
}

func TestBuildCodexImageEditRequestJSONMask(t *testing.T) {
	for _, test := range []struct {
		name string
		mask string
		want string
	}{
		{name: "string", mask: `" https://example.test/mask.png "`, want: "https://example.test/mask.png"},
		{name: "object", mask: `{"image_url":" https://example.test/mask.png "}`, want: "https://example.test/mask.png"},
	} {
		t.Run(test.name, func(t *testing.T) {
			converted, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesEdits,
			}, dto.ImageRequest{
				Prompt: "mask it",
				Image:  json.RawMessage(`"https://example.test/source.png"`),
				Mask:   json.RawMessage(test.mask),
			})
			if err != nil {
				t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
			}
			payload, err := common.Marshal(converted)
			if err != nil {
				t.Fatalf("marshal converted request: %v", err)
			}
			if got := gjson.ParseBytes(payload).Get("tools.0.input_image_mask.image_url").String(); got != test.want {
				t.Fatalf("mask URL = %q, want %q", got, test.want)
			}
		})
	}
}

func TestBuildCodexImageEditRequestRejectsInvalidJSONInputs(t *testing.T) {
	for _, test := range []struct {
		name  string
		field string
		raw   json.RawMessage
	}{
		{name: "malformed image", field: "image", raw: json.RawMessage(`not-json`)},
		{name: "unsupported images item", field: "images", raw: json.RawMessage(`[123]`)},
		{name: "images object missing URL", field: "images", raw: json.RawMessage(`[{}]`)},
		{name: "mask object missing URL", field: "mask", raw: json.RawMessage(`{}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			request := dto.ImageRequest{Prompt: "edit", Image: json.RawMessage(`"https://example.test/source.png"`)}
			switch test.field {
			case "image":
				request.Image = test.raw
			case "images":
				request.Images = test.raw
			case "mask":
				request.Mask = test.raw
			}
			_, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesEdits,
			}, request)
			if err == nil || !strings.Contains(err.Error(), test.field) {
				t.Fatalf("error = %v, want field-specific %q error", err, test.field)
			}
		})
	}
}

func TestBuildCodexImageEditRequestRejectsNullJSONInputs(t *testing.T) {
	for _, test := range []struct {
		name      string
		field     string
		image     json.RawMessage
		images    json.RawMessage
		mask      json.RawMessage
		wantError string
	}{
		{name: "image", field: "image", image: json.RawMessage(`null`), wantError: "image must not be null"},
		{name: "images field", field: "images", images: json.RawMessage(`null`), wantError: "images must not be null"},
		{name: "images item", field: "images", images: json.RawMessage(`[null, "data:image/png;base64,AAAA"]`), wantError: "images[0] must not be null"},
		{name: "mask", field: "mask", mask: json.RawMessage(`null`), wantError: "mask must not be null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesEdits,
			}, dto.ImageRequest{
				Prompt: "edit",
				Image:  firstRawMessage(test.image, json.RawMessage(`"https://example.test/source.png"`)),
				Images: test.images,
				Mask:   test.mask,
			})
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("error = %v, want field-specific %q error", err, test.wantError)
			}
			if clientErr, ok := AsImageRequestClientError(err); !ok || clientErr.StatusCode != http.StatusBadRequest {
				t.Fatalf("error = %#v, want typed HTTP 400 client error", err)
			}
		})
	}
}

func firstRawMessage(values ...json.RawMessage) json.RawMessage {
	for _, value := range values {
		if len(value) != 0 {
			return value
		}
	}
	return nil
}

func TestBuildCodexImageEditRequestRejectsMissingImage(t *testing.T) {
	_, err := buildCodexImageResponsesRequest(httptestContext(), &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, dto.ImageRequest{Prompt: "edit"})
	if err == nil || !strings.Contains(err.Error(), "image is required") {
		t.Fatalf("error = %v, want image is required", err)
	}
	if clientErr, ok := AsImageRequestClientError(err); !ok || clientErr.StatusCode != http.StatusBadRequest {
		t.Fatalf("error = %#v, want typed HTTP 400 client error", err)
	}
}

func TestBuildCodexImageEditRequestClassifiesOversizedMultipartBodyAs413(t *testing.T) {
	originalMaxRequestBodyMB := constant.MaxRequestBodyMB
	constant.MaxRequestBodyMB = 1
	t.Cleanup(func() {
		constant.MaxRequestBodyMB = originalMaxRequestBodyMB
	})

	data := append(pngBytes("oversized"), bytes.Repeat([]byte{0}, 1<<20)...)
	c := multipartEditContext(t, nil, []multipartEditFile{{
		field: "image", name: "oversized.png", contentType: "image/png", data: data,
	}})
	t.Cleanup(func() {
		_ = c.Request.Body.Close()
		if c.Request.MultipartForm != nil {
			_ = c.Request.MultipartForm.RemoveAll()
		}
	})

	_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, dto.ImageRequest{Prompt: "edit"})
	if err == nil {
		t.Fatal("buildCodexImageResponsesRequest() returned nil error")
	}
	clientErr, ok := AsImageRequestClientError(err)
	if !ok || clientErr.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("error = %#v, want typed HTTP 413 client error", err)
	}
}
func TestBuildCodexImageEditRequestMultipartImagesMaskAndOptions(t *testing.T) {
	c := multipartEditContext(t, map[string]string{
		"response_format":    "URL",
		"input_fidelity":     "high",
		"output_compression": "85",
		"partial_images":     "2",
	}, []multipartEditFile{
		{field: "image", name: "single.png", contentType: "application/octet-stream", data: pngBytes("single")},
		{field: "image[]", name: "array-first.png", contentType: "image/png", data: pngBytes("array-first")},
		{field: "image[]", name: "array-second.png", contentType: "image/png", data: pngBytes("array-second")},
		{field: "image[10]", name: "indexed-ten.png", contentType: "image/png", data: pngBytes("indexed-ten")},
		{field: "image[2]", name: "indexed-two.png", contentType: "image/png", data: pngBytes("indexed-two")},
		{field: "mask", name: "mask.png", contentType: "image/png", data: pngBytes("mask")},
	})
	converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesEdits,
	}, dto.ImageRequest{Prompt: "combine"})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
	}
	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	jsonPayload := gjson.ParseBytes(payload)
	for index, want := range []string{"single", "array-first", "array-second", "indexed-two", "indexed-ten"} {
		got := imageDataURLPayload(t, jsonPayload.Get("input.0.content."+strconv.Itoa(index+1)+".image_url").String())
		if string(got[len(minimalPNG):]) != want {
			t.Fatalf("input image %d payload suffix = %q, want %q", index, got[len(minimalPNG):], want)
		}
	}
	mask := imageDataURLPayload(t, jsonPayload.Get("tools.0.input_image_mask.image_url").String())
	if string(mask[len(minimalPNG):]) != "mask" {
		t.Fatalf("mask payload suffix = %q, want mask", mask[len(minimalPNG):])
	}
	if got := c.GetString(contextKeyCodexImageResponseFormat); got != "url" {
		t.Fatalf("stored response format = %q, want url", got)
	}
	if got := jsonPayload.Get("tools.0.input_fidelity").String(); got != "high" {
		t.Fatalf("input_fidelity = %q, want high", got)
	}
	for path, want := range map[string]float64{"tools.0.output_compression": 85, "tools.0.partial_images": 2} {
		if value := jsonPayload.Get(path); value.Type != gjson.Number || value.Float() != want {
			t.Fatalf("%s = %s (%s), want JSON number %v", path, value.Raw, value.Type, want)
		}
	}
}

func TestBuildCodexImageEditRequestMultipartSniffsActualMediaType(t *testing.T) {
	t.Run("rejects text declared as PNG", func(t *testing.T) {
		c := multipartEditContext(t, nil, []multipartEditFile{{
			field: "image", name: "pretend.png", contentType: "image/png", data: []byte("not an image"),
		}})
		_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
		if err == nil || !strings.Contains(err.Error(), "pretend.png") || !strings.Contains(err.Error(), "not an image") {
			t.Fatalf("error = %v, want detected non-image error for pretend.png", err)
		}
	})

	t.Run("uses detected PNG despite JPEG declaration", func(t *testing.T) {
		c := multipartEditContext(t, nil, []multipartEditFile{{
			field: "image", name: "actual.png", contentType: "image/jpeg", data: pngBytes("actual"),
		}})
		converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
		if err != nil {
			t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
		}
		payload, err := common.Marshal(converted)
		if err != nil {
			t.Fatalf("marshal converted request: %v", err)
		}
		if value := gjson.ParseBytes(payload).Get("input.0.content.1.image_url").String(); !strings.HasPrefix(value, "data:image/png;base64,") {
			t.Fatalf("data URL = %q, want detected image/png MIME", value)
		}
	})
}

func TestCollectMultipartImageFilesRejectsDuplicateNormalizedIndexes(t *testing.T) {
	c := multipartEditContext(t, nil, []multipartEditFile{
		{field: "image[02]", name: "leading-zero.png", contentType: "image/png", data: pngBytes("leading-zero")},
		{field: "image[2]", name: "plain.png", contentType: "image/png", data: pngBytes("plain")},
	})
	_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
	if err == nil || !strings.Contains(err.Error(), "duplicate image index") {
		t.Fatalf("error = %v, want duplicate image index error", err)
	}
}

func TestBuildCodexImageEditRequestRejectsOutOfRangeImageIndex(t *testing.T) {
	c := multipartEditContext(t, nil, []multipartEditFile{{
		field: "image[18446744073709551616]", name: "too-large-index.png", contentType: "image/png", data: pngBytes("source"),
	}})
	_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
	if err == nil || !strings.Contains(err.Error(), "image index") || !strings.Contains(err.Error(), "out of range") {
		t.Fatalf("error = %v, want explicit out-of-range image index error", err)
	}
}

func TestMultipartImageDataURLLimits(t *testing.T) {
	t.Run("rejects a file over its limit", func(t *testing.T) {
		_, _, err := imageDataURLFromReader("image", "large.png", bytes.NewReader(pngBytes("too-large")), int64(len(minimalPNG)))
		if err == nil || !strings.Contains(err.Error(), "large.png") || !strings.Contains(err.Error(), "per-file limit 8 bytes") {
			t.Fatalf("error = %v, want per-file limit error", err)
		}
		clientErr, ok := AsImageRequestClientError(err)
		if !ok || clientErr.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("error = %#v, want typed HTTP 413 client error", err)
		}
	})

	t.Run("rejects decoded files over their cumulative limit", func(t *testing.T) {
		c := multipartEditContext(t, nil, []multipartEditFile{
			{field: "image", name: "first.png", contentType: "image/png", data: pngBytes("first")},
			{field: "image[]", name: "second.png", contentType: "image/png", data: pngBytes("second")},
		})
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			t.Fatalf("ParseMultipartFormReusable() error = %v", err)
		}
		defer form.RemoveAll()
		files, err := collectMultipartImageFiles(form)
		if err != nil {
			t.Fatalf("collectMultipartImageFiles() error = %v", err)
		}
		_, _, err = multipartFilesToDataURLsWithLimits(files, "image", 1024, int64(len(pngBytes("first"))))
		if err == nil || !strings.Contains(err.Error(), "aggregate limit 13 bytes") {
			t.Fatalf("error = %v, want cumulative limit error", err)
		}
		clientErr, ok := AsImageRequestClientError(err)
		if !ok || clientErr.StatusCode != http.StatusRequestEntityTooLarge {
			t.Fatalf("error = %#v, want typed HTTP 413 client error", err)
		}
	})

	t.Run("keeps invalid internal limit unclassified", func(t *testing.T) {
		_, _, err := imageDataURLFromReader("image", "source.png", bytes.NewReader(pngBytes("source")), -1)
		if err == nil {
			t.Fatal("imageDataURLFromReader() returned nil error")
		}
		if _, ok := AsImageRequestClientError(err); ok {
			t.Fatalf("error = %#v, internal invalid limit must not be classified as client input", err)
		}
	})
}

func TestBuildCodexImageRequestValidatesResponseFormat(t *testing.T) {
	tests := []struct {
		name       string
		format     string
		wantStored string
		wantError  bool
	}{
		{name: "empty defaults", format: "", wantStored: "b64_json"},
		{name: "b64 normalized", format: " B64_JSON ", wantStored: "b64_json"},
		{name: "url normalized", format: " URL ", wantStored: "url"},
		{name: "rejects unsupported", format: "data_url", wantError: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c := httptestContext()
			_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
				RelayMode: relayconstant.RelayModeImagesGenerations,
			}, dto.ImageRequest{
				Model:          CodexImageModel,
				Prompt:         "draw",
				ResponseFormat: test.format,
			})
			if test.wantError {
				if err == nil {
					t.Fatal("buildCodexImageResponsesRequest() returned nil error")
				}
				clientErr, ok := AsImageRequestClientError(err)
				if !ok || clientErr.StatusCode != http.StatusBadRequest {
					t.Fatalf("error = %#v, want typed HTTP 400 client error", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("buildCodexImageResponsesRequest() error = %v", err)
			}
			if got := c.GetString(contextKeyCodexImageResponseFormat); got != test.wantStored {
				t.Fatalf("stored response format = %q, want %q", got, test.wantStored)
			}
		})
	}

	t.Run("multipart rejects unsupported", func(t *testing.T) {
		c := multipartEditContext(t, map[string]string{
			"response_format": "jpeg",
		}, []multipartEditFile{{
			field: "image", name: "source.png", contentType: "image/png", data: pngBytes("source"),
		}})
		_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{
			RelayMode: relayconstant.RelayModeImagesEdits,
		}, dto.ImageRequest{Prompt: "edit"})
		clientErr, ok := AsImageRequestClientError(err)
		if !ok || clientErr.StatusCode != http.StatusBadRequest {
			t.Fatalf("error = %#v, want typed HTTP 400 client error", err)
		}
	})
}

func TestBuildCodexImageEditRequestPreservesBorrowedMultipartFilesForRetry(t *testing.T) {
	previousMemoryLimit := constant.MaxFileDownloadMB
	constant.MaxFileDownloadMB = 1
	t.Cleanup(func() { constant.MaxFileDownloadMB = previousMemoryLimit })

	data := append(pngBytes("source"), bytes.Repeat([]byte{0}, 1<<20)...)
	c := multipartEditContext(t, nil, []multipartEditFile{{
		field: "image", name: "disk-backed.png", contentType: "image/png", data: data,
	}})
	form, err := common.ParseMultipartFormReusable(c)
	if err != nil {
		t.Fatalf("ParseMultipartFormReusable() error = %v", err)
	}
	defer form.RemoveAll()
	c.Request.MultipartForm = form
	file, err := form.File["image"][0].Open()
	if err != nil {
		t.Fatalf("open parsed image: %v", err)
	}
	if _, ok := file.(*os.File); !ok {
		_ = file.Close()
		t.Fatalf("parsed image file = %T, want disk-backed *os.File", file)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close parsed image: %v", err)
	}

	info := &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}
	for attempt := 1; attempt <= 2; attempt++ {
		if _, err := buildCodexImageResponsesRequest(c, info, dto.ImageRequest{Prompt: "edit"}); err != nil {
			t.Fatalf("conversion attempt %d error = %v, want reusable borrowed multipart form", attempt, err)
		}
	}
}

func TestBuildCodexImageEditRequestMultipartRejectsMultipleMasks(t *testing.T) {
	c := multipartEditContext(t, nil, []multipartEditFile{
		{field: "image", name: "source.png", contentType: "image/png", data: pngBytes("source")},
		{field: "mask", name: "first-mask.png", contentType: "image/png", data: pngBytes("first-mask")},
		{field: "mask", name: "second-mask.png", contentType: "image/png", data: pngBytes("second-mask")},
	})
	_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
	if err == nil || !strings.Contains(err.Error(), "only one mask") {
		t.Fatalf("error = %v, want only one mask error", err)
	}
}

func TestBuildCodexImageEditRequestMultipartAfterGinValidation(t *testing.T) {
	c := multipartEditContext(t, map[string]string{"prompt": "edit"}, []multipartEditFile{{
		field: "image", name: "source.png", contentType: "image/png", data: pngBytes("source"),
	}})
	if _, err := c.MultipartForm(); err != nil {
		t.Fatalf("MultipartForm() error = %v", err)
	}
	converted, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
	if err != nil {
		t.Fatalf("buildCodexImageResponsesRequest() error after gin multipart parsing = %v", err)
	}
	payload, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	if !gjson.ParseBytes(payload).Get("input.0.content.1.image_url").Exists() {
		t.Fatal("converted request has no image after gin multipart parsing")
	}
}

func TestBuildCodexImageEditRequestMultipartRejectsNonImage(t *testing.T) {
	c := multipartEditContext(t, nil, []multipartEditFile{{
		field: "image", name: "not-image.bin", contentType: "application/octet-stream", data: []byte("not an image"),
	}})
	_, err := buildCodexImageResponsesRequest(c, &relaycommon.RelayInfo{RelayMode: relayconstant.RelayModeImagesEdits}, dto.ImageRequest{Prompt: "edit"})
	if err == nil || !strings.Contains(err.Error(), "image") || !strings.Contains(err.Error(), "not-image.bin") {
		t.Fatalf("error = %v, want image field and filename", err)
	}
}

type multipartEditFile struct {
	field       string
	name        string
	contentType string
	data        []byte
}

var minimalPNG = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

func pngBytes(suffix string) []byte {
	return append(append([]byte(nil), minimalPNG...), suffix...)
}

func multipartEditContext(t *testing.T, fields map[string]string, files []multipartEditFile) *gin.Context {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatalf("write field %q: %v", key, err)
		}
	}
	for _, file := range files {
		header := make(textproto.MIMEHeader)
		header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": file.field, "filename": file.name}))
		header.Set("Content-Type", file.contentType)
		part, err := writer.CreatePart(header)
		if err != nil {
			t.Fatalf("create file part %q: %v", file.name, err)
		}
		if _, err := part.Write(file.data); err != nil {
			t.Fatalf("write file part %q: %v", file.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	request := httptest.NewRequest(http.MethodPost, "/v1/images/edits", bytes.NewReader(body.Bytes()))
	request.Header.Set("Content-Type", writer.FormDataContentType())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = request
	return c
}

func imageDataURLPayload(t *testing.T, value string) []byte {
	t.Helper()
	parts := strings.SplitN(value, ",", 2)
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "data:image/png;base64") {
		t.Fatalf("data URL = %q, want image/png data URL", value)
	}
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, strings.NewReader(parts[1])))
	if err != nil {
		t.Fatalf("decode data URL: %v", err)
	}
	return data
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

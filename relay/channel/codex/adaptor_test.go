package codex

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func TestCodexAdaptorImageGenerationRoundTrip(t *testing.T) {
	service.InitHttpClient()
	var upstreamBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Path; got != "/backend-api/codex/responses" {
			t.Errorf("upstream path = %q, want /backend-api/codex/responses", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer access-token" {
			t.Errorf("Authorization = %q", got)
		}
		if got := r.Header.Get("chatgpt-account-id"); got != "account-id" {
			t.Errorf("chatgpt-account-id = %q", got)
		}
		var err error
		upstreamBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read upstream body: %v", err)
		}
		if r.ContentLength != int64(len(upstreamBody)) {
			t.Errorf("ContentLength = %d, want %d", r.ContentLength, len(upstreamBody))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Join([]string{
			`data: {"type":"response.completed","response":{"created_at":1710000000,"output":[{"type":"image_generation_call","result":"aW1hZ2U=","output_format":"png"}],"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`,
			"",
			"data: [DONE]",
			"",
		}, "\n"))
	}))
	defer upstream.Close()

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(`{"model":"gpt-image-2","prompt":"draw a tree"}`))
	c.Request.Header.Set("Content-Type", "application/json; charset=utf-8")
	info := codexImageTestRelayInfo(relayconstant.RelayModeImagesGenerations, upstream.URL)
	adaptor := &Adaptor{}

	converted, err := adaptor.ConvertImageRequest(c, info, dto.ImageRequest{
		Model:  CodexImageModel,
		Prompt: "draw a tree",
	})
	if err != nil {
		t.Fatalf("ConvertImageRequest() error = %v", err)
	}
	bodyJSON, err := common.Marshal(converted)
	if err != nil {
		t.Fatalf("marshal converted request: %v", err)
	}
	body, size, closer, err := relaycommon.NewOutboundJSONBody(bodyJSON)
	if err != nil {
		t.Fatalf("NewOutboundJSONBody() error = %v", err)
	}
	defer closer.Close()
	info.UpstreamRequestBodySize = size

	rawResponse, err := adaptor.DoRequest(c, info, body)
	if err != nil {
		t.Fatalf("DoRequest() error = %v", err)
	}
	response := rawResponse.(*http.Response)
	usage, apiErr := adaptor.DoResponse(c, response, info)
	if apiErr != nil {
		t.Fatalf("DoResponse() error = %v", apiErr)
	}
	if got := usage.(*dto.Usage).TotalTokens; got != 5 {
		t.Fatalf("TotalTokens = %d, want 5", got)
	}
	if got := gjson.GetBytes(upstreamBody, "model").String(); got != defaultImagesMainModel {
		t.Fatalf("upstream model = %q, want %q", got, defaultImagesMainModel)
	}
	if got := gjson.GetBytes(upstreamBody, "tools.0.type").String(); got != imageGenerationTool {
		t.Fatalf("tool type = %q, want %q", got, imageGenerationTool)
	}
	if got := gjson.GetBytes(upstreamBody, "tools.0.action").String(); got != "generate" {
		t.Fatalf("tool action = %q, want generate", got)
	}
	if !gjson.GetBytes(upstreamBody, "stream").Bool() {
		t.Fatal("stream = false, want true")
	}
	var imageResponse dto.ImageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &imageResponse); err != nil {
		t.Fatalf("decode downstream image response: %v", err)
	}
	if got := imageResponse.Data[0].B64Json; got != "aW1hZ2U=" {
		t.Fatalf("downstream b64_json = %q", got)
	}
}

func TestCodexAdaptorMultipartImageEditSurvivesValidationAndRetry(t *testing.T) {
	service.InitHttpClient()
	var upstreamBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var readErr error
		upstreamBody, readErr = io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read upstream body: %v", readErr)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"output":[{"type":"image_generation_call","result":"ZWRpdGVk","output_format":"png"}],
			"usage":{"input_tokens":4,"output_tokens":6,"total_tokens":10}
		}`)
	}))
	defer upstream.Close()

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("model", CodexImageModel)
	_ = writer.WriteField("prompt", "make it blue")
	_ = writer.WriteField("response_format", "url")
	part, err := writer.CreateFormFile("image", "source.png")
	if err != nil {
		t.Fatalf("CreateFormFile() error = %v", err)
	}
	if _, err = part.Write(append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, []byte("source")...)); err != nil {
		t.Fatalf("write image: %v", err)
	}
	if err = writer.Close(); err != nil {
		t.Fatalf("close multipart writer: %v", err)
	}

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits", bytes.NewReader(body.Bytes()))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	request, err := helper.GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesEdits)
	if err != nil {
		t.Fatalf("GetAndValidOpenAIImageRequest() error = %v", err)
	}
	defer c.Request.MultipartForm.RemoveAll()

	info := codexImageTestRelayInfo(relayconstant.RelayModeImagesEdits, upstream.URL)
	adaptor := &Adaptor{}
	var convertedJSON []byte
	for attempt := 1; attempt <= 2; attempt++ {
		converted, convertErr := adaptor.ConvertImageRequest(c, info, *request)
		if convertErr != nil {
			t.Fatalf("ConvertImageRequest() attempt %d error = %v", attempt, convertErr)
		}
		payload, marshalErr := common.Marshal(converted)
		if marshalErr != nil {
			t.Fatalf("marshal attempt %d: %v", attempt, marshalErr)
		}
		convertedJSON = payload
		if got := gjson.GetBytes(payload, "tools.0.action").String(); got != "edit" {
			t.Fatalf("attempt %d action = %q, want edit", attempt, got)
		}
		imageURL := gjson.GetBytes(payload, "input.0.content.1.image_url").String()
		if !strings.HasPrefix(imageURL, "data:image/png;base64,") {
			t.Fatalf("attempt %d image_url = %q, want PNG data URL", attempt, imageURL)
		}
	}

	outboundBody, size, closer, err := relaycommon.NewOutboundJSONBody(convertedJSON)
	if err != nil {
		t.Fatalf("NewOutboundJSONBody() error = %v", err)
	}
	defer closer.Close()
	info.UpstreamRequestBodySize = size
	rawResponse, err := adaptor.DoRequest(c, info, outboundBody)
	if err != nil {
		t.Fatalf("DoRequest() error = %v", err)
	}
	usage, apiErr := adaptor.DoResponse(c, rawResponse.(*http.Response), info)
	if apiErr != nil {
		t.Fatalf("DoResponse() error = %v", apiErr)
	}
	if got := usage.(*dto.Usage).TotalTokens; got != 10 {
		t.Fatalf("TotalTokens = %d, want 10", got)
	}
	if imageURL := gjson.GetBytes(upstreamBody, "input.0.content.1.image_url").String(); !strings.HasPrefix(imageURL, "data:image/png;base64,") {
		t.Fatalf("upstream edit image_url = %q, want PNG data URL", imageURL)
	}
	var imageResponse dto.ImageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &imageResponse); err != nil {
		t.Fatalf("decode downstream response: %v", err)
	}
	if got := imageResponse.Data[0].Url; got != "data:image/png;base64,ZWRpdGVk" {
		t.Fatalf("downstream URL = %q", got)
	}
}

func TestCodexAdaptorImageModesDoNotEnableOtherEndpoints(t *testing.T) {
	adaptor := &Adaptor{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	info := codexImageTestRelayInfo(relayconstant.RelayModeChatCompletions, "https://example.invalid")

	if _, err := adaptor.ConvertImageRequest(c, info, dto.ImageRequest{}); err == nil {
		t.Fatal("ConvertImageRequest() for chat mode returned nil error")
	}
	if _, err := adaptor.GetRequestURL(info); err == nil {
		t.Fatal("GetRequestURL() for chat mode returned nil error")
	} else if !strings.Contains(err.Error(), "/v1/images/generations") ||
		!strings.Contains(err.Error(), "/v1/images/edits") {
		t.Fatalf("GetRequestURL() error = %q, want supported image endpoints", err)
	}
}

func TestCodexAdaptorImageRoutingKeepsResponsesRoutes(t *testing.T) {
	adaptor := &Adaptor{}
	for _, test := range []struct {
		name string
		mode int
		base string
		path string
	}{
		{name: "responses root", mode: relayconstant.RelayModeResponses, base: "https://chatgpt.example", path: "/backend-api/codex/responses"},
		{name: "compact path", mode: relayconstant.RelayModeResponsesCompact, base: "https://chatgpt.example/base/", path: "/backend-api/codex/responses/compact"},
		{name: "generation root slash", mode: relayconstant.RelayModeImagesGenerations, base: "https://chatgpt.example/", path: "/backend-api/codex/responses"},
		{name: "edit path multiple slashes", mode: relayconstant.RelayModeImagesEdits, base: "https://chatgpt.example/base///", path: "/backend-api/codex/responses"},
	} {
		t.Run(test.name, func(t *testing.T) {
			info := codexImageTestRelayInfo(test.mode, test.base)
			got, err := adaptor.GetRequestURL(info)
			if err != nil {
				t.Fatalf("GetRequestURL() error = %v", err)
			}
			want := strings.TrimRight(test.base, "/") + test.path
			if got != want {
				t.Fatalf("GetRequestURL() = %q, want %q", got, want)
			}
		})
	}
}

func TestCodexResponsesImageShortcut(t *testing.T) {
	adaptor := &Adaptor{}
	newContext := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
		return c
	}
	responsesInfo := func(mode int) *relaycommon.RelayInfo {
		return codexImageTestRelayInfo(mode, "https://chatgpt.example")
	}
	explicitImageTool := json.RawMessage(`[{"type":"image_generation","model":"gpt-image-2"}]`)

	t.Run("converts direct image model string input", func(t *testing.T) {
		info := responsesInfo(relayconstant.RelayModeResponses)
		converted, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), info, dto.OpenAIResponsesRequest{
			Model: CodexImageModel,
			Input: json.RawMessage(`"draw a red fox"`),
		})
		if err != nil {
			t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
		}
		request, ok := converted.(dto.OpenAIResponsesRequest)
		if !ok {
			t.Fatalf("converted request type = %T, want dto.OpenAIResponsesRequest", converted)
		}
		payload, err := common.Marshal(request)
		if err != nil {
			t.Fatalf("marshal converted request: %v", err)
		}
		if got := gjson.GetBytes(payload, "model").String(); got != defaultImagesMainModel {
			t.Fatalf("model = %q, want %q", got, defaultImagesMainModel)
		}
		if got := gjson.GetBytes(payload, "tools.0.type").String(); got != imageGenerationTool {
			t.Fatalf("tool type = %q, want %q", got, imageGenerationTool)
		}
		if got := gjson.GetBytes(payload, "tools.0.model").String(); got != CodexImageModel {
			t.Fatalf("tool model = %q, want %q", got, CodexImageModel)
		}
		if got := gjson.GetBytes(payload, "input.0.content.0.text").String(); got != "draw a red fox" {
			t.Fatalf("input text = %q, want draw a red fox", got)
		}
		if !gjson.GetBytes(payload, "stream").Bool() || gjson.GetBytes(payload, "store").Bool() {
			t.Fatalf("stream/store = %s, want stream=true and store=false", payload)
		}
		if info.IsStream {
			t.Fatal("RelayInfo.IsStream = true before upstream success")
		}
	})

	t.Run("converts user message input", func(t *testing.T) {
		converted, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), responsesInfo(relayconstant.RelayModeResponses), dto.OpenAIResponsesRequest{
			Model: CodexImageModel,
			Input: json.RawMessage(`[{"role":"user","content":[{"type":"input_text","text":"draw a blue whale"}]}]`),
		})
		if err != nil {
			t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
		}
		payload, err := common.Marshal(converted)
		if err != nil {
			t.Fatalf("marshal converted request: %v", err)
		}
		if got := gjson.GetBytes(payload, "input.0.content.0.text").String(); got != "draw a blue whale" {
			t.Fatalf("input text = %q, want draw a blue whale", got)
		}
	})

	t.Run("leaves other responses untouched", func(t *testing.T) {
		converted, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), responsesInfo(relayconstant.RelayModeResponses), dto.OpenAIResponsesRequest{
			Model: "gpt-5.6-luna",
			Input: json.RawMessage(`"draw a red fox"`),
		})
		if err != nil {
			t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
		}
		request := converted.(dto.OpenAIResponsesRequest)
		if request.Model != "gpt-5.6-luna" {
			t.Fatalf("model = %q, want unchanged model", request.Model)
		}
	})

	t.Run("forces explicit image tool requests through the image model", func(t *testing.T) {
		info := responsesInfo(relayconstant.RelayModeResponses)
		converted, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), info, dto.OpenAIResponsesRequest{
			Model: "gpt-5.6-luna",
			Input: json.RawMessage(`"draw a red fox"`),
			Tools: explicitImageTool,
		})
		if err != nil {
			t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
		}
		payload, err := common.Marshal(converted)
		if err != nil {
			t.Fatalf("marshal converted request: %v", err)
		}
		if got := gjson.GetBytes(payload, "tools.0.model").String(); got != CodexImageModel {
			t.Fatalf("tool model = %q, want %q", got, CodexImageModel)
		}
		if info.IsStream {
			t.Fatal("RelayInfo.IsStream = true before upstream success")
		}
	})

	t.Run("leaves compact image tool requests untouched", func(t *testing.T) {
		converted, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), responsesInfo(relayconstant.RelayModeResponsesCompact), dto.OpenAIResponsesRequest{
			Model: "gpt-5.6-luna",
			Input: json.RawMessage(`"draw a red fox"`),
			Tools: explicitImageTool,
		})
		if err != nil {
			t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
		}
		if got := converted.(dto.OpenAIResponsesRequest).Model; got != "gpt-5.6-luna" {
			t.Fatalf("model = %q, want unchanged compact model", got)
		}
	})

	t.Run("rejects missing direct image prompt", func(t *testing.T) {
		_, err := adaptor.ConvertOpenAIResponsesRequest(newContext(), responsesInfo(relayconstant.RelayModeResponses), dto.OpenAIResponsesRequest{Model: CodexImageModel})
		if err == nil {
			t.Fatal("ConvertOpenAIResponsesRequest() error = nil, want missing prompt error")
		}
	})
}

func TestCodexResponsesImageShortcutOutput(t *testing.T) {
	oldStreamingTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldStreamingTimeout })

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	c.Set(contextKeyCodexResponsesImageShortcut, true)
	info := codexImageTestRelayInfo(relayconstant.RelayModeResponses, "https://chatgpt.example")
	info.IsStream = true
	response := &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(strings.Join([]string{
			`data: {"type":"response.output_text.delta","delta":"generating"}`,
			`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","result":"aW1hZ2U=","output_format":"png"}}`,
			`data: {"type":"response.completed","response":{"output":[{"type":"image_generation_call","result":"aW1hZ2U=","output_format":"png"}],"usage":{"input_tokens":1,"output_tokens":2,"total_tokens":3}}}`,
			"data: [DONE]",
			"",
		}, "\n\n"))),
	}

	usage, apiErr := (&Adaptor{}).DoResponse(c, response, info)
	if apiErr != nil {
		t.Fatalf("DoResponse() error = %v", apiErr)
	}
	if got := usage.(*dto.Usage).TotalTokens; got != 3 {
		t.Fatalf("TotalTokens = %d, want 3", got)
	}
	body := recorder.Body.String()
	for _, want := range []string{
		`"type":"response.output_text.delta"`,
		`"delta":"generating"`,
		`"type":"image_generation_call"`,
		`"result":"aW1hZ2U="`,
		`"output_format":"png"`,
		`"delta":"![generated image](data:image/png;base64,aW1hZ2U=)"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("downstream Responses stream missing %s: %s", want, body)
		}
	}
	if strings.Index(body, `"delta":"![generated image](data:image/png;base64,aW1hZ2U=)"`) > strings.Index(body, `"type":"response.completed"`) {
		t.Fatalf("renderable image delta must precede response.completed: %s", body)
	}
}

func codexImageTestRelayInfo(mode int, baseURL string) *relaycommon.RelayInfo {
	return &relaycommon.RelayInfo{
		RelayMode: mode,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeCodex,
			ApiType:        constant.APITypeCodex,
			ChannelBaseUrl: baseURL,
			ApiKey:         `{"access_token":"access-token","account_id":"account-id"}`,
		},
	}
}

func TestGetRequestURLAlphaSearch(t *testing.T) {
	adaptor := &Adaptor{}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeCodex,
			ChannelBaseUrl: "https://chatgpt.com",
		},
		RelayMode: relayconstant.RelayModeAlphaSearch,
	}

	url, err := adaptor.GetRequestURL(info)
	if err != nil {
		t.Fatalf("GetRequestURL() error = %v", err)
	}
	if url != "https://chatgpt.com/backend-api/codex/alpha/search" {
		t.Fatalf("GetRequestURL() = %q", url)
	}
}

func TestCodexAdaptorResponsesCompactKeepsNormalRequest(t *testing.T) {
	adaptor := &Adaptor{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := codexImageTestRelayInfo(relayconstant.RelayModeResponsesCompact, "https://chatgpt.example")
	temperature := 0.2
	request := dto.OpenAIResponsesRequest{
		Model:        "gpt-5",
		Instructions: json.RawMessage(`"keep me"`),
		Store:        json.RawMessage(`true`),
		Temperature:  &temperature,
	}

	converted, err := adaptor.ConvertOpenAIResponsesRequest(c, info, request)
	if err != nil {
		t.Fatalf("ConvertOpenAIResponsesRequest() error = %v", err)
	}
	got, ok := converted.(dto.OpenAIResponsesRequest)
	if !ok {
		t.Fatalf("converted type = %T", converted)
	}
	if string(got.Store) != "true" || got.Temperature == nil || *got.Temperature != temperature {
		t.Fatalf("compact request was normalized: %#v", got)
	}
	if info.IsStream || c.GetBool(contextKeyCodexResponsesImageShortcut) {
		t.Fatal("compact request unexpectedly enabled image shortcut streaming")
	}
}

func TestCodexSetupRequestHeaderUsesSSEForResponsesImageShortcut(t *testing.T) {
	adaptor := &Adaptor{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	info := codexImageTestRelayInfo(relayconstant.RelayModeResponses, "https://chatgpt.example")
	c.Set(contextKeyCodexResponsesImageShortcut, true)
	header := make(http.Header)
	if err := adaptor.SetupRequestHeader(c, &header, info); err != nil {
		t.Fatalf("SetupRequestHeader() error = %v", err)
	}
	if info.IsStream {
		t.Fatal("shortcut header setup must not mark the downstream response as streaming")
	}
	if got := header.Get("Accept"); got != "text/event-stream" {
		t.Fatalf("Accept = %q, want text/event-stream", got)
	}
	if got := header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
}

func TestCodexSetupRequestHeaderUsesSSEForImages(t *testing.T) {
	adaptor := &Adaptor{}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", nil)
	info := codexImageTestRelayInfo(relayconstant.RelayModeImagesGenerations, "https://chatgpt.example")
	header := make(http.Header)
	if err := adaptor.SetupRequestHeader(c, &header, info); err != nil {
		t.Fatalf("SetupRequestHeader() error = %v", err)
	}
	if got := header.Get("Accept"); got != "text/event-stream" {
		t.Fatalf("Accept = %q, want text/event-stream", got)
	}
	if got := header.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", got)
	}
	if got := header.Get("Authorization"); got != "Bearer access-token" {
		t.Fatalf("Authorization = %q", got)
	}
}

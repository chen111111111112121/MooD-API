package codex

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

func TestParseCodexImageResponseSSECompleted(t *testing.T) {
	c := newCodexImageResponseContext("b64_json")
	resp := codexImageHTTPResponse("text/event-stream", strings.Join([]string{
		`data: {"type":"response.created","response":{"id":"resp_1"}}`,
		"",
		`data: {"type":"response.completed","response":{"created_at":1710000000,"output":[{"type":"image_generation_call","result":"Zmlyc3Q=","revised_prompt":"a revised prompt","output_format":"png","background":"opaque","quality":"high","size":"1024x1024"}],"usage":{"input_tokens":11,"output_tokens":7,"total_tokens":18,"input_tokens_details":{"cached_tokens":3}}}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n"))

	imageResponse, err := parseCodexImageResponse(c, resp)
	if err != nil {
		t.Fatalf("parseCodexImageResponse() error = %v", err)
	}
	if imageResponse.Created != 1710000000 {
		t.Fatalf("Created = %d, want 1710000000", imageResponse.Created)
	}
	if len(imageResponse.Data) != 1 {
		t.Fatalf("len(Data) = %d, want 1", len(imageResponse.Data))
	}
	if got := imageResponse.Data[0].B64Json; got != "Zmlyc3Q=" {
		t.Fatalf("B64Json = %q, want %q", got, "Zmlyc3Q=")
	}
	if got := imageResponse.Data[0].RevisedPrompt; got != "a revised prompt" {
		t.Fatalf("RevisedPrompt = %q", got)
	}
	if imageResponse.OutputFormat != "png" || imageResponse.Background != "opaque" ||
		imageResponse.Quality != "high" || imageResponse.Size != "1024x1024" {
		t.Fatalf("metadata = %#v", imageResponse)
	}
	assertCodexImageUsage(t, imageResponse.Usage, 11, 7, 18)
	if imageResponse.Usage.PromptTokensDetails.CachedTokens != 3 {
		t.Fatalf("cached tokens = %d, want 3", imageResponse.Usage.PromptTokensDetails.CachedTokens)
	}
}

func TestParseCodexImageResponseSSEPrecedence(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "partial fallback",
			body: strings.Join([]string{
				`data: {"type":"response.image_generation_call.partial_image","partial_image_b64":"cGFydGlhbA==","partial_image_index":0,"output_format":"webp"}`,
				"",
				"data: [DONE]",
				"",
			}, "\n"),
			want: "cGFydGlhbA==",
		},
		{
			name: "output item done overrides partial",
			body: strings.Join([]string{
				`data: {"type":"response.image_generation_call.partial_image","partial_image_b64":"cGFydGlhbA=="}`,
				"",
				`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","result":"ZG9uZQ=="}}`,
				"",
				"data: [DONE]",
				"",
			}, "\n"),
			want: "ZG9uZQ==",
		},
		{
			name: "completed overrides output item done and partial",
			body: strings.Join([]string{
				`data: {"type":"response.image_generation_call.partial_image","partial_image_b64":"cGFydGlhbA=="}`,
				"",
				`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","result":"ZG9uZQ=="}}`,
				"",
				`data: {"type":"response.completed","response":{"output":[{"type":"image_generation_call","result":"Y29tcGxldGVk"}]}}`,
				"",
				"data: [DONE]",
				"",
			}, "\n"),
			want: "Y29tcGxldGVk",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := codexImageHTTPResponse("text/event-stream", test.body)
			imageResponse, err := parseCodexImageResponse(newCodexImageResponseContext("b64_json"), resp)
			if err != nil {
				t.Fatalf("parseCodexImageResponse() error = %v", err)
			}
			if len(imageResponse.Data) != 1 {
				t.Fatalf("len(Data) = %d, want 1", len(imageResponse.Data))
			}
			if got := imageResponse.Data[0].B64Json; got != test.want {
				t.Fatalf("B64Json = %q, want %q", got, test.want)
			}
		})
	}
}

func TestParseCodexImageResponseSSEOutputItemDoneUsesCompletedUsage(t *testing.T) {
	resp := codexImageHTTPResponse("text/event-stream", strings.Join([]string{
		`data: {"type":"response.output_item.done","item":{"type":"image_generation_call","result":"ZG9uZQ==","revised_prompt":"done prompt"}}`,
		"",
		`data: {"type":"response.completed","response":{"created_at":1710000001,"output":[],"usage":{"input_tokens":5,"output_tokens":9}}}`,
		"",
		"data: [DONE]",
		"",
	}, "\n"))

	imageResponse, err := parseCodexImageResponse(newCodexImageResponseContext("b64_json"), resp)
	if err != nil {
		t.Fatalf("parseCodexImageResponse() error = %v", err)
	}
	if got := imageResponse.Data[0].B64Json; got != "ZG9uZQ==" {
		t.Fatalf("B64Json = %q", got)
	}
	if imageResponse.Created != 1710000001 {
		t.Fatalf("Created = %d, want 1710000001", imageResponse.Created)
	}
	assertCodexImageUsage(t, imageResponse.Usage, 5, 9, 14)
}

func TestParseCodexImageResponseJSONMultipleImagesAsDataURLs(t *testing.T) {
	c := newCodexImageResponseContext("url")
	resp := codexImageHTTPResponse("application/json", `{
		"id":"resp_1",
		"created_at":1710000002,
		"output":[
			{"type":"image_generation_call","result":"Zmlyc3Q=","output_format":"jpeg","revised_prompt":"first"},
			{"type":"message","content":[{"type":"output_text","text":"ignored"}]},
			{"type":"image_generation_call","result":"data:image/webp;base64,c2Vjb25k","output_format":"webp","revised_prompt":"second"}
		],
		"usage":{"prompt_tokens":4,"completion_tokens":6,"total_tokens":10}
	}`)

	imageResponse, err := parseCodexImageResponse(c, resp)
	if err != nil {
		t.Fatalf("parseCodexImageResponse() error = %v", err)
	}
	if len(imageResponse.Data) != 2 {
		t.Fatalf("len(Data) = %d, want 2", len(imageResponse.Data))
	}
	if got := imageResponse.Data[0].Url; got != "data:image/jpeg;base64,Zmlyc3Q=" {
		t.Fatalf("first URL = %q", got)
	}
	if got := imageResponse.Data[1].Url; got != "data:image/webp;base64,c2Vjb25k" {
		t.Fatalf("second URL = %q", got)
	}
	if imageResponse.Data[0].B64Json != "" || imageResponse.Data[1].B64Json != "" {
		t.Fatalf("url response unexpectedly contains b64_json: %#v", imageResponse.Data)
	}
	assertCodexImageUsage(t, imageResponse.Usage, 4, 6, 10)
}

func TestParseCodexImageResponseB64StripsDataURLPrefix(t *testing.T) {
	resp := codexImageHTTPResponse("application/json", `{
		"output":[{"type":"image_generation_call","result":"data:image/png;base64,Ynl0ZXM="}]
	}`)
	imageResponse, err := parseCodexImageResponse(newCodexImageResponseContext("b64_json"), resp)
	if err != nil {
		t.Fatalf("parseCodexImageResponse() error = %v", err)
	}
	if got := imageResponse.Data[0].B64Json; got != "Ynl0ZXM=" {
		t.Fatalf("B64Json = %q, want raw base64", got)
	}
}

func TestCodexImageHandlerWritesOpenAIImageResponse(t *testing.T) {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Set(contextKeyCodexImageResponseFormat, "b64_json")
	resp := codexImageHTTPResponse("application/json", `{
		"output":[{"type":"image_generation_call","result":"aW1hZ2U="}],
		"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}
	}`)

	usage, apiErr := CodexImageHandler(c, resp, &relaycommon.RelayInfo{})
	if apiErr != nil {
		t.Fatalf("CodexImageHandler() error = %v", apiErr)
	}
	assertCodexImageUsage(t, usage, 2, 3, 5)
	if got := recorder.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	var imageResponse dto.ImageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &imageResponse); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got := imageResponse.Data[0].B64Json; got != "aW1hZ2U=" {
		t.Fatalf("B64Json = %q", got)
	}
}

func TestParseCodexImageResponseRejectsMissingOrMalformedResults(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		wantError   string
	}{
		{
			name:        "completed without image",
			contentType: "text/event-stream",
			body:        "data: {\"type\":\"response.completed\",\"response\":{\"output\":[]}}\n\ndata: [DONE]\n\n",
			wantError:   "no image result",
		},
		{
			name:        "malformed SSE",
			contentType: "text/event-stream",
			body:        "data: {not-json}\n\n",
			wantError:   "decode Codex image SSE event",
		},
		{
			name:        "malformed JSON",
			contentType: "application/json",
			body:        `{"output":`,
			wantError:   "decode Codex image JSON response",
		},
		{
			name:        "failed stream event",
			contentType: "text/event-stream",
			body:        "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"generation failed\",\"type\":\"image_generation_error\",\"code\":\"generation_failed\"}}}\n\n",
			wantError:   "generation failed",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := codexImageHTTPResponse(test.contentType, test.body)
			_, err := parseCodexImageResponse(newCodexImageResponseContext("b64_json"), resp)
			if err == nil || !strings.Contains(err.Error(), test.wantError) {
				t.Fatalf("error = %v, want containing %q", err, test.wantError)
			}
		})
	}
}

func TestCodexImageHandlerPreservesJSONFailureEvent(t *testing.T) {
	tests := []struct {
		name      string
		eventType string
		body      string
	}{
		{
			name:      "response failed",
			eventType: "response.failed",
			body:      `{"type":"response.failed","response":{"error":{"message":"generation failed","type":"image_generation_error","code":"generation_failed"}}}`,
		},
		{
			name:      "response error",
			eventType: "response.error",
			body:      `{"type":"response.error","error":{"message":"generation failed","type":"image_generation_error","code":"generation_failed"}}`,
		},
		{
			name:      "error",
			eventType: "error",
			body:      `{"type":"error","error":{"message":"generation failed","type":"image_generation_error","code":"generation_failed"}}`,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Set(contextKeyCodexImageResponseFormat, "b64_json")

			_, apiErr := CodexImageHandler(
				c,
				codexImageHTTPResponse("application/json", test.body),
				&relaycommon.RelayInfo{},
			)
			if apiErr == nil {
				t.Fatalf("CodexImageHandler() error = nil for %s", test.eventType)
			}
			if apiErr.StatusCode != http.StatusBadGateway {
				t.Fatalf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusBadGateway)
			}
			openAIError := apiErr.ToOpenAIError()
			if openAIError.Message != "generation failed" {
				t.Fatalf("message = %q, want generation failed", openAIError.Message)
			}
			if openAIError.Type != "image_generation_error" {
				t.Fatalf("type = %q, want image_generation_error", openAIError.Type)
			}
			if got := stringCode(openAIError.Code); got != "generation_failed" {
				t.Fatalf("code = %q, want generation_failed", got)
			}
		})
	}
}

func TestReadBoundedCodexResponseRejectsOverflow(t *testing.T) {
	data, err := readBoundedCodexResponse(strings.NewReader("123456"), 5)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("error = %v, want size limit error", err)
	}
	if data != nil {
		t.Fatalf("data = %q, want nil", data)
	}
}

func TestCodexErrorHandlerParsesJSONSSEPlainAndEmpty(t *testing.T) {
	tests := []struct {
		name        string
		contentType string
		body        string
		status      int
		wantMessage string
		wantType    string
		wantCode    string
	}{
		{
			name:        "JSON",
			contentType: "application/json",
			body:        `{"error":{"message":"invalid image","type":"invalid_request_error","code":"invalid_image"}}`,
			status:      http.StatusBadRequest,
			wantMessage: "invalid image",
			wantType:    "invalid_request_error",
			wantCode:    "invalid_image",
		},
		{
			name:        "SSE",
			contentType: "text/event-stream",
			body:        "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"generation failed\",\"type\":\"image_generation_error\",\"code\":\"generation_failed\"}}}\n\n",
			status:      http.StatusTooManyRequests,
			wantMessage: "generation failed",
			wantType:    "image_generation_error",
			wantCode:    "generation_failed",
		},
		{
			name:        "plain text",
			contentType: "text/plain",
			body:        "upstream unavailable",
			status:      http.StatusServiceUnavailable,
			wantMessage: "upstream unavailable",
			wantType:    "upstream_error",
			wantCode:    "http_503",
		},
		{
			name:        "empty",
			contentType: "application/json",
			status:      http.StatusBadGateway,
			wantMessage: "upstream returned HTTP 502 Bad Gateway with an empty response body",
			wantType:    "upstream_error",
			wantCode:    "http_502",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			resp := codexImageHTTPResponseWithStatus(test.contentType, test.body, test.status)
			apiErr := CodexErrorHandler(resp)
			if apiErr == nil {
				t.Fatal("CodexErrorHandler() returned nil")
			}
			if apiErr.StatusCode != test.status {
				t.Fatalf("StatusCode = %d, want %d", apiErr.StatusCode, test.status)
			}
			openAIError := apiErr.ToOpenAIError()
			if openAIError.Message != test.wantMessage {
				t.Fatalf("message = %q, want %q", openAIError.Message, test.wantMessage)
			}
			if openAIError.Type != test.wantType {
				t.Fatalf("type = %q, want %q", openAIError.Type, test.wantType)
			}
			if got := stringCode(openAIError.Code); got != test.wantCode {
				t.Fatalf("code = %q, want %q", got, test.wantCode)
			}
		})
	}
}

func TestCodexErrorHandlerTruncatesBodyAt2048Bytes(t *testing.T) {
	body := strings.Repeat("x", codexErrorBodyLimit) + "SECRET_TAIL"
	apiErr := CodexErrorHandler(codexImageHTTPResponseWithStatus("text/plain", body, http.StatusBadGateway))
	if apiErr == nil {
		t.Fatal("CodexErrorHandler() returned nil")
	}
	message := apiErr.ToOpenAIError().Message
	if len(message) > codexErrorBodyLimit {
		t.Fatalf("message length = %d, want <= %d", len(message), codexErrorBodyLimit)
	}
	if strings.Contains(message, "SECRET_TAIL") {
		t.Fatalf("message leaked truncated tail: %q", message)
	}
}

func newCodexImageResponseContext(responseFormat string) *gin.Context {
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Set(contextKeyCodexImageResponseFormat, responseFormat)
	return c
}

func codexImageHTTPResponse(contentType, body string) *http.Response {
	return codexImageHTTPResponseWithStatus(contentType, body, http.StatusOK)
}

func codexImageHTTPResponseWithStatus(contentType, body string, status int) *http.Response {
	header := make(http.Header)
	header.Set("Content-Type", contentType)
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func assertCodexImageUsage(t *testing.T, usage *dto.Usage, prompt, completion, total int) {
	t.Helper()
	if usage == nil {
		t.Fatal("usage is nil")
	}
	if usage.PromptTokens != prompt || usage.InputTokens != prompt {
		t.Fatalf("prompt/input tokens = %d/%d, want %d", usage.PromptTokens, usage.InputTokens, prompt)
	}
	if usage.CompletionTokens != completion || usage.OutputTokens != completion {
		t.Fatalf("completion/output tokens = %d/%d, want %d", usage.CompletionTokens, usage.OutputTokens, completion)
	}
	if usage.TotalTokens != total {
		t.Fatalf("total tokens = %d, want %d", usage.TotalTokens, total)
	}
}

func stringCode(code any) string {
	if code == nil {
		return ""
	}
	if value, ok := code.(string); ok {
		return value
	}
	data, _ := json.Marshal(code)
	return string(data)
}

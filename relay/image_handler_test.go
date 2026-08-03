package relay

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func TestShouldConvertImageRequestForcesCodexThroughPassThrough(t *testing.T) {
	codexInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeCodex}}
	openAIInfo := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeOpenAI}}

	if !shouldConvertImageRequest(codexInfo, true, true) {
		t.Fatal("Codex image request was not converted when pass-through settings were enabled")
	}
	if shouldConvertImageRequest(openAIInfo, true, false) {
		t.Fatal("OpenAI image request was converted when global pass-through was enabled")
	}
	if shouldConvertImageRequest(openAIInfo, false, true) {
		t.Fatal("OpenAI image request was converted when channel pass-through was enabled")
	}
	if !shouldConvertImageRequest(openAIInfo, false, false) {
		t.Fatal("OpenAI image request was not converted when pass-through was disabled")
	}
}

func TestHandleImageUpstreamErrorUsesCodexParser(t *testing.T) {
	for _, test := range []struct {
		name        string
		contentType string
		body        string
		wantMessage string
	}{
		{
			name:        "json",
			contentType: "application/json",
			body:        `{"error":{"message":"json failure","type":"invalid_request_error","code":"bad_image"}}`,
			wantMessage: "json failure",
		},
		{
			name:        "sse",
			contentType: "text/event-stream",
			body:        "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"sse failure\"}}}\n\n",
			wantMessage: "sse failure",
		},
		{
			name:        "plain",
			contentType: "text/plain",
			body:        "plain failure",
			wantMessage: "plain failure",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     http.Header{"Content-Type": []string{test.contentType}},
				Body:       io.NopCloser(strings.NewReader(test.body)),
			}
			info := &relaycommon.RelayInfo{ChannelMeta: &relaycommon.ChannelMeta{ApiType: constant.APITypeCodex}}
			apiErr := handleImageUpstreamError(context.Background(), info, resp)
			if apiErr == nil || apiErr.ToOpenAIError().Message != test.wantMessage {
				t.Fatalf("error = %#v, want message %q", apiErr, test.wantMessage)
			}
		})
	}
}

func TestImageHelperIsolatesCodexRetryStateAndPreservesConvertedBodyAccounting(t *testing.T) {
	service.InitHttpClient()
	type capturedRequest struct {
		path          string
		accept        string
		contentType   string
		contentLength int64
		body          []byte
	}
	var codexRequest capturedRequest
	codexUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		codexRequest = captureImageHelperRequest(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = io.WriteString(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"codex retry later\",\"code\":\"rate_limit\"}}}\n\n")
	}))
	defer codexUpstream.Close()

	var openAIRequest capturedRequest
	openAIUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		openAIRequest = captureImageHelperRequest(t, r)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":{"message":"openai rejected retry","type":"invalid_request_error"}}`)
	}))
	defer openAIUpstream.Close()

	rawBody := []byte(`{"model":"gpt-image-2","prompt":"draw a retry-safe tree","response_format":"b64_json"}`)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(string(rawBody)))
	c.Request.Header.Set("Content-Type", "application/json")
	var distributorProbe map[string]any
	if err := common.UnmarshalBodyReusable(c, &distributorProbe); err != nil {
		t.Fatalf("prime reusable request body: %v", err)
	}

	imageRequest := &dto.ImageRequest{
		Model:  "gpt-image-2",
		Prompt: "draw a retry-safe tree",
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeImagesGenerations,
		RelayFormat:     types.RelayFormatOpenAIImage,
		OriginModelName: "gpt-image-2",
		RequestURLPath:  "/v1/images/generations",
		Request:         imageRequest,
	}
	info.InitRequestConversionChain()
	setImageHelperChannel(c, constant.ChannelTypeCodex, codexUpstream.URL,
		`{"access_token":"access-token","account_id":"account-id"}`,
		map[string]any{"model": "override-main-model"})

	codexErr := ImageHelper(c, info)
	if codexErr == nil || codexErr.StatusCode != http.StatusTooManyRequests ||
		codexErr.ToOpenAIError().Message != "codex retry later" {
		t.Fatalf("Codex ImageHelper() error = %#v", codexErr)
	}
	if info.IsStream {
		t.Error("Codex SSE error left RelayInfo.IsStream enabled for the next retry")
	}
	if codexRequest.path != "/backend-api/codex/responses" {
		t.Errorf("Codex upstream path = %q", codexRequest.path)
	}
	if codexRequest.accept != "text/event-stream" || codexRequest.contentType != "application/json" {
		t.Errorf("Codex headers Accept=%q Content-Type=%q", codexRequest.accept, codexRequest.contentType)
	}
	if got := gjson.GetBytes(codexRequest.body, "model").String(); got != "override-main-model" {
		t.Errorf("param-overridden model = %q, want override-main-model", got)
	}
	if codexRequest.contentLength != int64(len(codexRequest.body)) {
		t.Errorf("Codex Content-Length = %d, body length = %d", codexRequest.contentLength, len(codexRequest.body))
	}
	if info.UpstreamRequestBodySize != int64(len(codexRequest.body)) {
		t.Errorf("Codex accounting size = %d, want %d", info.UpstreamRequestBodySize, len(codexRequest.body))
	}
	if got := info.GetFinalRequestRelayFormat(); got != types.RelayFormatOpenAIResponses {
		t.Errorf("Codex final request format = %q, want %q", got, types.RelayFormatOpenAIResponses)
	}
	if int64(len(codexRequest.body)) == int64(len(rawBody)) {
		t.Fatal("test fixture requires converted and original bodies to have different sizes")
	}

	setImageHelperChannel(c, constant.ChannelTypeOpenAI, openAIUpstream.URL, "openai-key", nil)
	openAIErr := ImageHelper(c, info)
	if openAIErr == nil || openAIErr.StatusCode != http.StatusBadRequest ||
		openAIErr.ToOpenAIError().Message != "openai rejected retry" {
		t.Fatalf("OpenAI retry ImageHelper() error = %#v", openAIErr)
	}
	if info.IsStream {
		t.Error("OpenAI retry inherited streaming state from Codex response")
	}
	if openAIRequest.path != "/v1/images/generations" {
		t.Errorf("OpenAI retry path = %q", openAIRequest.path)
	}
	if openAIRequest.accept != "" {
		t.Errorf("OpenAI retry Accept = %q, want empty non-stream behavior", openAIRequest.accept)
	}
	if !json.Valid(openAIRequest.body) || string(openAIRequest.body) != string(rawBody) {
		t.Errorf("OpenAI pass-through body = %q, want original %q", openAIRequest.body, rawBody)
	}
	if openAIRequest.contentLength != int64(len(rawBody)) {
		t.Errorf("OpenAI retry Content-Length = %d, want %d", openAIRequest.contentLength, len(rawBody))
	}
	if info.UpstreamRequestBodySize != int64(len(rawBody)) {
		t.Errorf("OpenAI retry accounting size = %d, want %d", info.UpstreamRequestBodySize, len(rawBody))
	}
	if got := info.GetFinalRequestRelayFormat(); got != types.RelayFormatOpenAIImage {
		t.Errorf("OpenAI retry final request format = %q, want %q; chain=%v", got, types.RelayFormatOpenAIImage, info.RequestConversionChain)
	}
	wantChain := []types.RelayFormat{
		types.RelayFormatOpenAIImage,
		types.RelayFormatOpenAIResponses,
		types.RelayFormatOpenAIImage,
	}
	if got := info.RequestConversionChain; len(got) != len(wantChain) ||
		got[0] != wantChain[0] || got[1] != wantChain[1] || got[2] != wantChain[2] {
		t.Errorf("request conversion chain = %v, want %v", got, wantChain)
	}
}

func TestImageHelperRestoresCodexStreamStateAfterSuccessfulResponse(t *testing.T) {
	service.InitHttpClient()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = captureImageHelperRequest(t, r)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, strings.Join([]string{
			`data: {"type":"response.completed","response":{"output":[{"type":"image_generation_call","result":"c3VjY2Vzcw==","output_format":"png"}],"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`,
			"",
			"data: [DONE]",
			"",
		}, "\n"))
	}))
	defer upstream.Close()

	originalBatchUpdateEnabled := common.BatchUpdateEnabled
	originalLogConsumeEnabled := common.LogConsumeEnabled
	originalDataExportEnabled := common.DataExportEnabled
	common.BatchUpdateEnabled = true
	common.LogConsumeEnabled = false
	common.DataExportEnabled = false
	defer func() {
		common.BatchUpdateEnabled = originalBatchUpdateEnabled
		common.LogConsumeEnabled = originalLogConsumeEnabled
		common.DataExportEnabled = originalDataExportEnabled
	}()

	rawBody := `{"model":"gpt-image-2","prompt":"draw success"}`
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/generations", strings.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")
	var distributorProbe map[string]any
	if err := common.UnmarshalBodyReusable(c, &distributorProbe); err != nil {
		t.Fatalf("prime reusable request body: %v", err)
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeImagesGenerations,
		RelayFormat:     types.RelayFormatOpenAIImage,
		OriginModelName: "gpt-image-2",
		RequestURLPath:  "/v1/images/generations",
		Request: &dto.ImageRequest{
			Model:  "gpt-image-2",
			Prompt: "draw success",
		},
	}
	info.InitRequestConversionChain()
	setImageHelperChannel(c, constant.ChannelTypeCodex, upstream.URL,
		`{"access_token":"access-token","account_id":"account-id"}`, nil)

	if apiErr := ImageHelper(c, info); apiErr != nil {
		t.Fatalf("ImageHelper() error = %v", apiErr)
	}
	if info.IsStream {
		t.Fatal("successful Codex response left RelayInfo.IsStream enabled")
	}
	var response dto.ImageResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode downstream image response: %v", err)
	}
	if len(response.Data) != 1 || response.Data[0].B64Json != "c3VjY2Vzcw==" {
		t.Fatalf("downstream response = %#v", response)
	}
}

func TestImageHelperRejectsInvalidCodexImageRequestsWithoutUpstream(t *testing.T) {
	service.InitHttpClient()
	var upstreamCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		upstreamCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer upstream.Close()

	tests := []struct {
		name    string
		mode    int
		request *dto.ImageRequest
	}{
		{
			name: "edit missing image",
			mode: relayconstant.RelayModeImagesEdits,
			request: &dto.ImageRequest{
				Model:  codex.CodexImageModel,
				Prompt: "edit",
			},
		},
		{
			name: "edit malformed image JSON",
			mode: relayconstant.RelayModeImagesEdits,
			request: &dto.ImageRequest{
				Model:  codex.CodexImageModel,
				Prompt: "edit",
				Image:  json.RawMessage(`123`),
			},
		},
		{
			name: "generation unsupported response format",
			mode: relayconstant.RelayModeImagesGenerations,
			request: &dto.ImageRequest{
				Model:          codex.CodexImageModel,
				Prompt:         "draw",
				ResponseFormat: "data_url",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			c, info := newInvalidCodexImageHelperContext(t, test.mode, test.request, upstream.URL, "application/json", []byte(`{}`))
			apiErr := ImageHelper(c, info)
			if apiErr == nil || apiErr.StatusCode != http.StatusBadRequest {
				t.Fatalf("ImageHelper() error = %#v, want HTTP 400", apiErr)
			}
			if !types.IsSkipRetryError(apiErr) {
				t.Fatalf("ImageHelper() error = %#v, want skip retry", apiErr)
			}
		})
	}

	t.Run("edit rejects non-image upload", func(t *testing.T) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("model", codex.CodexImageModel)
		_ = writer.WriteField("prompt", "edit")
		part, err := writer.CreateFormFile("image", "not-image.txt")
		if err != nil {
			t.Fatalf("CreateFormFile() error = %v", err)
		}
		_, _ = part.Write([]byte("plain text"))
		if err := writer.Close(); err != nil {
			t.Fatalf("close multipart writer: %v", err)
		}
		request := &dto.ImageRequest{Model: codex.CodexImageModel, Prompt: "edit"}
		c, info := newInvalidCodexImageHelperContext(
			t,
			relayconstant.RelayModeImagesEdits,
			request,
			upstream.URL,
			writer.FormDataContentType(),
			body.Bytes(),
		)
		apiErr := ImageHelper(c, info)
		if apiErr == nil || apiErr.StatusCode != http.StatusBadRequest || !types.IsSkipRetryError(apiErr) {
			t.Fatalf("ImageHelper() error = %#v, want non-retryable HTTP 400", apiErr)
		}
	})

	t.Run("edit rejects aggregate upload over project limit", func(t *testing.T) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		_ = writer.WriteField("model", codex.CodexImageModel)
		_ = writer.WriteField("prompt", "edit")
		image := append(
			[]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'},
			bytes.Repeat([]byte{0}, 600<<10)...,
		)
		for _, name := range []string{"first.png", "second.png"} {
			part, err := writer.CreateFormFile("image[]", name)
			if err != nil {
				t.Fatalf("CreateFormFile(%q) error = %v", name, err)
			}
			if _, err := part.Write(image); err != nil {
				t.Fatalf("write %q: %v", name, err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatalf("close multipart writer: %v", err)
		}
		request := &dto.ImageRequest{Model: codex.CodexImageModel, Prompt: "edit"}
		c, info := newInvalidCodexImageHelperContext(
			t,
			relayconstant.RelayModeImagesEdits,
			request,
			upstream.URL,
			writer.FormDataContentType(),
			body.Bytes(),
		)
		form, err := common.ParseMultipartFormReusable(c)
		if err != nil {
			t.Fatalf("ParseMultipartFormReusable() error = %v", err)
		}
		defer form.RemoveAll()
		c.Request.MultipartForm = form

		previousMaxRequestBodyMB := constant.MaxRequestBodyMB
		constant.MaxRequestBodyMB = 1
		defer func() {
			constant.MaxRequestBodyMB = previousMaxRequestBodyMB
		}()

		apiErr := ImageHelper(c, info)
		if apiErr == nil || apiErr.StatusCode != http.StatusRequestEntityTooLarge ||
			!types.IsSkipRetryError(apiErr) {
			t.Fatalf("ImageHelper() error = %#v, want non-retryable HTTP 413", apiErr)
		}
	})

	if got := upstreamCalls.Load(); got != 0 {
		t.Fatalf("upstream calls = %d, want 0", got)
	}
}

func TestImageConversionErrorKeepsInternalFailuresRetryable(t *testing.T) {
	apiErr := imageConversionError(context.DeadlineExceeded)
	if apiErr == nil || apiErr.StatusCode == http.StatusBadRequest ||
		apiErr.StatusCode == http.StatusRequestEntityTooLarge || types.IsSkipRetryError(apiErr) {
		t.Fatalf("imageConversionError() = %#v, want retryable internal conversion error", apiErr)
	}
}

func TestImageConversionErrorMapsUploadLimitsToNonRetryable413(t *testing.T) {
	apiErr := imageConversionError(&codex.ImageRequestClientError{
		StatusCode: http.StatusRequestEntityTooLarge,
		Err:        context.DeadlineExceeded,
	})
	if apiErr == nil || apiErr.StatusCode != http.StatusRequestEntityTooLarge ||
		!types.IsSkipRetryError(apiErr) ||
		apiErr.GetErrorCode() != types.ErrorCodeReadRequestBodyFailed {
		t.Fatalf("imageConversionError() = %#v, want non-retryable request-too-large error", apiErr)
	}
}

func newInvalidCodexImageHelperContext(
	t *testing.T,
	mode int,
	request *dto.ImageRequest,
	upstreamURL string,
	contentType string,
	body []byte,
) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	path := "/v1/images/generations"
	if mode == relayconstant.RelayModeImagesEdits {
		path = "/v1/images/edits"
	}
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	c.Request.Header.Set("Content-Type", contentType)
	if _, err := common.GetBodyStorage(c); err != nil {
		t.Fatalf("prime body storage: %v", err)
	}
	info := &relaycommon.RelayInfo{
		RelayMode:       mode,
		RelayFormat:     types.RelayFormatOpenAIImage,
		OriginModelName: codex.CodexImageModel,
		RequestURLPath:  path,
		Request:         request,
	}
	info.InitRequestConversionChain()
	setImageHelperChannel(
		c,
		constant.ChannelTypeCodex,
		upstreamURL,
		`{"access_token":"access-token","account_id":"account-id"}`,
		nil,
	)
	return c, info
}

func captureImageHelperRequest(t *testing.T, r *http.Request) struct {
	path          string
	accept        string
	contentType   string
	contentLength int64
	body          []byte
} {
	t.Helper()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Errorf("read upstream request: %v", err)
	}
	return struct {
		path          string
		accept        string
		contentType   string
		contentLength int64
		body          []byte
	}{
		path:          r.URL.Path,
		accept:        r.Header.Get("Accept"),
		contentType:   r.Header.Get("Content-Type"),
		contentLength: r.ContentLength,
		body:          body,
	}
}

func setImageHelperChannel(c *gin.Context, channelType int, baseURL, key string, paramOverride map[string]any) {
	common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, baseURL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-image-2")
	common.SetContextKey(c, constant.ContextKeyChannelParamOverride, paramOverride)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{
		PassThroughBodyEnabled: true,
	})
}

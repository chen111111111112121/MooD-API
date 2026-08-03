package relay

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/channel/codex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

func TestShouldConvertOpenAIResponsesRequestForcesCodexImageShortcutThroughPassThrough(t *testing.T) {
	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeResponses,
		ChannelMeta: &relaycommon.ChannelMeta{
			ApiType: constant.APITypeCodex,
		},
	}
	if !shouldConvertOpenAIResponsesRequest(info, dto.OpenAIResponsesRequest{Model: codex.CodexImageModel}, true, true) {
		t.Fatal("gpt-image-2 shortcut should bypass pass-through")
	}
	if !shouldConvertOpenAIResponsesRequest(info, dto.OpenAIResponsesRequest{Model: "gpt-4.1", Tools: []byte(`[{"type":"image_generation"}]`)}, true, false) {
		t.Fatal("image_generation tool shortcut should bypass pass-through")
	}
	info.ApiType = constant.APITypeOpenAI
	if shouldConvertOpenAIResponsesRequest(info, dto.OpenAIResponsesRequest{Model: codex.CodexImageModel}, true, true) {
		t.Fatal("non-Codex pass-through request should not be converted")
	}
}

func TestResponsesHelperForcesCodexImageShortcutConversionThroughPassThrough(t *testing.T) {
	service.InitHttpClient()
	var capturedBody []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		capturedBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"type\":\"response.completed\",\"response\":{\"status\":\"completed\",\"output\":[],\"usage\":{\"input_tokens\":0,\"output_tokens\":0,\"total_tokens\":0}}}\n\ndata: [DONE]\n\n")
	}))
	defer upstream.Close()

	originalPassThrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	model_setting.GetGlobalSettings().PassThroughRequestEnabled = true
	defer func() { model_setting.GetGlobalSettings().PassThroughRequestEnabled = originalPassThrough }()

	c, info := newResponsesHelperTestContext(t, `{"model":"gpt-image-2","input":"draw a fox"}`, codex.CodexImageModel)
	setResponsesHelperChannel(c, constant.ChannelTypeCodex, upstream.URL, `{"access_token":"token","account_id":"account"}`, true)

	if apiErr := ResponsesHelper(c, info); apiErr != nil {
		t.Fatalf("ResponsesHelper() error = %#v", apiErr)
	}
	if got := gjson.GetBytes(capturedBody, "model").String(); got == "" || got == codex.CodexImageModel {
		t.Errorf("converted model = %q, want Codex backend model instead of shortcut model", got)
	}
	if got := gjson.GetBytes(capturedBody, "tools.0.type").String(); got != "image_generation" {
		t.Errorf("converted tool type = %q, want image_generation", got)
	}
	if got := gjson.GetBytes(capturedBody, "stream").Bool(); !got {
		t.Error("converted request stream = false, want true")
	}
}

func TestResponsesHelperMapsCodexShortcutInputErrorsToNonRetryable400(t *testing.T) {
	originalPassThrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	model_setting.GetGlobalSettings().PassThroughRequestEnabled = true
	defer func() { model_setting.GetGlobalSettings().PassThroughRequestEnabled = originalPassThrough }()

	c, info := newResponsesHelperTestContext(t, `{"model":"gpt-image-2"}`, codex.CodexImageModel)
	setResponsesHelperChannel(c, constant.ChannelTypeCodex, "http://127.0.0.1:1", `{"access_token":"token","account_id":"account"}`, true)

	apiErr := ResponsesHelper(c, info)
	if apiErr == nil {
		t.Fatal("ResponsesHelper() returned nil error")
	}
	if apiErr.StatusCode != http.StatusBadRequest {
		t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusBadRequest)
	}
	if !types.IsSkipRetryError(apiErr) {
		t.Error("Codex shortcut validation error should skip retry")
	}
	if !strings.Contains(apiErr.Error(), "requires a text input") {
		t.Errorf("error = %q, want missing text input detail", apiErr.Error())
	}
}

func TestResponsesHelperUsesCodexErrorHandlerForShortcutSSEFailure(t *testing.T) {
	service.InitHttpClient()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Accept = %q, want text/event-stream", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = io.WriteString(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"image shortcut denied\",\"type\":\"image_generation_error\",\"code\":\"image_denied\"}}}\n\n")
	}))
	defer upstream.Close()

	originalPassThrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	model_setting.GetGlobalSettings().PassThroughRequestEnabled = true
	defer func() { model_setting.GetGlobalSettings().PassThroughRequestEnabled = originalPassThrough }()

	c, info := newResponsesHelperTestContext(t, `{"model":"gpt-image-2","input":"draw denied"}`, codex.CodexImageModel)
	setResponsesHelperChannel(c, constant.ChannelTypeCodex, upstream.URL, `{"access_token":"token","account_id":"account"}`, true)

	apiErr := ResponsesHelper(c, info)
	if apiErr == nil {
		t.Fatal("ResponsesHelper() returned nil error")
	}
	if apiErr.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("StatusCode = %d, want %d", apiErr.StatusCode, http.StatusUnprocessableEntity)
	}
	openAIError := apiErr.ToOpenAIError()
	if openAIError.Message != "image shortcut denied" || openAIError.Type != "image_generation_error" {
		t.Errorf("Codex SSE error = %#v, want preserved Codex message/type", openAIError)
	}
	if got := c.Writer.Header().Get("Content-Type"); got == "text/event-stream" {
		t.Errorf("failed shortcut leaked downstream SSE Content-Type %q", got)
	}
	c.JSON(apiErr.StatusCode, openAIError)
	if got := c.Writer.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("shortcut error Content-Type = %q, want application/json", got)
	}
}

func TestResponsesHelperRestoresCodexShortcutStateBeforePassThroughRetry(t *testing.T) {
	service.InitHttpClient()
	codexUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "text/event-stream" {
			t.Errorf("Codex Accept = %q, want text/event-stream", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Codex Content-Type = %q, want application/json", got)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = io.WriteString(w, "data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"retry Codex failure\"}}}\n\n")
	}))
	defer codexUpstream.Close()

	var retryBody []byte
	var retryContentLength int64
	var retryContentType string
	openAIUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var err error
		retryBody, err = io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read retry body: %v", err)
		}
		retryContentLength = r.ContentLength
		retryContentType = r.Header.Get("Content-Type")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"resp_retry","status":"completed","output":[],"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0}}`)
	}))
	defer openAIUpstream.Close()

	originalPassThrough := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	model_setting.GetGlobalSettings().PassThroughRequestEnabled = true
	defer func() { model_setting.GetGlobalSettings().PassThroughRequestEnabled = originalPassThrough }()

	c, info := newResponsesHelperTestContext(t, `{"model":"gpt-image-2","input":"draw retry"}`, codex.CodexImageModel)
	setResponsesHelperChannel(c, constant.ChannelTypeCodex, codexUpstream.URL, `{"access_token":"token","account_id":"account"}`, true)
	if apiErr := ResponsesHelper(c, info); apiErr == nil {
		t.Fatal("failed Codex shortcut returned nil error")
	}
	if info.IsStream {
		t.Fatal("failed Codex shortcut leaked IsStream into retry state")
	}
	if got := c.Writer.Header().Get("Content-Type"); got == "text/event-stream" {
		t.Errorf("failed Codex shortcut leaked downstream SSE Content-Type %q", got)
	}

	rawRetryBody := `{"model":"gpt-4.1","input":"retry normally"}`
	info.OriginModelName = "gpt-4.1"
	info.Request = &dto.OpenAIResponsesRequest{Model: "gpt-4.1", Input: []byte(`"retry normally"`)}
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(rawRetryBody))
	c.Request.Header.Set("Content-Type", "application/json")
	setResponsesHelperChannel(c, constant.ChannelTypeOpenAI, openAIUpstream.URL, "openai-key", true)
	common.SetContextKey(c, constant.ContextKeyOriginalModel, "gpt-4.1")
	if apiErr := ResponsesHelper(c, info); apiErr != nil {
		t.Fatalf("non-Codex retry error = %#v", apiErr)
	}
	if info.IsStream {
		t.Error("non-Codex retry inherited Codex streaming state")
	}
	if retryContentType != "application/json" {
		t.Errorf("retry upstream Content-Type = %q, want application/json", retryContentType)
	}
	if string(retryBody) != rawRetryBody {
		t.Errorf("retry body = %q, want original %q", retryBody, rawRetryBody)
	}
	if retryContentLength != int64(len(rawRetryBody)) {
		t.Errorf("retry Content-Length = %d, want %d", retryContentLength, len(rawRetryBody))
	}
	if info.UpstreamRequestBodySize != int64(len(rawRetryBody)) {
		t.Errorf("retry UpstreamRequestBodySize = %d, want %d", info.UpstreamRequestBodySize, len(rawRetryBody))
	}
	if got := c.Writer.Header().Get("Content-Type"); !strings.HasPrefix(got, "application/json") {
		t.Errorf("nonstream retry Content-Type = %q, want application/json", got)
	}
}

func newResponsesHelperTestContext(t *testing.T, rawBody, model string) (*gin.Context, *relaycommon.RelayInfo) {
	t.Helper()
	oldStreamingTimeout := constant.StreamingTimeout
	oldBatchUpdateEnabled := common.BatchUpdateEnabled
	oldLogConsumeEnabled := common.LogConsumeEnabled
	oldDataExportEnabled := common.DataExportEnabled
	constant.StreamingTimeout = 30
	common.BatchUpdateEnabled = true
	common.LogConsumeEnabled = false
	common.DataExportEnabled = false
	t.Cleanup(func() {
		constant.StreamingTimeout = oldStreamingTimeout
		common.BatchUpdateEnabled = oldBatchUpdateEnabled
		common.LogConsumeEnabled = oldLogConsumeEnabled
		common.DataExportEnabled = oldDataExportEnabled
	})
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(rawBody))
	c.Request.Header.Set("Content-Type", "application/json")
	common.SetContextKey(c, constant.ContextKeyOriginalModel, model)
	return c, &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeResponses,
		RelayFormat:     types.RelayFormatOpenAIResponses,
		RequestURLPath:  "/v1/responses",
		OriginModelName: model,
		Request: &dto.OpenAIResponsesRequest{
			Model: model,
			Input: json.RawMessage(gjson.Get(rawBody, "input").Raw),
		},
		DisablePing: true,
	}
}

func setResponsesHelperChannel(c *gin.Context, channelType int, baseURL, key string, passThrough bool) {
	common.SetContextKey(c, constant.ContextKeyChannelType, channelType)
	common.SetContextKey(c, constant.ContextKeyChannelBaseUrl, baseURL)
	common.SetContextKey(c, constant.ContextKeyChannelKey, key)
	common.SetContextKey(c, constant.ContextKeyChannelSetting, dto.ChannelSettings{PassThroughBodyEnabled: passThrough})
}

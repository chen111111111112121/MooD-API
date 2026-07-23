package relay

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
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

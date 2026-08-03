package codex

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
)

const codexErrorBodyLimit = 2048

func CodexErrorHandler(resp *http.Response) *types.NewAPIError {
	if resp == nil {
		return types.WithOpenAIError(types.OpenAIError{
			Message: "Codex upstream returned no HTTP response",
			Type:    "upstream_error",
			Code:    "http_error",
		}, http.StatusBadGateway)
	}
	statusCode := resp.StatusCode
	if statusCode == 0 {
		statusCode = http.StatusBadGateway
	}
	if resp.Body == nil {
		return types.WithOpenAIError(emptyCodexHTTPError(statusCode), statusCode)
	}
	defer service.CloseResponseBodyGracefully(resp)

	preview, _, err := readCodexErrorPreview(resp.Body)
	if err != nil {
		return types.WithOpenAIError(types.OpenAIError{
			Message: fmt.Sprintf("read Codex upstream error body: %v", err),
			Type:    "upstream_error",
			Code:    codexHTTPErrorCode(statusCode),
		}, statusCode)
	}
	if len(bytes.TrimSpace(preview)) == 0 {
		return types.WithOpenAIError(emptyCodexHTTPError(statusCode), statusCode)
	}

	if parsed, ok := parseCodexErrorBody(preview, resp.Header.Get("Content-Type")); ok {
		if parsed.Type == "" {
			parsed.Type = "upstream_error"
		}
		if parsed.Code == nil || parsed.Code == "" {
			parsed.Code = codexHTTPErrorCode(statusCode)
		}
		return types.WithOpenAIError(parsed, statusCode)
	}

	message := strings.TrimSpace(string(preview))
	if message == "" {
		return types.WithOpenAIError(emptyCodexHTTPError(statusCode), statusCode)
	}
	return types.WithOpenAIError(types.OpenAIError{
		Message: message,
		Type:    "upstream_error",
		Code:    codexHTTPErrorCode(statusCode),
	}, statusCode)
}

func readCodexErrorPreview(reader io.Reader) ([]byte, bool, error) {
	body, err := io.ReadAll(io.LimitReader(reader, codexErrorBodyLimit+1))
	if err != nil {
		return nil, false, err
	}
	if len(body) > codexErrorBodyLimit {
		return body[:codexErrorBodyLimit], true, nil
	}
	return body, false, nil
}

func parseCodexErrorBody(body []byte, contentType string) (types.OpenAIError, bool) {
	if isEventStream(contentType) || bytes.Contains(body, []byte("data:")) {
		for _, data := range codexSSEDataFrames(body) {
			if len(data) == 0 || bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
				continue
			}
			if parsed, ok := parseCodexJSONError(data); ok {
				return parsed, true
			}
		}
	}
	return parseCodexJSONError(bytes.TrimSpace(body))
}

func codexSSEDataFrames(body []byte) [][]byte {
	var (
		frames    [][]byte
		dataLines [][]byte
	)
	flush := func() {
		if len(dataLines) == 0 {
			return
		}
		frames = append(frames, bytes.Join(dataLines, []byte{'\n'}))
		dataLines = nil
	}
	for _, rawLine := range bytes.Split(body, []byte{'\n'}) {
		line := bytes.TrimSuffix(rawLine, []byte{'\r'})
		if len(line) == 0 {
			flush()
			continue
		}
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimPrefix(line, []byte("data:"))
		if len(data) > 0 && data[0] == ' ' {
			data = data[1:]
		}
		dataLines = append(dataLines, append([]byte(nil), data...))
	}
	flush()
	return frames
}

func parseCodexJSONError(data []byte) (types.OpenAIError, bool) {
	if len(data) == 0 || !json.Valid(data) {
		return types.OpenAIError{}, false
	}
	var value any
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		return types.OpenAIError{}, false
	}
	return extractCodexJSONError(value, 0)
}

func extractCodexJSONError(value any, depth int) (types.OpenAIError, bool) {
	if depth > 8 {
		return types.OpenAIError{}, false
	}
	switch typed := value.(type) {
	case map[string]any:
		if nested, exists := typed["error"]; exists {
			if text, ok := nested.(string); ok && strings.TrimSpace(text) != "" {
				return types.OpenAIError{
					Message: strings.TrimSpace(text),
					Type:    stringField(typed, "type"),
					Code:    typed["code"],
				}, true
			}
			if parsed, ok := extractCodexJSONError(nested, depth+1); ok {
				return inheritCodexErrorFields(parsed, typed), true
			}
		}
		if response, exists := typed["response"]; exists {
			if isCodexJSONContainer(response) {
				if parsed, ok := extractCodexJSONError(response, depth+1); ok {
					return inheritCodexErrorFields(parsed, typed), true
				}
			}
		}
		for _, field := range []string{
			"message",
			"error_description",
			"detail",
			"description",
			"reason",
			"msg",
			"error_msg",
			"err",
		} {
			if message := stringField(typed, field); message != "" {
				return types.OpenAIError{
					Message: message,
					Type:    stringField(typed, "type"),
					Code:    typed["code"],
				}, true
			}
		}
		keys := make([]string, 0, len(typed))
		for key, nested := range typed {
			if key == "error" || key == "response" || !isCodexJSONContainer(nested) {
				continue
			}
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			if parsed, ok := extractCodexJSONError(typed[key], depth+1); ok {
				return inheritCodexErrorFields(parsed, typed), true
			}
		}
	case []any:
		for _, nested := range typed {
			if !isCodexJSONContainer(nested) {
				continue
			}
			if parsed, ok := extractCodexJSONError(nested, depth+1); ok {
				return parsed, true
			}
		}
	}
	return types.OpenAIError{}, false
}

func isCodexJSONContainer(value any) bool {
	switch value.(type) {
	case map[string]any, []any:
		return true
	default:
		return false
	}
}

func inheritCodexErrorFields(parsed types.OpenAIError, parent map[string]any) types.OpenAIError {
	if parsed.Type == "" {
		parsed.Type = stringField(parent, "type")
	}
	if parsed.Code == nil || parsed.Code == "" {
		parsed.Code = parent["code"]
	}
	return parsed
}

func stringField(object map[string]any, field string) string {
	value, ok := object[field].(string)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}

func emptyCodexHTTPError(statusCode int) types.OpenAIError {
	return types.OpenAIError{
		Message: fmt.Sprintf(
			"upstream returned HTTP %d %s with an empty response body",
			statusCode,
			http.StatusText(statusCode),
		),
		Type: "upstream_error",
		Code: codexHTTPErrorCode(statusCode),
	}
}

func codexHTTPErrorCode(statusCode int) string {
	return fmt.Sprintf("http_%d", statusCode)
}

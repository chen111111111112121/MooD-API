package codex

import (
	"errors"
	"fmt"
	"net/http"
)

// ImageRequestClientError marks a request conversion failure caused by client
// input. Only explicitly classified errors use this type so internal converter
// failures remain retryable upstream errors.
type ImageRequestClientError struct {
	StatusCode int
	Err        error
}

func (e *ImageRequestClientError) Error() string {
	if e == nil || e.Err == nil {
		return "invalid image request"
	}
	return e.Err.Error()
}

func (e *ImageRequestClientError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Err
}

func AsImageRequestClientError(err error) (*ImageRequestClientError, bool) {
	var clientErr *ImageRequestClientError
	if !errors.As(err, &clientErr) {
		return nil, false
	}
	return clientErr, true
}

func imageRequestClientErrorf(format string, args ...any) error {
	return &ImageRequestClientError{
		StatusCode: http.StatusBadRequest,
		Err:        fmt.Errorf(format, args...),
	}
}

func imageRequestTooLargeErrorf(format string, args ...any) error {
	return &ImageRequestClientError{
		StatusCode: http.StatusRequestEntityTooLarge,
		Err:        fmt.Errorf(format, args...),
	}
}

package v3

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// RawJSONRequest sends JSON without using the generated request or response types.
// path starts with a single slash and is relative to the configured API endpoint,
// including any query string. Requests use the client's signing, interceptors and
// HTTP client. The caller is responsible for matching the API schema.
// Requests do not fall back to anonymous access.
// An empty body sends no request body. An empty response returns nil.
func (c Client) RawJSONRequest(ctx context.Context, method, path string, body json.RawMessage) (json.RawMessage, error) {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return nil, errors.New("RawJSONRequest: path must start with a single slash")
	}
	if len(body) > 0 && !json.Valid(body) {
		return nil, errors.New("RawJSONRequest: invalid JSON request body")
	}
	request, err := http.NewRequestWithContext(ctx, method, c.serverEndpoint+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("RawJSONRequest: new request: %w", err)
	}
	request.Header.Set("User-Agent", c.getUserAgent())
	if len(body) > 0 {
		request.Header.Set("Content-Type", "application/json")
	}
	if err := c.executeRequestInterceptors(ctx, request); err != nil {
		return nil, fmt.Errorf("RawJSONRequest: execute request editors: %w", err)
	}
	if err := c.signRequest(request); err != nil {
		return nil, fmt.Errorf("RawJSONRequest: sign request: %w", err)
	}
	response, err := c.do(request)
	if err != nil {
		return nil, fmt.Errorf("RawJSONRequest: http client do: %w", err)
	}
	if err := handleHTTPErrorResp(response); err != nil {
		return nil, fmt.Errorf("RawJSONRequest: http response: %w", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, fmt.Errorf("RawJSONRequest: read response body: %w", err)
	}
	if len(data) == 0 {
		return nil, nil
	}
	if !json.Valid(data) {
		return nil, errors.New("RawJSONRequest: invalid JSON response")
	}
	return data, nil
}

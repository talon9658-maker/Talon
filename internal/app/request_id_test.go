package app

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

func TestAPIErrorIncludesRequestID(t *testing.T) {
	writer := httptest.NewRecorder()
	writer.Header().Set("X-Request-ID", "test-request")
	apiError(writer, 400, "invalid_request", "request is invalid")

	var response struct {
		Code      string `json:"code"`
		RequestID string `json:"request_id"`
	}
	if err := json.Unmarshal(writer.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if writer.Code != 400 || response.Code != "invalid_request" || response.RequestID != "test-request" {
		t.Fatalf("unexpected error response: status=%d body=%+v", writer.Code, response)
	}
}

func TestNewRequestIDIsUnique(t *testing.T) {
	first, second := newRequestID(), newRequestID()
	if first == "" || first == "unavailable" || first == second {
		t.Fatalf("request IDs must be available and unique: %q %q", first, second)
	}
}

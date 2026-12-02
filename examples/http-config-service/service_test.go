package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/dhawalhost/orphyl/engine"
)

func loadTestService(t *testing.T) *Service {
	t.Helper()
	svc, err := NewServiceFromPack("../../packs/service_policy")
	if err != nil {
		t.Fatalf("NewServiceFromPack: %v", err)
	}
	return svc
}

func TestGetEndpointBaseAndEnterpriseTenant(t *testing.T) {
	svc := loadTestService(t)
	h := svc.Handler()

	t.Run("base endpoint resolves with base provenance", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/endpoints/billing_api", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Endpoint    string `json:"endpoint"`
			URL         string `json:"url"`
			RetryPolicy struct {
				Ref         string `json:"ref"`
				MaxAttempts int    `json:"maxAttempts"`
				BackoffMS   int    `json:"backoffMs"`
				Strategy    string `json:"strategy"`
			} `json:"retryPolicy"`
			Dependencies []string                     `json:"dependencies"`
			Provenance   map[string]engine.Provenance `json:"provenance"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Endpoint != "service_endpoint/billing_api@1.0.0" || body.URL != "https://billing.internal/v1" {
			t.Fatalf("unexpected endpoint body: %+v", body)
		}
		if body.RetryPolicy.MaxAttempts != 3 || body.RetryPolicy.BackoffMS != 200 || body.RetryPolicy.Strategy != "fixed" {
			t.Fatalf("unexpected base retry policy: %+v", body.RetryPolicy)
		}
		if body.Provenance["/spec/max_attempts"].Source != engine.ProvenanceSourceBase ||
			body.Provenance["/spec/strategy"].Source != engine.ProvenanceSourceBase ||
			body.Provenance["/spec/backoff_ms"].Source != engine.ProvenanceSourceBase {
			t.Fatalf("expected all base provenance, got %+v", body.Provenance)
		}
	})

	t.Run("enterprise tenant resolves transitive overlay with mixed provenance", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/endpoints/billing_api", nil)
		req.Header.Set("X-Tenant", "enterprise")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Tenant      string `json:"tenant"`
			RetryPolicy struct {
				MaxAttempts int    `json:"maxAttempts"`
				BackoffMS   int    `json:"backoffMs"`
				Strategy    string `json:"strategy"`
			} `json:"retryPolicy"`
			Provenance map[string]engine.Provenance `json:"provenance"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Tenant != "enterprise" || body.RetryPolicy.MaxAttempts != 5 || body.RetryPolicy.BackoffMS != 200 || body.RetryPolicy.Strategy != "exponential" {
			t.Fatalf("unexpected enterprise retry policy: %+v", body)
		}
		if body.Provenance["/spec/max_attempts"].Source != engine.ProvenanceSourceOverlay ||
			body.Provenance["/spec/max_attempts"].Overlay != "enterprise-retry@1.0.0" ||
			body.Provenance["/spec/strategy"].Source != engine.ProvenanceSourceOverlay ||
			body.Provenance["/spec/backoff_ms"].Source != engine.ProvenanceSourceBase {
			t.Fatalf("unexpected mixed provenance: %+v", body.Provenance)
		}
	})

	t.Run("unknown endpoint returns 404 DEF_NOT_FOUND", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/endpoints/unknown", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
		}
		var errBody engine.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatal(err)
		}
		if errBody.Code != engine.CodeDefNotFound {
			t.Fatalf("expected %s, got %q", engine.CodeDefNotFound, errBody.Code)
		}
	})
}

func TestOverlayDryRunValidAndRejections(t *testing.T) {
	svc := loadTestService(t)
	h := svc.Handler()

	t.Run("valid overlay dry-run returns 200", func(t *testing.T) {
		payload := []byte(`{
		  "apiVersion": "config/v1",
		  "kind": "Overlay",
		  "metadata": { "id": "preview-staging", "version": "1.0.0" },
		  "spec": {
		    "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
		    "scope": { "tenant": "staging" },
		    "changes": { "max_attempts": 4 }
		  }
		}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/overlays/dry-run", bytes.NewReader(payload))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Status != "valid" {
			t.Fatalf("expected valid, got %q", body.Status)
		}
	})

	t.Run("prohibited path returns 400 OVERLAY_PATH_NOT_ALLOWED", func(t *testing.T) {
		payload := []byte(`{
		  "apiVersion": "config/v1",
		  "kind": "Overlay",
		  "metadata": { "id": "bad-path", "version": "1.0.0" },
		  "spec": {
		    "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
		    "scope": { "tenant": "enterprise" },
		    "changes": { "backoff_ms": 50 }
		  }
		}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/overlays/dry-run", bytes.NewReader(payload))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
		}
		var errBody engine.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatal(err)
		}
		if errBody.Code != engine.CodeOverlayPathNotAllowed {
			t.Fatalf("expected %s, got %q", engine.CodeOverlayPathNotAllowed, errBody.Code)
		}
	})

	t.Run("out of bounds value returns 400 OVERLAY_CONSTRAINT_VIOLATION and leaves base untouched", func(t *testing.T) {
		payload := []byte(`{
		  "apiVersion": "config/v1",
		  "kind": "Overlay",
		  "metadata": { "id": "bad-bounds", "version": "1.0.0" },
		  "spec": {
		    "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
		    "scope": { "tenant": "enterprise" },
		    "changes": { "max_attempts": 99 }
		  }
		}`)
		req := httptest.NewRequest(http.MethodPost, "/v1/overlays/dry-run", bytes.NewReader(payload))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
		}
		var errBody engine.Error
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatal(err)
		}
		if errBody.Code != engine.CodeOverlayConstraintViolation {
			t.Fatalf("expected %s, got %q", engine.CodeOverlayConstraintViolation, errBody.Code)
		}

		// Confirm base config remains unmutated
		checkReq := httptest.NewRequest(http.MethodGet, "/v1/endpoints/billing_api", nil)
		checkRec := httptest.NewRecorder()
		h.ServeHTTP(checkRec, checkReq)
		if checkRec.Code != http.StatusOK {
			t.Fatalf("expected 200 after rejected dry-run, got %d", checkRec.Code)
		}
		var body struct {
			RetryPolicy struct {
				MaxAttempts int `json:"maxAttempts"`
			} `json:"retryPolicy"`
		}
		if err := json.Unmarshal(checkRec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.RetryPolicy.MaxAttempts != 3 {
			t.Fatalf("expected base maxAttempts=3, got %d", body.RetryPolicy.MaxAttempts)
		}
	})
}

func TestConcurrentEndpointRequests(t *testing.T) {
	svc := loadTestService(t)
	h := svc.Handler()

	var wg sync.WaitGroup
	errs := make(chan error, 40)

	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/v1/endpoints/billing_api", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				errs <- &engine.Error{Code: "HTTP_STATUS", Message: rec.Body.String()}
			}
		}()
		go func() {
			defer wg.Done()
			req := httptest.NewRequest(http.MethodGet, "/v1/endpoints/billing_api", nil)
			req.Header.Set("X-Tenant", "enterprise")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				errs <- &engine.Error{Code: "HTTP_STATUS", Message: rec.Body.String()}
			}
		}()
	}

	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
}

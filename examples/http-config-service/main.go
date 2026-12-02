package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
)

func main() {
	packDir := flag.String("pack", "./packs/service_policy", "path to pack directory")
	addr := flag.String("addr", ":8080", "HTTP listen address")
	demo := flag.Bool("demo", false, "run an in-process HTTP walkthrough and exit")
	flag.Parse()

	svc, err := NewServiceFromPack(*packDir)
	if err != nil {
		log.Fatalf("initialize http config service: %v", err)
	}

	if *demo {
		if err := runDemo(svc); err != nil {
			log.Fatalf("demo failed: %v", err)
		}
		return
	}

	fmt.Printf("Orphyl HTTP Config Service listening on %s (pack=%s)\n", *addr, *packDir)
	fmt.Println("Endpoints:")
	fmt.Println("  GET  /healthz")
	fmt.Println("  GET  /v1/endpoints/{id}         (optional header: X-Tenant: enterprise)")
	fmt.Println("  POST /v1/overlays/dry-run")
	if err := http.ListenAndServe(*addr, svc.Handler()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runDemo(svc *Service) error {
	ts := httptest.NewServer(svc.Handler())
	defer ts.Close()

	client := ts.Client()

	// 1. Base endpoint config (no tenant overlay)
	if err := printRequest(client, http.MethodGet, ts.URL+"/v1/endpoints/billing_api", "", nil, "1. Base endpoint config (/v1/endpoints/billing_api)"); err != nil {
		return err
	}

	// 2. Enterprise tenant endpoint config (transitive retry_policy overlay + mixed provenance)
	if err := printRequest(client, http.MethodGet, ts.URL+"/v1/endpoints/billing_api", "enterprise", nil, "2. Enterprise tenant config (X-Tenant: enterprise)"); err != nil {
		return err
	}

	// 3. Dry-run rejecting prohibited path (/backoff_ms is not in retry_policy overrides)
	prohibitedOverlay := []byte(`{
	  "apiVersion": "config/v1",
	  "kind": "Overlay",
	  "metadata": { "id": "bad-path", "version": "1.0.0" },
	  "spec": {
	    "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
	    "scope": { "tenant": "enterprise" },
	    "changes": { "backoff_ms": 50 }
	  }
	}`)
	if err := printRequest(client, http.MethodPost, ts.URL+"/v1/overlays/dry-run", "", prohibitedOverlay, "3. Invalid overlay dry-run: prohibited path"); err != nil {
		return err
	}

	// 4. Dry-run rejecting out-of-bounds value (max_attempts: 99 exceeds max: 10)
	outOfBoundsOverlay := []byte(`{
	  "apiVersion": "config/v1",
	  "kind": "Overlay",
	  "metadata": { "id": "bad-bounds", "version": "1.0.0" },
	  "spec": {
	    "target": { "kind": "retry_policy", "id": "standard_retry", "version": "1.0.0" },
	    "scope": { "tenant": "enterprise" },
	    "changes": { "max_attempts": 99 }
	  }
	}`)
	if err := printRequest(client, http.MethodPost, ts.URL+"/v1/overlays/dry-run", "", outOfBoundsOverlay, "4. Invalid overlay dry-run: constraint violation"); err != nil {
		return err
	}

	return nil
}

func printRequest(client *http.Client, method, url, tenant string, body []byte, label string) error {
	var bodyReader io.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return err
	}
	if tenant != "" {
		req.Header.Set("X-Tenant", tenant)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}

	fmt.Printf("=== %s (HTTP %d) ===\n%s\n", label, resp.StatusCode, string(respBytes))
	return nil
}

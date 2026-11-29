package metadata

import (
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestParseMRC(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"plain", "12949267179951991607\n", "12949267179951991607"},
		{"json string", `{"content":"12949267179951991607"}`, "12949267179951991607"},
		{"json number", `{"mrc":12949267179951991607}`, "12949267179951991607"},
		{"text", "MRC: 12949267179951991607", "12949267179951991607"},
		{"status code", "403", ""},
		{"html", "<html><body>1234567890</body></html>", ""},
		{"empty", "", ""},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := parseMRC(test.body); got != test.want {
				t.Fatalf("parseMRC(%q) = %q, want %q", test.body, got, test.want)
			}
		})
	}
}

func TestFetchMRCUsesFirstUsableProvider(t *testing.T) {
	oldEndpoints := mrcEndpoints
	t.Cleanup(func() { mrcEndpoints = oldEndpoints })
	mrcEndpoints = []mrcEndpoint{
		{url: "https://first.invalid/manifest/"},
		{url: "https://second.invalid/manifest/"},
	}

	var calls atomic.Int64
	oldClient := mrcHTTPClient
	t.Cleanup(func() { mrcHTTPClient = oldClient })
	mrcHTTPClient = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		call := calls.Add(1)
		body := "403"
		if call == 2 {
			body = `{"content":"12949267179951991607"}`
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(body)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})}

	code, err := FetchMRC("7345874240764404166")
	if err != nil {
		t.Fatalf("FetchMRC failed: %v", err)
	}
	if code != "12949267179951991607" || calls.Load() != 2 {
		t.Fatalf("unexpected code %q after %d calls", code, calls.Load())
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

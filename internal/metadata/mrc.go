package metadata

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type mrcEndpoint struct {
	url    string
	header http.Header
}

var mrcHTTPClient = &http.Client{Timeout: 8 * time.Second}

var mrcEndpoints = []mrcEndpoint{
	{
		url: "https://gmrc.wudrm.com/manifest/",
	},
	{
		url: "https://manifest.steam.run/api/manifest/",
		header: http.Header{
			"User-Agent": []string{"Valve/Steam HTTP Client 1.0"},
			"Accept":     []string{"application/json, text/plain, */*"},
		},
	},
}

var mrcDigitsRe = regexp.MustCompile(`\d{8,20}`)

// FetchMRC resolves the manifest request code needed to download a depot manifest.
func FetchMRC(manifestID string) (string, error) {
	manifestID = strings.TrimSpace(manifestID)
	if !validMRC(manifestID) {
		return "", fmt.Errorf("invalid manifest ID %q", manifestID)
	}

	type mrcResult struct {
		index int
		code  string
		err   error
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resultsCh := make(chan mrcResult, len(mrcEndpoints))
	for index, endpoint := range mrcEndpoints {
		go func(index int, endpoint mrcEndpoint) {
			body, err := fetchMRCEndpoint(ctx, endpoint, manifestID)
			code := ""
			if err == nil {
				code = parseMRC(body)
				if code == manifestID {
					code = ""
				}
			}
			resultsCh <- mrcResult{index: index, code: code, err: err}
		}(index, endpoint)
	}

	results := make([]mrcResult, len(mrcEndpoints))
	for range mrcEndpoints {
		result := <-resultsCh
		results[result.index] = result
		if result.code != "" {
			cancel()
			return result.code, nil
		}
	}

	failures := make([]string, len(mrcEndpoints))
	for index, result := range results {
		if result.err != nil {
			failures[index] = result.err.Error()
		} else {
			failures[index] = "no usable code"
		}
	}
	return "", fmt.Errorf("MRC lookup failed for manifest %s: %s", manifestID, strings.Join(failures, "; "))
}

func fetchMRCEndpoint(ctx context.Context, endpoint mrcEndpoint, manifestID string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.url+manifestID, nil)
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	if endpoint.header != nil {
		req.Header = endpoint.header.Clone()
	}

	resp, err := mrcHTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}
	return string(data), nil
}

func parseMRC(body string) string {
	candidate := strings.TrimSpace(body)
	if validMRC(candidate) {
		return candidate
	}

	decoder := json.NewDecoder(strings.NewReader(candidate))
	decoder.UseNumber()
	var payload map[string]any
	if decoder.Decode(&payload) == nil {
		for _, key := range []string{"content", "mrc", "code", "manifest_code", "manifestRequestCode", "data", "result"} {
			switch value := payload[key].(type) {
			case string:
				if code := strings.TrimSpace(value); validMRC(code) {
					return code
				}
			case json.Number:
				if code := value.String(); validMRC(code) {
					return code
				}
			}
		}
	}

	lower := strings.ToLower(candidate)
	if strings.Contains(lower, "<!doctype") || strings.Contains(lower, "<html") {
		return ""
	}
	for _, match := range mrcDigitsRe.FindAllString(candidate, -1) {
		if validMRC(match) {
			return match
		}
	}
	return ""
}

func validMRC(value string) bool {
	if len(value) < 8 || len(value) > 20 {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	if strings.Trim(value, "0") == "" {
		return false
	}
	_, err := strconv.ParseUint(value, 10, 64)
	return err == nil
}

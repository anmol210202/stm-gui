package metadata

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearchStore(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{
			"total": 1,
			"items": [
				{
					"id": 620,
					"name": "Portal 2",
					"type": "app",
					"price": {
						"final_formatted": "$9.99"
					}
				}
			]
		}`)
	}))
	defer mockServer.Close()

	// Override client
	origClient := httpClient
	httpClient = mockServer.Client()
	defer func() { httpClient = origClient }()

	// Override URL in test using custom client roundtripper
	transport := &mockTransport{
		targetURL: mockServer.URL,
	}
	httpClient.Transport = transport

	items, err := SearchStore("portal")
	if err != nil {
		t.Fatalf("SearchStore failed: %v", err)
	}

	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].AppID != 620 || items[0].Name != "Portal 2" || items[0].Type != "app" {
		t.Fatalf("unexpected item: %+v", items[0])
	}
}

func TestFetchAppDetails(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("appids") {
		case "620":
			fmt.Fprintln(w, `{
				"620": {
					"success": true,
					"data": {
						"type": "game",
						"name": "Portal 2",
						"steam_appid": 620,
						"short_description": "The Perpetual Testing Initiative",
						"header_image": "https://example.com/header.jpg",
						"developers": ["Valve"],
						"publishers": ["Valve"],
						"dlc": [621, 622],
						"release_date": {
							"date": "Apr 18, 2011"
						}
					}
				}
			}`)
		case "621":
			fmt.Fprintln(w, `{"621":{"success":true,"data":{"type":"dlc","name":"Portal 2 - DLC One","steam_appid":621}}}`)
		case "622":
			fmt.Fprintln(w, `{"622":{"success":true,"data":{"type":"dlc","name":"Portal 2 - DLC Two","steam_appid":622}}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockServer.Close()

	origClient := httpClient
	httpClient = mockServer.Client()
	defer func() { httpClient = origClient }()

	transport := &mockTransport{
		targetURL: mockServer.URL,
	}
	httpClient.Transport = transport

	details, err := FetchAppDetails(620)
	if err != nil {
		t.Fatalf("FetchAppDetails failed: %v", err)
	}

	if details.AppID != 620 || details.Name != "Portal 2" {
		t.Fatalf("unexpected app details: %+v", details)
	}
	if len(details.DLCAppIDs) != 2 || details.DLCAppIDs[0] != 621 {
		t.Fatalf("unexpected DLCs: %+v", details.DLCAppIDs)
	}
	if details.DLCNames[621] != "Portal 2 - DLC One" || details.DLCNames[622] != "Portal 2 - DLC Two" {
		t.Fatalf("unexpected DLC names: %+v", details.DLCNames)
	}
}

type mockTransport struct {
	targetURL string
}

func (m *mockTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	target := m.targetURL
	if req.URL.RawQuery != "" {
		target += "?" + req.URL.RawQuery
	}
	mockReq, err := http.NewRequest(req.Method, target, req.Body)
	if err != nil {
		return nil, err
	}
	mockReq.Header = req.Header.Clone()
	return http.DefaultTransport.RoundTrip(mockReq)
}

func TestFetchPackageDetails(t *testing.T) {
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("packageids") != "132479" {
			t.Fatalf("unexpected packageids: %s", r.URL.Query().Get("packageids"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintln(w, `{
			"132479": {
				"success": true,
				"data": {
					"name": "METAL GEAR SOLID V: The Definitive Experience",
					"apps": [
						{"id": 287700, "name": "METAL GEAR SOLID V: THE PHANTOM PAIN"},
						{"id": 311340, "name": "METAL GEAR SOLID V: GROUND ZEROES"}
					]
				}
			}
		}`)
	}))
	defer mockServer.Close()

	origClient := httpClient
	httpClient = mockServer.Client()
	httpClient.Transport = &mockTransport{targetURL: mockServer.URL}
	defer func() { httpClient = origClient }()

	info, err := FetchPackageDetails(132479)
	if err != nil {
		t.Fatalf("FetchPackageDetails failed: %v", err)
	}
	if info.Name == "" || len(info.Apps) != 2 {
		t.Fatalf("unexpected package: %+v", info)
	}
	if info.Apps[0].AppID != 287700 || info.Apps[1].AppID != 311340 {
		t.Fatalf("unexpected package apps: %+v", info.Apps)
	}
}

func TestResolveStoreAppFallsBackToPackage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Query().Get("appids") != "":
			fmt.Fprintln(w, `{"132479":{"success":false}}`)
		case r.URL.Query().Get("packageids") != "":
			fmt.Fprintln(w, `{"132479":{"success":true,"data":{"name":"METAL GEAR SOLID V: The Definitive Experience","apps":[{"id":287700,"name":"METAL GEAR SOLID V: THE PHANTOM PAIN"}]}}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	origClient := httpClient
	httpClient = mockServer.Client()
	httpClient.Transport = &mockTransport{targetURL: mockServer.URL}
	defer func() { httpClient = origClient }()

	item, err := ResolveStoreApp(132479)
	if err != nil {
		t.Fatalf("ResolveStoreApp failed: %v", err)
	}
	if item.AppID != 132479 || item.Type != "sub" || !strings.Contains(item.Name, "METAL GEAR") {
		t.Fatalf("unexpected package result: %+v", item)
	}
}

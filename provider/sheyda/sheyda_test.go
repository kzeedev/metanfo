package sheyda

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/kzeedev/metanfo"
)

func TestCanHandleID(t *testing.T) {
	p := New()
	tests := []struct {
		id   string
		want bool
	}{
		{"sheyda:368768fd60d", true},
		{"SHEYDA:cc0f049e1f8", true},
		{"https://www.sheyda.tv/p/368768fd60d", true},
		{"https://sheyda.tv/p/cc0f049e1f8?utm=1", true},
		{"https://www.sheyda.ir/p/27ff1af0bfb", true},
		{"https://sheyda.ir/p/368768fd60d?utm=1", true},
		{"filimo:abc123", false},
		{"https://www.sheyda.tv/e/abc123", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := p.CanHandleID(tc.id); got != tc.want {
			t.Errorf("CanHandleID(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

func TestFetchMovieAndRoles(t *testing.T) {
	var didCalls atomic.Int32
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		didCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"getDid":{"statusCode":200,"message":"ok","data":{"did":"test-did-1"}}}}`))
	}))
	defer authSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req graphQLRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.OperationName {
		case "getProgramByUid":
			_, _ = w.Write([]byte(`{
				"data": {
					"getProgramByUid": {
						"status": {"message": "ok", "statusCode": 200},
						"data": {
							"program": {
								"id": "prog-uuid-1",
								"uid": "0556146d4b9",
								"title": "بتمن",
								"titleEnglish": "The Batman",
								"summary": "خلاصه فیلم",
								"productionYear": 2022,
								"isSolitary": true,
								"portraitImagePath": "https://static-s.sheyda.tv/poster.jpg",
								"landscapeImagePath": "https://static-s.sheyda.tv/fanart.jpg",
								"bannerImagePath": "https://static-s.sheyda.tv/banner.jpg",
								"typoGraphyImagePath": "https://static-s.sheyda.tv/logo.png",
								"statisticsDetails": {"totalLikePercentage": 50, "totalLovePercentage": 37, "totalInterestCount": 1200}
							},
							"cast": [
								{"name": "کارگردان", "role": "DIRECTOR", "artists": [{"id": "dir-1", "fullName": "مت ریوز"}]},
								{"name": "بازیگر", "role": "PERFORMER", "artists": [{"id": "act-1", "fullName": "رابرت پتینسون", "imagePath": "https://static-s.sheyda.tv/act1.jpg"}]}
							],
							"genres": [{"name": "اکشن"}],
							"solitaryEpisode": {"duration": 10560}
						}
					}
				}
			}`))
		case "getProgramArtistRoles":
			_, _ = w.Write([]byte(`{
				"data": {
					"getProgramArtistRoles": {
						"status": {"message": "ok", "statusCode": 200},
						"data": [{"rollingAs": "بروس وین", "artist": {"id": "act-1", "fullName": "رابرت پتینسون"}}]
					}
				}
			}`))
		}
	}))
	defer apiSrv.Close()

	p := New(WithBaseURL(apiSrv.URL), WithAuthURL(authSrv.URL), WithHTTPClient(apiSrv.Client()))

	m, err := p.Fetch(context.Background(), "https://www.sheyda.tv/p/0556146d4b9", "")
	if err != nil {
		t.Fatalf("Fetch failed: %v", err)
	}
	if didCalls.Load() != 1 || m.Type != metanfo.MediaTypeMovie || m.Rating != 8.7 || m.Runtime != 176 {
		t.Errorf("unexpected fetch result: didCalls=%d media=%#v", didCalls.Load(), m)
	}
	if len(m.Directors) != 1 || len(m.Cast) != 2 || m.Cast[1].Role != "بروس وین" {
		t.Errorf("Directors=%#v Cast=%#v", m.Directors, m.Cast)
	}
}

func TestSearchDIDRefreshAndErrors(t *testing.T) {
	var didCalls atomic.Int32
	authSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := didCalls.Add(1)
		if n == 1 {
			_, _ = w.Write([]byte(`{"data":{"getDid":{"statusCode":200,"data":{"did":"expired"}}}}`))
		} else {
			_, _ = w.Write([]byte(`{"data":{"getDid":{"statusCode":200,"data":{"did":"fresh"}}}}`))
		}
	}))
	defer authSrv.Close()

	apiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("did") == "expired" {
			_, _ = w.Write([]byte(`{"errors":[{"message":"unauthorized","extensions":{"statusCode":412}}]}`))
			return
		}
		var req graphQLRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.OperationName == "getProgramByUid" {
			_, _ = w.Write([]byte(`{"errors":[{"message":"not found","extensions":{"statusCode":404}}],"data":null}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"data": {
				"search": {
					"status": {"statusCode": 200},
					"data": {
						"titleMatch": [{"uid": "368768fd60d", "title": "آبان", "productionYear": 1403, "isSolitary": false, "type": "PROGRAM"}],
						"contextMatch": [
							{"uid": "368768fd60d", "title": "آبان", "productionYear": 1403, "isSolitary": false, "type": "PROGRAM"},
							{"uid": "ep1", "title": "قسمت ۱", "type": "EPISODE"}
						]
					}
				}
			}
		}`))
	}))
	defer apiSrv.Close()

	p := New(WithBaseURL(apiSrv.URL), WithAuthURL(authSrv.URL), WithHTTPClient(apiSrv.Client()))

	res, err := p.Search(context.Background(), "آبان", metanfo.MediaTypeAny)
	if err != nil || len(res) != 1 || didCalls.Load() != 2 {
		t.Fatalf("Search = %#v, err=%v, didCalls=%d", res, err, didCalls.Load())
	}
	if _, err := p.Fetch(context.Background(), "bad", ""); !errors.Is(err, metanfo.ErrUnsupportedID) {
		t.Errorf("expected ErrUnsupportedID, got %v", err)
	}
	if _, err := p.Fetch(context.Background(), "sheyda:missing", ""); !errors.Is(err, metanfo.ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestFetchLive(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping online test in -short mode")
	}
	p := New()
	urls := []string{
		"https://www.sheyda.tv/p/0556146d4b9",
		"https://www.sheyda.tv/p/27ff1af0bfb",
	}
	for _, u := range urls {
		t.Run(u, func(t *testing.T) {
			m, err := p.Fetch(context.Background(), u, metanfo.MediaTypeAny)
			if err != nil {
				t.Fatalf("Fetch(%q) failed: %v", u, err)
			}
			if m.Title == "" || m.IDs["sheyda"] == "" {
				t.Errorf("incomplete media for %q: Title=%q IDs=%v", u, m.Title, m.IDs)
			}
		})
	}
}

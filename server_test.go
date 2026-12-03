package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type testSession struct {
	Token string `json:"token"`
	Room  struct {
		Code     string `json:"code"`
		Step     int    `json:"step"`
		Revision int    `json:"revision"`
		Players  []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"players"`
		You struct {
			ID string `json:"id"`
		} `json:"you"`
	} `json:"room"`
}

func request(handler http.Handler, method, path, token, body string) (*httptest.ResponseRecorder, testSession) {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	var session testSession
	if strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(response.Body.Bytes(), &session)
	}
	return response, session
}

func TestRoomAPI(t *testing.T) {
	handler := newHandler(time.Now)
	res, host := request(handler, "POST", "/api/rooms", "", `{"name":"雾航员"}`)
	if res.Code != 201 || len(host.Room.Code) != 6 || host.Token == "" || host.Room.You.ID == host.Token {
		t.Fatalf("create room: %d %s", res.Code, res.Body)
	}
	path := "/api/rooms/" + host.Room.Code
	res, _ = request(handler, "GET", path, host.Room.You.ID, "")
	if res.Code != 401 {
		t.Fatalf("public ID must not authenticate: %d", res.Code)
	}
	res, guest := request(handler, "POST", path+"/join", "", `{"name":"灯塔员"}`)
	if res.Code != 201 || len(guest.Room.Players) != 2 || guest.Token == host.Token || strings.Contains(res.Body.String(), host.Token) {
		t.Fatalf("join room: %d %s", res.Code, res.Body)
	}
	res, _ = request(handler, "POST", path+"/actions", guest.Token, fmt.Sprintf(`{"type":"start","step":%d}`, guest.Room.Step))
	if res.Code != 409 {
		t.Fatalf("guest started game: %d", res.Code)
	}
	res, resumed := request(handler, "GET", path, guest.Token, "")
	if res.Code != 200 || resumed.Token != "" || resumed.Room.You.ID != guest.Room.You.ID || res.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("resume room: %d %s", res.Code, res.Body)
	}
	res, _ = request(handler, "POST", path+"/actions", guest.Token, fmt.Sprintf(`{"type":"leave","step":%d}`, resumed.Room.Step))
	if res.Code != 204 || res.Body.Len() != 0 {
		t.Fatalf("leave room: %d %s", res.Code, res.Body)
	}
	res, _ = request(handler, "GET", path, guest.Token, "")
	if res.Code != 401 {
		t.Fatalf("left seat still valid: %d", res.Code)
	}
}

func TestRoomHTTPValidationAndExpiry(t *testing.T) {
	now := time.Now()
	handler := newHandler(func() time.Time { return now })
	for _, body := range []string{`{"name":"甲","role":"host"}`, `{"name":"甲"}{}`, `{"name":"` + strings.Repeat("甲", 4096) + `"}`} {
		res, _ := request(handler, "POST", "/api/rooms", "", body)
		if res.Code != 400 {
			t.Fatalf("invalid input accepted: %d", res.Code)
		}
	}
	_, host := request(handler, "POST", "/api/rooms", "", `{"name":"甲"}`)
	now = now.Add(lobbyLifetime)
	res, _ := request(handler, "GET", "/api/rooms/"+host.Room.Code, host.Token, "")
	if res.Code != 404 {
		t.Fatalf("expired room present: %d", res.Code)
	}
}

func TestConcurrentJoinsRespectCapacity(t *testing.T) {
	handler := newHandler(time.Now)
	_, host := request(handler, "POST", "/api/rooms", "", `{"name":"甲"}`)
	path := "/api/rooms/" + host.Room.Code
	status := make(chan int, 12)
	var joins sync.WaitGroup
	for index := range cap(status) {
		joins.Go(func() {
			res, _ := request(handler, "POST", path+"/join", "", fmt.Sprintf(`{"name":"玩家 %d"}`, index))
			status <- res.Code
		})
	}
	joins.Wait()
	close(status)
	var successful int
	for code := range status {
		switch code {
		case 201:
			successful++
		case 409:
		default:
			t.Errorf("unexpected join status: %d", code)
		}
	}
	if successful != 9 {
		t.Fatalf("got %d joins, want 9", successful)
	}
	_, view := request(handler, "GET", path, host.Token, "")
	if len(view.Room.Players) != 10 {
		t.Fatalf("got %d players, want 10", len(view.Room.Players))
	}
}

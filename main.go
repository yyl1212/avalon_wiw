package main

import (
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	lobbyLifetime = 30 * time.Minute
	roomLifetime  = 12 * time.Hour
	roomLimit     = 256
	codeAlphabet  = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"
)

//go:embed web
var webFiles embed.FS

type roomServer struct {
	mu    sync.Mutex
	rooms map[string]*room
	now   func() time.Time
}

type apiReply struct {
	Token string    `json:"token,omitempty"`
	Room  *roomView `json:"room,omitempty"`
	Error string    `json:"error,omitempty"`
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP 监听地址")
	flag.Parse()
	server := &http.Server{
		Addr:              *addr,
		Handler:           newHandler(time.Now),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      12 * time.Second,
		IdleTimeout:       45 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	log.Printf("雾港密令监听 %s", *addr)
	log.Fatal(server.ListenAndServe())
}

func newHandler(now func() time.Time) http.Handler {
	server := &roomServer{rooms: make(map[string]*room), now: now}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/rooms", server.enter)
	mux.HandleFunc("POST /api/rooms/{code}/join", server.enter)
	mux.HandleFunc("GET /api/rooms/{code}", server.seat)
	mux.HandleFunc("POST /api/rooms/{code}/actions", server.seat)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, "ok\n")
	})
	assets, err := fs.Sub(webFiles, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; img-src 'self' data:")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Cache-Control", "no-cache")
		mux.ServeHTTP(w, r)
	})
}

func (s *roomServer) enter(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeReply(w, http.StatusBadRequest, apiReply{Error: err.Error()})
		return
	}
	status, reply := s.admit(r.PathValue("code"), input.Name)
	writeReply(w, status, reply)
}

func (s *roomServer) admit(code, name string) (int, apiReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var current *room
	creating := code == ""
	if creating {
		for existingCode, existing := range s.rooms {
			if expired(existing, now) {
				delete(s.rooms, existingCode)
			}
		}
		if len(s.rooms) >= roomLimit {
			return http.StatusServiceUnavailable, apiReply{Error: "房间已达上限，请稍后再试。"}
		}
		code = generateCode()
		for s.rooms[code] != nil {
			code = generateCode()
		}
		current = newRoom(code, now)
	} else {
		current = s.activeRoom(code, now)
		if current == nil {
			return http.StatusNotFound, apiReply{Error: "房间不存在或已过期。"}
		}
	}
	token, id, err := current.addPlayer(name)
	if err != nil {
		status := http.StatusConflict
		if creating {
			status = http.StatusBadRequest
		}
		return status, apiReply{Error: err.Error()}
	}
	current.lastActive = now
	s.rooms[code] = current
	view := current.snapshot(id)
	return http.StatusCreated, apiReply{Token: token, Room: &view}
}

func (s *roomServer) seat(w http.ResponseWriter, r *http.Request) {
	token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !bearer || token == "" {
		writeReply(w, http.StatusUnauthorized, apiReply{Error: "请使用房间席位令牌。"})
		return
	}
	var move *action
	if r.Method == http.MethodPost {
		move = new(action)
		if err := readJSON(w, r, move); err != nil {
			writeReply(w, http.StatusBadRequest, apiReply{Error: err.Error()})
			return
		}
	}
	status, reply := s.access(r.PathValue("code"), token, move)
	writeReply(w, status, reply)
}

func (s *roomServer) access(code, token string, move *action) (int, apiReply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	current := s.activeRoom(code, now)
	if current == nil {
		return http.StatusNotFound, apiReply{Error: "房间不存在或已过期。"}
	}
	id := current.playerForToken(token)
	if id == "" {
		return http.StatusUnauthorized, apiReply{Error: "席位失效，请重新加入房间。"}
	}
	if move != nil {
		if err := current.apply(id, *move); err != nil {
			return http.StatusConflict, apiReply{Error: err.Error()}
		}
	}
	current.lastActive = now
	if move != nil && move.Type == "leave" {
		if len(current.players) == 0 {
			delete(s.rooms, code)
		}
		return http.StatusNoContent, apiReply{}
	}
	view := current.snapshot(id)
	return http.StatusOK, apiReply{Room: &view}
}

func (s *roomServer) activeRoom(code string, now time.Time) *room {
	current := s.rooms[code]
	if current != nil && expired(current, now) {
		delete(s.rooms, code)
		return nil
	}
	return current
}

func expired(current *room, now time.Time) bool {
	if current.phase == "lobby" {
		return now.Sub(current.lastActive) >= lobbyLifetime
	}
	return now.Sub(current.lastActive) >= roomLifetime
}

func generateCode() string {
	var code [6]byte
	_, _ = rand.Read(code[:])
	for i, value := range code {
		code[i] = codeAlphabet[int(value)&31]
	}
	return string(code[:])
}

func readJSON(w http.ResponseWriter, r *http.Request, target any) error {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		return errors.New("请求必须使用 JSON。")
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(new(any)) != io.EOF {
		return errors.New("请求数据无效或过长。")
	}
	return nil
}

func writeReply(w http.ResponseWriter, status int, reply apiReply) {
	w.Header().Set("Cache-Control", "no-store")
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(reply)
}

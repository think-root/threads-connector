package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"time"

	"github.com/think-root/threads-connector/internal/config"
	"github.com/think-root/threads-connector/internal/threads"
)

// shutdownTimeout lets a post that is being published finish. It must stay below
// stop_grace_period in docker-compose.yml, or Docker kills the process first.
const shutdownTimeout = 90 * time.Second

type Server struct {
	Config *config.Config
	Client *threads.Client
}

func New(cfg *config.Config, client *threads.Client) *Server {
	return &Server{
		Config: cfg,
		Client: client,
	}
}

// Start serves requests until ctx is cancelled, then waits for the running ones
func (s *Server) Start(ctx context.Context) error {
	mux := http.NewServeMux()

	mux.HandleFunc("/health", s.handleHealth)

	handler := s.loggingMiddleware(s.authMiddleware(s.handlePost))
	mux.HandleFunc("/threads/post", handler)

	testHandler := s.loggingMiddleware(s.authMiddleware(s.handlePostTest))
	mux.HandleFunc("/threads/post/test", testHandler)

	ln, err := net.Listen("tcp", fmt.Sprintf(":%s", s.Config.Port))
	if err != nil {
		return err
	}
	log.Printf("Starting server %s on port %s", config.Version, s.Config.Port)
	return serve(ctx, ln, mux, shutdownTimeout)
}

func serve(ctx context.Context, ln net.Listener, handler http.Handler, timeout time.Duration) error {
	srv := &http.Server{Handler: handler}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}

	log.Println("Shutting down, waiting for the running requests")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("a running request was interrupted by the shutdown: %w", err)
	}
	log.Println("Server stopped")
	return nil
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("OK"))
}

func (s *Server) authMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		apiKey := r.Header.Get("X-API-Key")
		if apiKey == "" || apiKey != s.Config.APIKey {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

type postRequest struct {
	Text     string `json:"text"`
	ImageURL string `json:"image_url"`
	URL      string `json:"url"`
}

type postResponse struct {
	PostID string `json:"post_id"`
}

func (s *Server) handlePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req postRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return
	}

	// Basic validation: must have text OR image
	if req.Text == "" && req.ImageURL == "" {
		http.Error(w, "Content (text or image_url) is required", http.StatusBadRequest)
		return
	}

	textSnippet := req.Text
	if len(textSnippet) > 50 {
		textSnippet = textSnippet[:50] + "..."
	}
	log.Printf("Processing post request. Text: %q (len=%d), Image: %v, URL: %s", 
		textSnippet, len(req.Text), req.ImageURL != "", req.URL)

	postID, err := s.Client.CreatePost(req.Text, req.ImageURL, req.URL)
	if err != nil {
		log.Printf("Error creating post: %v", err)
		http.Error(w, fmt.Sprintf("Failed to create post: %v", err), http.StatusInternalServerError)
		return
	}

	log.Printf("Successfully created post: %s", postID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(postResponse{PostID: postID})
}

func (s *Server) handlePostTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	text := "Test post from threads-connector API"

	log.Printf("Processing test post request. Text: %q", text)

	postID, err := s.Client.CreatePost(text, "", "")
	if err != nil {
		log.Printf("Error creating test post: %v", err)
		http.Error(w, fmt.Sprintf("Failed to create test post: %v", err), http.StatusInternalServerError)
		return
	}

	log.Printf("Successfully created test post: %s", postID)

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(postResponse{PostID: postID})
}

func (s *Server) loggingMiddleware(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		log.Printf("Received %s request for %s", r.Method, r.URL.Path)
		next(w, r)
	}
}

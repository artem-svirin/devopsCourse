package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	imageURL = "https://picsum.photos/1200"
	cacheTTL = 10 * time.Minute
)

type Metadata struct {
	CreatedAt   time.Time `json:"created_at"`
	StaleServed bool      `json:"stale_served"`
}

type ImageCache struct {
	mu        sync.Mutex
	dir       string
	imagePath string
	metaPath  string
	client    *http.Client
}

func NewImageCache(dir string) *ImageCache {
	return &ImageCache{
		dir:       dir,
		imagePath: filepath.Join(dir, "image.jpg"),
		metaPath:  filepath.Join(dir, "metadata.json"),
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

func (c *ImageCache) loadMetadata() (Metadata, error) {
	data, err := os.ReadFile(c.metaPath)
	if err != nil {
		return Metadata{}, err
	}

	var metadata Metadata
	if err := json.Unmarshal(data, &metadata); err != nil {
		return Metadata{}, err
	}

	return metadata, nil
}

func (c *ImageCache) saveMetadata(metadata Metadata) error {
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}

	tmp := c.metaPath + ".tmp"

	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}

	return os.Rename(tmp, c.metaPath)
}

func (c *ImageCache) downloadImage() error {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Second,
	)
	defer cancel()

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		imageURL,
		nil,
	)
	if err != nil {
		return err
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("picsum returned status %d", resp.StatusCode)
	}

	tmp := c.imagePath + ".tmp"

	file, err := os.Create(tmp)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(file, resp.Body)
	closeErr := file.Close()

	if copyErr != nil {
		os.Remove(tmp)
		return copyErr
	}

	if closeErr != nil {
		os.Remove(tmp)
		return closeErr
	}

	if err := os.Rename(tmp, c.imagePath); err != nil {
		os.Remove(tmp)
		return err
	}

	return c.saveMetadata(Metadata{
		CreatedAt:   time.Now(),
		StaleServed: false,
	})
}

func (c *ImageCache) GetImage() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.MkdirAll(c.dir, 0755); err != nil {
		return nil, err
	}

	metadata, err := c.loadMetadata()

	if errors.Is(err, os.ErrNotExist) {
		if _, statErr := os.Stat(c.imagePath); statErr == nil {
			info, err := os.Stat(c.imagePath)
			if err != nil {
				return nil, err
			}

			metadata = Metadata{
				CreatedAt: info.ModTime(),
			}
		} else {
			if err := c.downloadImage(); err != nil {
				return nil, err
			}

			return os.ReadFile(c.imagePath)
		}
	} else if err != nil {
		return nil, err
	}

	if _, err := os.Stat(c.imagePath); err != nil {
		if err := c.downloadImage(); err != nil {
			return nil, err
		}

		return os.ReadFile(c.imagePath)
	}

	if time.Since(metadata.CreatedAt) < cacheTTL {
		return os.ReadFile(c.imagePath)
	}

	if !metadata.StaleServed {
		metadata.StaleServed = true

		if err := c.saveMetadata(metadata); err != nil {
			return nil, err
		}

		return os.ReadFile(c.imagePath)
	}

	if err := c.downloadImage(); err != nil {
		log.Printf("Failed to refresh image: %v", err)
		return os.ReadFile(c.imagePath)
	}

	return os.ReadFile(c.imagePath)
}

// Todo represents a todo item.
type Todo struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

type CreateTodoRequest struct {
	Text string `json:"text"`
}

// HTML template.
var indexTemplate = template.Must(template.New("index").Parse(`
<!DOCTYPE html>
<html>
<head>
	<title>Todo App</title>
</head>
<body>
	<h1>Todo app</h1>

	<form action="/todos" method="POST">
		<input
			type="text"
			name="todo"
			placeholder="Write a new todo..."
			maxlength="140"
			required
		>
		<button type="submit">Send</button>
	</form>

	<h2>Todo list</h2>

	<ul>
		{{range .}}
			<li>{{.Text}}</li>
		{{else}}
			<li>No todos yet</li>
		{{end}}
	</ul>

	<img
		src="/image"
		alt="Random picture"
		style="max-width: 100%; height: auto;"
	>
</body>
</html>
`))

// Fetch todos from todo-backend.
func getTodos(client *http.Client, backendURL string) ([]Todo, error) {
	req, err := http.NewRequest(
		http.MethodGet,
		backendURL+"/todos",
		nil,
	)
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get todos: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("todo backend returned: %s", resp.Status)
	}

	var todos []Todo

	if err := json.NewDecoder(resp.Body).Decode(&todos); err != nil {
		return nil, fmt.Errorf("decode todos: %w", err)
	}

	return todos, nil
}

// Create a todo through todo-backend.
func createTodo(client *http.Client, backendURL string, text string) error {
	body, err := json.Marshal(CreateTodoRequest{
		Text: text,
	})
	if err != nil {
		return err
	}

	req, err := http.NewRequest(
		http.MethodPost,
		backendURL+"/todos",
		bytes.NewReader(body),
	)
	if err != nil {
		return err
	}

	req.Header.Set("Content-Type", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("create todo: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		return fmt.Errorf("todo backend returned: %s", resp.Status)
	}

	return nil
}

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dataDir := os.Getenv("IMAGE_DIR")
	if dataDir == "" {
		dataDir = "/data"
	}

	backendURL := os.Getenv("TODO_BACKEND_URL")
	if backendURL == "" {
		backendURL = "http://todo-backend-svc:2345"
	}

	backendURL = strings.TrimRight(backendURL, "/")

	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	cache := NewImageCache(dataDir)

	mux := http.NewServeMux()

	// Main page.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}

		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		todos, err := getTodos(client, backendURL)
		if err != nil {
			log.Printf("Failed to get todos: %v", err)
			http.Error(w, "Failed to get todos", http.StatusBadGateway)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		if err := indexTemplate.Execute(w, todos); err != nil {
			log.Printf("Template error: %v", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
	})

	// Create todo.
	mux.HandleFunc("/todos", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		if err := r.ParseForm(); err != nil {
			http.Error(w, "Invalid form", http.StatusBadRequest)
			return
		}

		text := strings.TrimSpace(r.FormValue("todo"))

		if text == "" || len([]rune(text)) > 140 {
			http.Error(w, "Todo must contain 1-140 characters", http.StatusBadRequest)
			return
		}

		if err := createTodo(client, backendURL, text); err != nil {
			log.Printf("Failed to create todo: %v", err)
			http.Error(w, "Failed to create todo", http.StatusBadGateway)
			return
		}

		http.Redirect(w, r, "/", http.StatusSeeOther)
	})

	// Serve image.
	mux.HandleFunc("/image", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		image, err := cache.GetImage()
		if err != nil {
			log.Printf("Image error: %v", err)
			http.Error(w, "Failed to get image", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(image)
	})

	// Healthcheck.
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		fmt.Fprintln(w, "OK")
	})

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown.
	ctx, stop := signal.NotifyContext(
		context.Background(),
		syscall.SIGTERM,
		syscall.SIGINT,
	)
	defer stop()

	go func() {
		<-ctx.Done()

		log.Println("Shutting down server...")

		shutdownCtx, cancel := context.WithTimeout(
			context.Background(),
			10*time.Second,
		)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("Shutdown error: %v", err)
		}
	}()

	log.Printf("Server started on port %s", port)

	if err := server.ListenAndServe(); err != nil &&
		!errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}

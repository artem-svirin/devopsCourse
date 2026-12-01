package main

import (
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

// Загружаем метаданные с диска.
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

// Сохраняем метаданные атомарно.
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

// Скачиваем новую картинку и сохраняем её на диск.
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

// Получаем актуальную картинку из кэша или скачиваем новую.
func (c *ImageCache) GetImage() ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if err := os.MkdirAll(c.dir, 0755); err != nil {
		return nil, err
	}

	metadata, err := c.loadMetadata()

	if errors.Is(err, os.ErrNotExist) {
		// Если метаданных нет, проверяем наличие картинки.
		if _, statErr := os.Stat(c.imagePath); statErr == nil {
			info, err := os.Stat(c.imagePath)
			if err != nil {
				return nil, err
			}

			metadata = Metadata{
				CreatedAt: info.ModTime(),
			}
		} else {
			// Нет ни картинки, ни метаданных.
			if err := c.downloadImage(); err != nil {
				return nil, err
			}

			return os.ReadFile(c.imagePath)
		}
	} else if err != nil {
		return nil, err
	}

	// Проверяем, существует ли изображение.
	if _, err := os.Stat(c.imagePath); err != nil {
		if err := c.downloadImage(); err != nil {
			return nil, err
		}

		return os.ReadFile(c.imagePath)
	}

	// Кэш ещё актуален.
	if time.Since(metadata.CreatedAt) < cacheTTL {
		return os.ReadFile(c.imagePath)
	}

	// Первый запрос после истечения TTL получает старую картинку.
	if !metadata.StaleServed {
		metadata.StaleServed = true

		if err := c.saveMetadata(metadata); err != nil {
			return nil, err
		}

		return os.ReadFile(c.imagePath)
	}

	// Следующий запрос получает новую картинку.
	if err := c.downloadImage(); err != nil {
		log.Printf("Failed to refresh image: %v", err)

		// Если API недоступно, продолжаем отдавать старую картинку.
		return os.ReadFile(c.imagePath)
	}

	return os.ReadFile(c.imagePath)
}

// Todo представляет одну задачу.
type Todo struct {
	ID   int
	Text string
}

// Захардкоженный список задач.
var todos = []Todo{
	{ID: 1, Text: "Learn Kubernetes"},
	{ID: 2, Text: "Deploy application"},
	{ID: 3, Text: "Learn Go"},
}

// HTML-шаблон главной страницы.
var indexTemplate = template.Must(template.New("index").Parse(`
<!DOCTYPE html>
<html>
<head>
	<title>Todo App</title>
</head>
<body>
	<h1>Todo app</h1>

	<form>
		<input
			type="text"
			name="todo"
			placeholder="Write a new todo..."
			maxlength="140"
			required
		>
		<button type="button">Send</button>
	</form>

	<h2>Todo list</h2>

	<ul>
		{{range .}}
			<li>{{.Text}}</li>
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

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dataDir := os.Getenv("IMAGE_DIR")
	if dataDir == "" {
		dataDir = "/data"
	}

	cache := NewImageCache(dataDir)

	mux := http.NewServeMux()

	// Главная страница.
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}

		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Content-Type", "text/html; charset=utf-8")

		if err := indexTemplate.Execute(w, todos); err != nil {
			log.Printf("Template error: %v", err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
	})

	// Отдаём изображение.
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
		w.WriteHeader(http.StatusOK)
		fmt.Fprintln(w, "OK")
	})

	server := &http.Server{
		Addr:         ":" + port,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown при SIGTERM / SIGINT.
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

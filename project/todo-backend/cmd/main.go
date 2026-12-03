package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
)

type Todo struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

type CreateTodoRequest struct {
	Text string `json:"text"`
}

type TodoStore struct {
	mu     sync.RWMutex
	todos  []Todo
	nextID int
}

func NewTodoStore() *TodoStore {
	return &TodoStore{
		todos: []Todo{
			{ID: 1, Text: "Learn Kubernetes"},
			{ID: 2, Text: "Deploy application"},
			{ID: 3, Text: "Learn Go"},
		},
		nextID: 4,
	}
}

func (s *TodoStore) GetAll() []Todo {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]Todo, len(s.todos))
	copy(result, s.todos)

	return result
}

func (s *TodoStore) Create(text string) Todo {
	s.mu.Lock()
	defer s.mu.Unlock()

	todo := Todo{
		ID:   s.nextID,
		Text: text,
	}

	s.nextID++
	s.todos = append(s.todos, todo)

	return todo
}

func main() {
	store := NewTodoStore()

	mux := http.NewServeMux()

	mux.HandleFunc("/todos", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			todos := store.GetAll()

			w.Header().Set("Content-Type", "application/json")

			if err := json.NewEncoder(w).Encode(todos); err != nil {
				log.Printf("failed to encode todos: %v", err)
			}

		case http.MethodPost:
			r.Body = http.MaxBytesReader(w, r.Body, 4096)
			defer r.Body.Close()

			var request CreateTodoRequest

			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				http.Error(w, "Invalid JSON", http.StatusBadRequest)
				return
			}

			text := strings.TrimSpace(request.Text)

			if text == "" || len([]rune(text)) > 140 {
				http.Error(w, "Todo must contain 1-140 characters", http.StatusBadRequest)
				return
			}

			todo := store.Create(text)

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)

			if err := json.NewEncoder(w).Encode(todo); err != nil {
				log.Printf("failed to encode todo: %v", err)
			}

		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "OK")
	})

	log.Println("Todo backend listening on :8080")

	if err := http.ListenAndServe(":8080", mux); err != nil {
		log.Fatal(err)
	}
}

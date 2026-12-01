package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
)

const counterFile = "/var/log-output/pingpong.txt"

var mu sync.Mutex

func incrementCounter() (int64, error) {
	mu.Lock()
	defer mu.Unlock()

	data, err := os.ReadFile(counterFile)
	if err != nil && !os.IsNotExist(err) {
		return 0, fmt.Errorf("read counter: %w", err)
	}

	var count int64

	if err == nil {
		count, err = strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
		if err != nil {
			return 0, fmt.Errorf("parse counter: %w", err)
		}
	}

	count++

	if err := os.WriteFile(
		counterFile,
		[]byte(strconv.FormatInt(count, 10)),
		0644,
	); err != nil {
		return 0, fmt.Errorf("write counter: %w", err)
	}

	return count, nil
}

func main() {
	http.HandleFunc("/pingpong", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		count, err := incrementCounter()
		if err != nil {
			log.Printf("failed to increment counter: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "pong %d", count)
	})

	log.Println("Ping-pong server listening on :8080")

	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal(err)
	}
}

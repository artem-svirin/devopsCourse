package main

import (
	"log"
	"net/http"
	"os"
)

const filePath = "/var/log-output/output.txt"

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		content, err := os.ReadFile(filePath)
		if err != nil {
			if os.IsNotExist(err) {
				http.Error(w, "Log file not found", http.StatusNotFound)
				return
			}

			http.Error(w, "Failed to read log file", http.StatusInternalServerError)
			log.Printf("failed to read file: %v", err)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")

		if _, err := w.Write(content); err != nil {
			log.Printf("failed to write response: %v", err)
		}
	})

	log.Println("Reader HTTP server listening on :8080")

	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatalf("HTTP server failed: %v", err)
	}
}

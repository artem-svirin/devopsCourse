package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const counterFile = "/var/log-output/pingpong.txt"

type Status struct {
	Timestamp    string `json:"timestamp"`
	RandomString string `json:"randomString"`
	Pongs        int64  `json:"pongs"`
}

func readCounter() (int64, error) {
	data, err := os.ReadFile(counterFile)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("read counter: %w", err)
	}

	count, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse counter: %w", err)
	}

	return count, nil
}

func main() {
	randomString := uuid.New().String()

	go func() {
		for {
			count, err := readCounter()
			if err != nil {
				log.Printf("failed to read counter: %v", err)
			} else {
				fmt.Printf("%s: %s\nPing / Pongs: %d\n",
					time.Now().UTC().Format(time.RFC3339Nano),
					randomString,
					count,
				)
			}

			time.Sleep(5 * time.Second)
		}
	}()

	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
			return
		}

		count, err := readCounter()
		if err != nil {
			log.Printf("failed to read counter: %v", err)
			http.Error(w, "Internal server error", http.StatusInternalServerError)
			return
		}

		status := Status{
			Timestamp:    time.Now().UTC().Format(time.RFC3339Nano),
			RandomString: randomString,
			Pongs:        count,
		}

		w.Header().Set("Content-Type", "application/json")

		if err := json.NewEncoder(w).Encode(status); err != nil {
			log.Printf("failed to encode response: %v", err)
		}
	})

	log.Println("HTTP server listening on :8080")

	if err := http.ListenAndServe(":8080", nil); err != nil {
		log.Fatal(err)
	}
}

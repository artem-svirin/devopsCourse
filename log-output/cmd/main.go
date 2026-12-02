package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type Status struct {
	Timestamp    string `json:"timestamp"`
	RandomString string `json:"randomString"`
	Pongs        int64  `json:"pongs"`
}

func getPongs() (int64, error) {
	resp, err := http.Get("http://pingpong-svc:2345/pings")
	if err != nil {
		return 0, fmt.Errorf("request pingpong: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("pingpong returned status: %s", resp.Status)
	}

	var count int64
	if err := json.NewDecoder(resp.Body).Decode(&count); err != nil {
		return 0, fmt.Errorf("decode pongs: %w", err)
	}

	return count, nil
}

func main() {
	randomString := uuid.New().String()

	go func() {
		for {
			count, err := getPongs()
			if err != nil {
				log.Printf("failed to get pongs: %v", err)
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

		count, err := getPongs()
		if err != nil {
			log.Printf("failed to get pongs: %v", err)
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

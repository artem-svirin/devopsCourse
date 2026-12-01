package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
)

const filePath = "/var/log-output/output.txt"

func main() {
	randomString := uuid.New().String()

	file, err := os.OpenFile(
		filePath,
		os.O_CREATE|os.O_APPEND|os.O_WRONLY,
		0644,
	)
	if err != nil {
		log.Fatalf("failed to open file: %v", err)
	}
	defer file.Close()

	log.Println("Generator started")

	for {
		timestamp := time.Now().UTC().Format(time.RFC3339Nano)
		line := fmt.Sprintf("%s: %s\n", timestamp, randomString)

		if _, err := file.WriteString(line); err != nil {
			log.Printf("failed to write to file: %v", err)
		}

		log.Print("Wrote new log entry")

		time.Sleep(5 * time.Second)
	}
}

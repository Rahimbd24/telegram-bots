package main

import (
	"log"
	"os"
	"sync"

	"github.com/joho/godotenv"
)

func main() {
	// Load .env file if it exists (for local development)
	err := godotenv.Load()
	if err != nil {
		log.Println("No .env file found, using system environment variables")
	}

	cryptoToken := os.Getenv("CRYPTO_BOT_TOKEN")
	aiToken := os.Getenv("AI_BOT_TOKEN")

	if cryptoToken == "" {
		log.Fatal("CRYPTO_BOT_TOKEN environment variable is not set")
	}
	if aiToken == "" {
		log.Fatal("AI_BOT_TOKEN environment variable is not set")
	}

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		RunCryptoBot(cryptoToken)
	}()

	go func() {
		defer wg.Done()
		RunAIBot(aiToken)
	}()

	log.Println("Both bots are running...")
	// Wait forever
	wg.Wait()
}

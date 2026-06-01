package main

import (
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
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

	// Initialize bots
	cryptoBot, err := tgbotapi.NewBotAPI(cryptoToken)
	if err != nil {
		log.Panicf("Crypto bot failed to initialize: %v", err)
	}
	log.Printf("Authorized on account %s (Crypto Bot)", cryptoBot.Self.UserName)

	aiBot, err := tgbotapi.NewBotAPI(aiToken)
	if err != nil {
		log.Panicf("AI bot failed to initialize: %v", err)
	}
	log.Printf("Authorized on account %s (AI Bot)", aiBot.Self.UserName)

	// Determine if we should use Webhooks or Long Polling
	// Render provides RENDER_EXTERNAL_URL automatically (e.g. https://your-app.onrender.com)
	webhookURL := os.Getenv("RENDER_EXTERNAL_URL")
	if webhookURL == "" {
		webhookURL = os.Getenv("WEBHOOK_URL")
	}

	useWebhook := webhookURL != ""

	if useWebhook {
		log.Printf("Webhook URL found: %s", webhookURL)
		
		// Set Webhooks
		cryptoWebhook, _ := tgbotapi.NewWebhook(webhookURL + "/crypto")
		if _, err := cryptoBot.Request(cryptoWebhook); err != nil {
			log.Fatal("Failed to set crypto webhook: ", err)
		}

		aiWebhook, _ := tgbotapi.NewWebhook(webhookURL + "/ai")
		if _, err := aiBot.Request(aiWebhook); err != nil {
			log.Fatal("Failed to set ai webhook: ", err)
		}

		// Listen for webhooks
		cryptoUpdates := cryptoBot.ListenForWebhook("/crypto")
		aiUpdates := aiBot.ListenForWebhook("/ai")

		// Setup ping route for Keep-Alive
		http.HandleFunc("/ping", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("OK"))
		})

		// Start self-pinger to prevent sleep
		go keepAlive(webhookURL)

		// Start handlers
		go RunCryptoBotHandler(cryptoBot, cryptoUpdates)
		go RunAIBotHandler(aiBot, aiUpdates)

		port := os.Getenv("PORT")
		if port == "" {
			port = "8080"
		}
		log.Printf("Starting HTTP server on port %s for webhooks...", port)
		if err := http.ListenAndServe("0.0.0.0:"+port, nil); err != nil {
			log.Fatal(err)
		}
	} else {
		log.Println("No Webhook URL found. Using Long Polling mode...")
		
		// Remove any existing webhooks just in case
		cryptoBot.Request(tgbotapi.DeleteWebhookConfig{})
		aiBot.Request(tgbotapi.DeleteWebhookConfig{})

		// Long polling setup
		u := tgbotapi.NewUpdate(0)
		u.Timeout = 60

		cryptoUpdates := cryptoBot.GetUpdatesChan(u)
		aiUpdates := aiBot.GetUpdatesChan(u)

		go RunCryptoBotHandler(cryptoBot, cryptoUpdates)
		go RunAIBotHandler(aiBot, aiUpdates)

		log.Println("Both bots are running in long-polling mode...")
		select {} // Wait forever
	}
}

func keepAlive(url string) {
	if url == "" {
		return
	}
	if !strings.HasSuffix(url, "/") {
		url += "/"
	}
	pingURL := url + "ping"
	
	// Render sleeps after 15 minutes of inactivity. We ping every 14 minutes.
	ticker := time.NewTicker(14 * time.Minute)
	for range ticker.C {
		resp, err := http.Get(pingURL)
		if err != nil {
			log.Printf("KeepAlive ping failed: %v", err)
		} else {
			resp.Body.Close()
			log.Printf("KeepAlive ping sent to %s", pingURL)
		}
	}
}

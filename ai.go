package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

var userModels = struct {
	sync.RWMutex
	m map[int64]string
}{m: make(map[int64]string)}

func setUserModel(chatID int64, model string) {
	userModels.Lock()
	defer userModels.Unlock()
	userModels.m[chatID] = model
}

func getUserModel(chatID int64) string {
	userModels.RLock()
	defer userModels.RUnlock()
	model, ok := userModels.m[chatID]
	if !ok {
		return "nvidia/nemotron-3-super-120b-a12b:free" // Default model
	}
	return model
}

type OpenRouterRequest struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type OpenRouterResponse struct {
	Choices []struct {
		Message Message `json:"message"`
	} `json:"choices"`
}

func RunAIBot(token string) {
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Panicf("AI bot failed to initialize: %v", err)
	}

	log.Printf("Authorized on account %s (AI Bot)", bot.Self.UserName)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60

	updates := bot.GetUpdatesChan(u)

	for update := range updates {
		// Handle inline keyboard button callbacks
		if update.CallbackQuery != nil {
			go handleCallbackQuery(bot, update.CallbackQuery)
			continue
		}

		if update.Message == nil {
			continue
		}

		if update.Message.IsCommand() {
			switch update.Message.Command() {
			case "start":
				msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Hello! I am an AI bot powered by OpenRouter. Ask me anything.\n\nUse /model to switch AI models.")
				bot.Send(msg)
			case "model":
				msg := tgbotapi.NewMessage(update.Message.Chat.ID, "Select an AI model to chat with:")
				
				keyboard := tgbotapi.NewInlineKeyboardMarkup(
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Super (120B)", "model:nvidia/nemotron-3-super-120b-a12b:free"),
					),
					tgbotapi.NewInlineKeyboardRow(
						tgbotapi.NewInlineKeyboardButtonData("Nemotron Nano (30B)", "model:nvidia/nemotron-3-nano-omni-30b-a3b-reasoning:free"),
					),
				)
				msg.ReplyMarkup = keyboard
				bot.Send(msg)
			}
			continue
		}

		if update.Message.Text != "" {
			go handleAIMessage(bot, update.Message.Chat.ID, update.Message.Text)
		}
	}
}

func handleCallbackQuery(bot *tgbotapi.BotAPI, query *tgbotapi.CallbackQuery) {
	data := query.Data
	if strings.HasPrefix(data, "model:") {
		modelID := strings.TrimPrefix(data, "model:")
		setUserModel(query.Message.Chat.ID, modelID)
		
		callback := tgbotapi.NewCallback(query.ID, "Model switched")
		bot.Request(callback)

		msg := tgbotapi.NewMessage(query.Message.Chat.ID, fmt.Sprintf("✅ Model successfully switched to: `%s`", modelID))
		msg.ParseMode = "Markdown"
		bot.Send(msg)
	}
}

func handleAIMessage(bot *tgbotapi.BotAPI, chatID int64, text string) {
	// Let the user know the bot is typing
	bot.Send(tgbotapi.NewChatAction(chatID, tgbotapi.ChatTyping))

	model := getUserModel(chatID)
	reply, err := getAIResponse(text, model)
	if err != nil {
		reply = fmt.Sprintf("Sorry, I encountered an error: %v", err)
	}

	msg := tgbotapi.NewMessage(chatID, reply)
	bot.Send(msg)
}

func getAIResponse(prompt string, model string) (string, error) {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	if apiKey == "" {
		return "", fmt.Errorf("OPENROUTER_API_KEY is not set")
	}

	reply, err := callOpenRouter(prompt, model, apiKey)
	if err == nil && reply != "" {
		return reply, nil
	}

	return "", fmt.Errorf("API request failed: %v", err)
}

func callOpenRouter(prompt, model, apiKey string) (string, error) {
	url := "https://openrouter.ai/api/v1/chat/completions"

	reqBody := OpenRouterRequest{
		Model: model,
		Messages: []Message{
			{Role: "user", Content: prompt},
		},
	}

	jsonBody, err := json.Marshal(reqBody)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequest("POST", url, bytes.NewBuffer(jsonBody))
	if err != nil {
		return "", err
	}

	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	// Set HTTP referrer and X-Title (OpenRouter recommends this)
	req.Header.Set("HTTP-Referer", "https://github.com")
	req.Header.Set("X-Title", "Telegram Bot")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return "", fmt.Errorf("API returned status %d: %s", resp.StatusCode, string(body))
	}

	var orResp OpenRouterResponse
	body, _ := io.ReadAll(resp.Body)
	if err := json.Unmarshal(body, &orResp); err != nil {
		return "", err
	}

	if len(orResp.Choices) > 0 {
		return orResp.Choices[0].Message.Content, nil
	}

	return "", fmt.Errorf("no choices returned from API")
}
